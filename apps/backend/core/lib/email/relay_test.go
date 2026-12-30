package email

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A relay that speaks enough SMTP for one conversation. replies overrides what it answers to a command (by its first word); auth makes it offer sign-in
type fakeRelay struct {
	replies map[string]string
	auth    bool

	mu       sync.Mutex
	accepted int // messages taken to the end
	said     []string
}

func (f *fakeRelay) reply(cmd, normal string) string {
	if r, ok := f.replies[cmd]; ok {
		return r
	}
	return normal
}

func (f *fakeRelay) start(t *testing.T) *SMTPSender {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	s := &SMTPSender{Host: host, Port: port}
	if f.auth {
		s.Username, s.Password = "shop", "secret"
	}
	return s
}

func (f *fakeRelay) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	say := func(line string) { fmt.Fprintf(conn, "%s\r\n", line) }
	say(f.reply("GREETING", "220 relay.test ESMTP"))
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.Fields(line + " x")[0])
		f.mu.Lock()
		f.said = append(f.said, cmd)
		f.mu.Unlock()
		switch cmd {
		case "EHLO", "HELO":
			if f.auth {
				say("250-relay.test")
				say("250 AUTH PLAIN")
			} else {
				say("250 relay.test")
			}
		case "AUTH":
			say(f.reply("AUTH", "235 2.7.0 accepted"))
		case "MAIL":
			say(f.reply("MAIL", "250 2.1.0 ok"))
		case "RCPT":
			if f.reply("RCPT", "") == "say nothing" {
				_, _ = io.Copy(io.Discard, conn) // until the sender gives up
				return
			}
			say(f.reply("RCPT", "250 2.1.5 ok"))
		case "DATA":
			answer := f.reply("DATA", "354 go ahead")
			say(answer)
			if !strings.HasPrefix(answer, "354") {
				continue
			}
			for {
				body, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if body == ".\r\n" {
					break
				}
			}
			end := f.reply("END", "250 2.0.0 queued")
			if strings.HasPrefix(end, "250") {
				f.mu.Lock()
				f.accepted++
				f.mu.Unlock()
			}
			say(end)
		case "QUIT":
			say("221 2.0.0 bye")
			return
		default:
			say("502 5.5.2 not implemented")
		}
	}
}

func (f *fakeRelay) taken() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accepted
}

func (f *fakeRelay) heard(cmd string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.said, cmd)
}

var letter = Message{From: "Shop <shop@example.test>", To: "ana@example.test", Subject: "Your order", TextBody: "thanks", HTMLBody: "<p>thanks</p>"}

func isMailOutage(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: sent", name)
	}
	v := apperr.Resolve(context.Background(), fmt.Errorf("send order mail: %w", err))
	if v.Code != "MAIL_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepMail {
		t.Fatalf("%s: resolved to %s/%v (dependency %q): %v", name, v.Code, v.Class, v.Dependency, err)
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("%s: the outage is not marked retryable", name)
	}
	if errors.Is(err, ErrRejected) {
		t.Errorf("%s: also reads as a refusal of the address", name)
	}
}

func TestARelayThatAnswersTakesTheMailAndPassesTheProbe(t *testing.T) {
	relay := &fakeRelay{}
	sender := relay.start(t)
	if err := sender.Send(context.Background(), letter); err != nil {
		t.Fatalf("send: %v", err)
	}
	if relay.taken() != 1 {
		t.Errorf("the relay took %d messages", relay.taken())
	}

	probed := &fakeRelay{auth: true}
	if err := probed.start(t).Probe(context.Background()); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !probed.heard("AUTH") || !probed.heard("QUIT") {
		t.Error("the probe did not sign in and say goodbye")
	}
	if probed.heard("MAIL") || probed.heard("RCPT") || probed.heard("DATA") || probed.taken() != 0 {
		t.Error("the probe sent mail")
	}
}

// Everything short of the relay refusing the recipient for good is the relay being unavailable: a send later may go through
func TestARelayThatCannotTakeTheMailNowIsAMailOutage(t *testing.T) {
	ctx := context.Background()
	down := &SMTPSender{Host: "127.0.0.1", Port: "1"}
	err := down.Send(ctx, letter)
	isMailOutage(t, "a closed port", err)
	if ae, _ := apperr.AsAppError(err); ae == nil || ae.Op != "smtp dial" {
		t.Errorf("the step is not named: %v", err)
	}
	if !strings.Contains(apperr.Describe(err), "connection refused") {
		t.Errorf("the refused dial is not kept for the log: %q", apperr.Describe(err))
	}
	isMailOutage(t, "a probe of a closed port", down.Probe(ctx))

	for name, relay := range map[string]*fakeRelay{
		"a greeting that turns the server away": {replies: map[string]string{"GREETING": "554 5.7.1 no service for you"}},
		"a sign-in it refuses":                  {auth: true, replies: map[string]string{"AUTH": "535 5.7.8 authentication credentials invalid"}},
		"a sender it does not allow":            {replies: map[string]string{"MAIL": "550 5.7.1 sender not permitted"}},
		"try later, to the recipient":           {replies: map[string]string{"RCPT": "451 4.7.1 greylisted, try again later"}},
		"try later, to the message":             {replies: map[string]string{"END": "452 4.3.1 insufficient system storage"}},
	} {
		isMailOutage(t, name, relay.start(t).Send(ctx, letter))
		if relay.taken() != 0 {
			t.Errorf("%s: the relay took the message", name)
		}
	}
	isMailOutage(t, "a probe that cannot sign in", (&fakeRelay{auth: true, replies: map[string]string{"AUTH": "535 5.7.8 authentication credentials invalid"}}).start(t).Probe(ctx))
}

