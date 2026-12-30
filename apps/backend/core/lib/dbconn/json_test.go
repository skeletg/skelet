package dbconn

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// Every line DecodeJSON writes, as decoded records
func captureWarnings(t *testing.T) func() []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(applog.Scoped(slog.NewJSONHandler(&buf, nil))))
	unreadable = applog.NewThrottle(time.Minute, 4096)
	t.Cleanup(func() { slog.SetDefault(prev) })
	return func() []map[string]any {
		t.Helper()
		var out []map[string]any
		for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
			if line == "" {
				continue
			}
			var rec map[string]any
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				t.Fatalf("log line is not JSON: %s", line)
			}
			out = append(out, rec)
		}
		return out
	}
}

type hours struct {
	Open  int `json:"open"`
	Close int `json:"close"`
}

// The code that calls this carries on with a default, so the log line is the only place the broken row is ever named
func TestAnUnreadableColumnIsLoggedWithItsColumnItsRowAndTheRequest(t *testing.T) {
	logged := captureWarnings(t)
	ctx := applog.WithRequestID(context.Background(), "req-7")
	row := uuid.MustParse("01a2c5f0-5bc6-778c-8ce7-4d748a12b446")

	dst := hours{Open: 9}
	if DecodeJSON(ctx, "inventory_locations.hours", row, []byte(`{"open": "nine"}`), &dst) {
		t.Fatal("a value of the wrong type read as fine")
	}
	recs := logged()
	if len(recs) != 1 {
		t.Fatalf("%d lines logged, want 1: %v", len(recs), recs)
	}
	rec := recs[0]
	for key, want := range map[string]any{
		"level": "WARN", "msg": "stored json unreadable", "column": "inventory_locations.hours",
		"row": row.String(), "request_id": "req-7",
	} {
		if rec[key] != want {
			t.Errorf("%s = %v, want %v", key, rec[key], want)
		}
	}
	if err, _ := rec["err"].(string); !strings.Contains(err, "open") {
		t.Errorf("err = %q, want the decoder's own words about the field", rec["err"])
	}
	// What the column holds can be a customer's data: its size is logged, never its content
	if strings.Contains(strings.Join(keys(rec), " "), "raw") || rec["bytes"] != float64(len(`{"open": "nine"}`)) {
		t.Errorf("record = %v, want the size of the value and not the value", rec)
	}
}

func TestAReadableOrEmptyColumnLogsNothing(t *testing.T) {
	logged := captureWarnings(t)
	ctx := context.Background()

	var dst hours
	if !DecodeJSON(ctx, "t.c", 1, []byte(`{"open": 9, "close": 17}`), &dst) || dst != (hours{9, 17}) {
		t.Errorf("a readable column = %+v", dst)
	}
	kept := hours{Open: 8}
	if !DecodeJSON(ctx, "t.c", 2, nil, &kept) || kept.Open != 8 {
		t.Errorf("an empty column changed the default: %+v", kept)
	}
	var m map[string]string
	if !DecodeJSON(ctx, "t.c", 3, []byte(`null`), &m) || m != nil {
		t.Errorf("a JSON null = %v, want it read as nothing", m)
	}
	if recs := logged(); len(recs) != 0 {
		t.Errorf("logged %v, want nothing", recs)
	}
}

// A listing reads the same broken row once per card per request - one line a minute names it just as well
func TestOneBrokenRowIsNotLoggedOnEveryRead(t *testing.T) {
	logged := captureWarnings(t)
	ctx := context.Background()
	var dst hours
	for range 50 {
		DecodeJSON(ctx, "promotion_rules.conditions", "rule-1", []byte(`[`), &dst)
	}
	DecodeJSON(ctx, "promotion_rules.conditions", "rule-2", []byte(`[`), &dst)
	DecodeJSON(ctx, "promotion_rules.actions", "rule-1", []byte(`[`), &dst)
	if recs := logged(); len(recs) != 3 {
		t.Errorf("%d lines for three broken values read 52 times, want 3", len(recs))
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
