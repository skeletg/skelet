// Package email is a Sender abstraction for outbound mail - LogSender for dev and SMTPSender over net/smtp, chosen by env in factory.go
package email

import (
	"context"
	"net/mail"
	"strings"
)

type Message struct {
	From     string // "Display Name <address@domain>"
	To       string
	Subject  string
	HTMLBody string // transport formats the wire message (SMTP multipart/alternative)
	TextBody string
	// Extra header lines, written in key order - List-Unsubscribe and friends
	Headers map[string]string
}

// The RFC 2369 and RFC 8058 pair a bulk sender must carry - mailbox providers show their own unsubscribe button off them and POST the one-click form to the URL
func ListUnsubscribeHeaders(url string) map[string]string {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil
	}
	return map[string]string{
		"List-Unsubscribe":      "<" + url + ">",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
}

type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// Prober is a Sender that can say whether its relay would take mail now, without sending any. The health panel asks it; a sender with no relay behind it - the log, a
// provider's API - does not implement it
type Prober interface {
	Probe(ctx context.Context) error
}

// The sender when no channel configured one - a dev default, which a real mail provider will refuse to send from
const FallbackFromAddress = "no-reply@skelet.local"

// One From header from a display name and an address - net/mail quotes or encodes the name as it needs, so "Shop, Inc" stays one mailbox and "Mode Müller" survives, where concatenating them read as two addresses
// SenderHeader is a store's From line - its configured sender name, else the store's own name, since an empty From is refused by every relay
func SenderHeader(senderName, storeName, addr string) string {
	if strings.TrimSpace(senderName) == "" {
		senderName = storeName
	}
	return FromHeader(senderName, addr)
}

func FromHeader(name, addr string) string {
	name, addr = strings.TrimSpace(name), strings.TrimSpace(addr)
	if addr == "" {
		addr = FallbackFromAddress
	}
	if name == "" {
		return addr
	}
	return (&mail.Address{Name: name, Address: addr}).String()
}
