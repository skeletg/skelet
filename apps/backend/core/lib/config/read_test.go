package config

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// reads answers every setting the same way
type reads struct {
	s   string
	b   bool
	n   int64
	err error
}

func (r reads) GetString(context.Context, string, Scope) (string, error) { return r.s, r.err }
func (r reads) GetBool(context.Context, string, Scope) (bool, error)     { return r.b, r.err }
func (r reads) GetInt(context.Context, string, Scope) (int64, error)     { return r.n, r.err }

func TestASettingThatReadsIsReturnedAndNothingIsLogged(t *testing.T) {
	log := applogtest.Capture(t)
	r := reads{s: "Acme", b: true, n: 7}
	if String(t.Context(), r, "general/store/name", DefaultScope) != "Acme" || !Bool(t.Context(), r, "a/b/c", DefaultScope) || Int(t.Context(), r, "a/b/d", DefaultScope) != 7 {
		t.Fatal("a setting that reads comes back as it is")
	}
	if len(log.Records()) != 0 {
		t.Fatalf("want no lines, got:\n%s", log)
	}
}

func TestASettingThatCannotBeReadIsUnsetAndNamedInTheLogOnceAMinute(t *testing.T) {
	log := applogtest.Capture(t)
	unreadSettings = applog.NewThrottle(time.Minute, 1024)
	r := reads{err: errors.New("connection refused")}

	for range 50 { // every request asks again
		if String(t.Context(), r, "general/contact/email_from_name", DefaultScope) != "" {
			t.Fatal("a setting that cannot be read is unset")
		}
	}
	if Bool(t.Context(), r, "outreach/forms/enabled", DefaultScope) || Int(t.Context(), r, "cart/offer/days", DefaultScope) != 0 {
		t.Fatal("a setting that cannot be read is unset")
	}

	recs := log.Named("setting unreadable, read as unset")
	if len(recs) != 3 {
		t.Fatalf("want one line per setting, got %d:\n%s", len(recs), log)
	}
	if recs[0].Level != slog.LevelWarn || recs[0].Text("path") != "general/contact/email_from_name" || recs[0].Text("err") != "connection refused" {
		t.Fatalf("the line does not name the setting and the reason: %+v", recs[0])
	}
}

func TestTheSameSettingInAnotherScopeIsItsOwnLine(t *testing.T) {
	log := applogtest.Capture(t)
	unreadSettings = applog.NewThrottle(time.Minute, 1024)
	r := reads{err: errors.New("connection refused")}
	shop := uuid.New()

	String(t.Context(), r, "general/store/name", DefaultScope)
	String(t.Context(), r, "general/store/name", Scope{Kind: ScopeChannel, ChannelID: &shop})

	if got := len(log.Named("setting unreadable, read as unset")); got != 2 {
		t.Fatalf("want a line per scope, got %d:\n%s", got, log)
	}
}
