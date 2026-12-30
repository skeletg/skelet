package email

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"sort"
	"strings"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// dialTimeout bounds the TCP connect and convoTimeout the whole SMTP conversation - net/smtp.SendMail applies neither, so a slow or blackholed relay would otherwise pin the calling goroutine and connection for the OS default of a minute or two on every registration and password-reset request
const (
	dialTimeout  = 10 * time.Second
	convoTimeout = 30 * time.Second
)

// Delivers through net/smtp with PLAIN authentication - the minimum-viable production transport, working with SES, Postmark, Mailtrap, Gmail or any self-hosted relay - Swap for a provider SDK when you need webhooks, bounces or rate limiting
type SMTPSender struct {
	Host     string
	Port     string
	Username string
	Password string
}

// Composes a multipart/alternative message, text plus HTML, and hands it to the SMTP server
// With a username set it uses PLAIN auth, which net/smtp only allows over a TLS-upgraded connection, so the provider must advertise STARTTLS; with an empty username, as with a local mail catcher, auth is skipped and the connection stays plaintext
// A send that fails says which of two things happened. The relay could not take the mail for now - it could not be reached, it would not let this server in, it answered
// "try later" - is MAIL_UNAVAILABLE, an outage of the relay. The relay refused this recipient for good is ErrRejected, which is about the address and is nobody's outage
func (s *SMTPSender) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := s.open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.Mail(extractAddr(msg.From)); err != nil {
		return relayErr(ctx, "smtp mail", err, aboutTheSender)
	}
	if err := c.Rcpt(msg.To); err != nil {
		return relayErr(ctx, "smtp rcpt", err, aboutTheRecipient)
	}
	w, err := c.Data()
	if err != nil {
		return relayErr(ctx, "smtp data", err, aboutTheRecipient)
	}
	if _, err := w.Write(buildMIMEMessage(msg)); err != nil {
		return relayErr(ctx, "smtp write", err, aboutTheRecipient)
	}
	if err := w.Close(); err != nil {
		return relayErr(ctx, "smtp close", err, aboutTheRecipient)
	}
	return c.Quit()
}

// Probe opens the conversation a send opens - the dial, the greeting, STARTTLS, the sign-in - and says goodbye without a message. nil is a relay that would take mail from
// this server now; the error is the one a send would have answered
func (s *SMTPSender) Probe(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := s.open(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Quit(); err != nil {
		return relayErr(ctx, "smtp quit", err, aboutTheSender)
	}
	return nil
}

// open is everything before the message: connected, greeted, upgraded to TLS where the relay offers it, and signed in where a username is set
func (s *SMTPSender) open(ctx context.Context) (*smtp.Client, error) {
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", s.Host+":"+s.Port)
	if err != nil {
		return nil, relayErr(ctx, "smtp dial", err, aboutTheSender)
	}
	// A hard deadline on the entire conversation, read and write, clamped to the ctx deadline when that's sooner
	deadline := time.Now().Add(convoTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline) //nolint:errcheck // refused only by a connection that has already closed, and reading the greeting reports that next

	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return nil, relayErr(ctx, "smtp greeting", err, aboutTheSender)
	}
	// Upgrade to TLS when the server advertises STARTTLS - real relays do, while local mail catchers don't, keeping the plaintext path
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: s.Host}); err != nil {
			_ = c.Close()
			return nil, relayErr(ctx, "smtp starttls", err, aboutTheSender)
		}
	}
	if s.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			_ = c.Close()
			return nil, relayErr(ctx, "smtp auth", err, aboutTheSender)
		}
	}
	return c, nil
}

// ErrRejected is a relay refusing the recipient for good: a 5xx to RCPT, to DATA or to the message itself. It is a verdict on the address - the send path suppresses it as a
// hard bounce - and never an outage. What the relay said is the cause, for the log; the sentence is what a caller reads
var ErrRejected = apperr.New("MAIL_REJECTED", apperr.ClassValidation, "the mail server refused this address")

const (
	aboutTheSender    = false // the steps where a refusal is of this server: its connection, its credentials, its From address
	aboutTheRecipient = true  // the steps where a permanent refusal is of the address the mail was for
)

// relayErr says what a failed step of the conversation was. A permanent reply at a step about the recipient is ErrRejected. Everything else the relay did or failed to do -
// no connection, a handshake or a sign-in it would not complete, a "try later", a line that dropped - is the relay being unavailable, by name, and a later send may go through.
// A conversation cut by a request that has ended is neither, and keeps the words it had
func relayErr(ctx context.Context, step string, err error, recipient bool) error {
	if apperr.Ended(ctx) {
		return fmt.Errorf("%s: %w", step, err)
	}
	if reply, ok := errors.AsType[*textproto.Error](err); ok && recipient && reply.Code >= 500 {
		return ErrRejected.Because(fmt.Errorf("%s: %w", step, err)).At(1)
	}
	return apperr.Outage(apperr.DepMail, step, err)
}

// Builds a multipart/alternative email with both text and HTML parts
// The boundary is random per message - a fixed one let any body text containing it (a review, a customer's name) forge or cut off a part
func buildMIMEMessage(msg Message) []byte {
	boundary := randomBoundary()
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", addressHeader(msg.From))
	fmt.Fprintf(&b, "To: %s\r\n", addressHeader(msg.To))
	// Core headers went out raw: a line break in a sender name or subject started a header of its own, and non-ASCII ones weren't encoded at all
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", headerSafe(msg.Subject)))
	keys := make([]string, 0, len(msg.Headers))
	for k := range msg.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %s\r\n", headerSafe(k), headerSafe(msg.Headers[k]))
	}
	fmt.Fprintf(&b, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&b, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)

	fmt.Fprintf(&b, "--%s\r\n", boundary)
	fmt.Fprintf(&b, "Content-Type: text/plain; charset=UTF-8\r\n\r\n")
	fmt.Fprintf(&b, "%s\r\n", msg.TextBody)

	fmt.Fprintf(&b, "--%s\r\n", boundary)
	fmt.Fprintf(&b, "Content-Type: text/html; charset=UTF-8\r\n\r\n")
	fmt.Fprintf(&b, "%s\r\n", msg.HTMLBody)

	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return []byte(b.String())
}

// A CR or LF in a header value would let it start a header of its own
func headerSafe(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

// One mailbox as a wire header - the display name quoted or RFC 2047-encoded as it needs, so "Shop, Inc" stays one address and "Mode Müller" survives
func addressHeader(v string) string {
	if a, err := mail.ParseAddress(v); err == nil {
		return a.String()
	}
	return headerSafe(v)
}

func randomBoundary() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails on supported platforms
	return "skelet-" + hex.EncodeToString(b[:])
}

// Pulls the bare email address out of a "Display <addr@domain>" header - SMTP's MAIL FROM envelope wants just the address
func extractAddr(from string) string {
	if a, err := mail.ParseAddress(from); err == nil {
		return a.Address
	}
	if i := strings.LastIndex(from, "<"); i != -1 {
		if j := strings.LastIndex(from, ">"); j > i {
			return from[i+1 : j]
		}
	}
	return from
}