// A permanent reply to the recipient, to DATA or to the message is a verdict on the address: a refusal the caller reads, with what the relay said kept for the log
func TestARelayThatRefusesTheRecipientForGoodIsARejection(t *testing.T) {
	for name, relay := range map[string]*fakeRelay{
		"at RCPT":        {replies: map[string]string{"RCPT": "550 5.1.1 user unknown"}},
		"at DATA":        {replies: map[string]string{"DATA": "554 5.7.1 recipient rejected"}},
		"at the message": {replies: map[string]string{"END": "552 5.2.2 mailbox full for good"}},
	} {
		err := relay.start(t).Send(context.Background(), letter)
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("%s: answered %v", name, err)
		}
		v := apperr.Resolve(context.Background(), err)
		if v.Code != "MAIL_REJECTED" || v.Class != apperr.ClassValidation || v.Dependency != "" {
			t.Errorf("%s: resolved to %s/%v (dependency %q)", name, v.Code, v.Class, v.Dependency)
		}
		if err.Error() != "the mail server refused this address" {
			t.Errorf("%s: the caller would read %q", name, err.Error())
		}
		if got := apperr.Describe(err); !strings.Contains(got, "5.") || !strings.Contains(got, "smtp ") {
			t.Errorf("%s: what the relay said is not kept for the log: %q", name, got)
		}
	}
}

// A conversation cut by a request that has ended is neither the relay's fault nor the address's
func TestASendCutByItsContextIsNeither(t *testing.T) {
	slow := &fakeRelay{}
	sender := slow.start(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := sender.Send(ctx, letter)
	if err == nil || errors.Is(err, ErrRejected) {
		t.Fatalf("answered %v", err)
	}
	if dep, named := apperr.DependencyOf(err); named {
		t.Errorf("named an outage of %q", dep)
	}
}

// A context at its deadline whose own timer has not fired yet: Err is still nil. The conversation's socket carries the context's deadline, so it fails at this instant
type atItsDeadline struct{ context.Context }

func (atItsDeadline) Deadline() (time.Time, bool) { return time.Now().Add(-time.Millisecond), true }

// A relay that goes silent, under a send with little time left: the send ran out of time. It is a TIMEOUT every time, and never the relay's outage
func TestASendCutAtItsDeadlineIsATimeoutNotTheRelaysOutage(t *testing.T) {
	sender := (&fakeRelay{replies: map[string]string{"RCPT": "say nothing"}}).start(t)
	for i := range 20 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		err := sender.Send(ctx, letter)
		if err == nil {
			t.Fatal("a silent relay took the mail")
		}
		if dep, named := apperr.DependencyOf(err); named {
			t.Fatalf("attempt %d: named an outage of %q for a send that ran out of time: %v", i, dep, apperr.Describe(err))
		}
		if v := apperr.Resolve(ctx, err); v.Code != apperr.CodeTimeout {
			t.Fatalf("attempt %d: resolved to %s, want %s", i, v.Code, apperr.CodeTimeout)
		}
		cancel()
	}

	timeout := &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}
	if _, named := apperr.DependencyOf(relayErr(atItsDeadline{context.Background()}, "smtp rcpt", timeout, aboutTheRecipient)); named {
		t.Error("the instant before the context's timer fires, the socket's timeout read as the relay's outage")
	}
	if _, named := apperr.DependencyOf(relayErr(context.Background(), "smtp rcpt", timeout, aboutTheRecipient)); !named {
		t.Error("the conversation's own timeout, under a context with time left, is the relay not answering")
	}
}

// The send path reads these to decide what becomes a hard bounce. What the sender says is read exactly; the words of any other sender are read as before
func TestABounceIsReadFromWhatTheSenderSaid(t *testing.T) {
	ctx := context.Background()
	send := func(relay *fakeRelay) error { return relay.start(t).Send(ctx, letter) }
	for name, tc := range map[string]struct {
		err                error
		permanent, matched bool
	}{
		"the recipient refused for good":  {send(&fakeRelay{replies: map[string]string{"RCPT": "550 5.1.1 user unknown"}}), true, true},
		"try later":                       {send(&fakeRelay{replies: map[string]string{"RCPT": "451 4.7.1 greylisted"}}), false, true},
		"wrapped on the way up":           {fmt.Errorf("email node n1 send to ana@example.test: %w", send(&fakeRelay{replies: map[string]string{"RCPT": "550 5.1.1 user unknown"}})), true, true},
		"a relay that cannot be reached":  {(&SMTPSender{Host: "127.0.0.1", Port: "1"}).Send(ctx, letter), false, false},
		"a sign-in the relay refuses":     {send(&fakeRelay{auth: true, replies: map[string]string{"AUTH": "535 5.7.8 authentication credentials invalid"}}), false, false},
		"a sender the relay refuses":      {send(&fakeRelay{replies: map[string]string{"MAIL": "550 5.7.1 sender not permitted"}}), false, false},
		"a dial that names the mail port": {apperr.Outage(apperr.DepMail, "smtp dial", errors.New("dial tcp 10.0.0.5:587: connect: connection refused")), false, false},
		"another sender's permanent":      {errors.New("provider: 550 5.1.1 user unknown"), true, true},
		"another sender's network error":  {errors.New("dial tcp: i/o timeout"), false, false},
	} {
		if permanent, matched := ClassifyBounce(tc.err); permanent != tc.permanent || matched != tc.matched {
			t.Errorf("%s: (permanent=%v, matched=%v), want (%v, %v): %v", name, permanent, matched, tc.permanent, tc.matched, tc.err)
		}
	}
}
