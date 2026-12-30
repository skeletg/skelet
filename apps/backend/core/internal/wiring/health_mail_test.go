package wiring

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/internal/health"
	"github.com/skeletg/skelet/apps/backend/core/lib/email"
)

// Greets, answers EHLO and QUIT: a relay that would take mail from this server
func answeringRelay(t *testing.T) *email.SMTPSender {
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
			go func() {
				defer conn.Close()
				_, _ = conn.Write([]byte("220 relay.test ESMTP\r\n"))
				buf := make([]byte, 512)
				for {
					n, err := conn.Read(buf)
					if err != nil {
						return
					}
					if strings.HasPrefix(strings.ToUpper(string(buf[:n])), "QUIT") {
						_, _ = conn.Write([]byte("221 bye\r\n"))
						return
					}
					_, _ = conn.Write([]byte("250 relay.test\r\n"))
				}
			}()
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	return &email.SMTPSender{Host: host, Port: port}
}

// The mail check is BAD while the relay cannot be reached, and says why; OK when it answers; OFF where no relay is configured
func TestTheMailCheckFollowsTheRelay(t *testing.T) {
	ctx := context.Background()

	if got := mailHealth(ctx, answeringRelay(t)); got.Status != health.StatusOK {
		t.Errorf("a relay that answers reads %+v", got)
	}

	down := mailHealth(ctx, &email.SMTPSender{Host: "127.0.0.1", Port: "1"})
	if down.Status != health.StatusBad || down.Detail != "unreachable" {
		t.Errorf("a relay that is down reads %+v", down)
	}
	if !strings.Contains(down.Hint, "the mail server could not be reached") || !strings.Contains(down.Hint, "connection refused") {
		t.Errorf("the hint does not say why: %q", down.Hint)
	}

	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_PORT", "")
	for name, env := range map[string]string{"development, mail to the log": "development", "nothing set anywhere else": "production"} {
		if got := mailHealth(ctx, email.New(env)); got.Status != health.StatusOff || !strings.Contains(got.Hint, "SMTP_HOST") {
			t.Errorf("%s reads %+v", name, got)
		}
	}
}

// The check is on the panel, in the delivery group
func TestTheMailCheckIsRegistered(t *testing.T) {
	r := health.NewRegistry()
	registerDeliveryChecks(r, healthDeps{Email: &email.SMTPSender{Host: "127.0.0.1", Port: "1"}})
	for _, g := range r.Run(context.Background(), time.Now()).Groups {
		if g.Key != "delivery" {
			continue
		}
		for _, c := range g.Checks {
			if c.Key == "mail" {
				if c.Result.Status != health.StatusBad {
					t.Errorf("the mail check reads %+v", c.Result)
				}
				return
			}
		}
	}
	t.Fatal("no delivery / mail check ran")
}
