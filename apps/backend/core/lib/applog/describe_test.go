package applog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A line that logs an error says why. An outage named at its seam keeps the refused dial out of its message, since the message is what a caller is answered with;
// a warn line beside the fallback that handled it logs "err", err and has to show the dial all the same
func TestALoggedErrorIsWrittenWithTheCauseItsMessageLeavesOut(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{ReplaceAttr: describeErrors}))
	read := func() map[string]any {
		t.Helper()
		var line map[string]any
		if err := json.Unmarshal(out.Bytes(), &line); err != nil {
			t.Fatalf("not one JSON line: %v: %s", err, out.String())
		}
		out.Reset()
		return line
	}
	refused := errors.New("dial tcp 10.0.0.5:6379: connect: connection refused")
	outage := apperr.Outage(apperr.DepCache, "evalsha", refused)
	if strings.Contains(outage.Error(), "refused") {
		t.Fatal("the outage's own message carries its cause, so nothing would be tested")
	}

	log.WarnContext(context.Background(), "cache get error", "err", outage)
	if got, _ := read()["err"].(string); !strings.Contains(got, "the cache could not be reached") || !strings.Contains(got, "connection refused") {
		t.Errorf("as it was returned: err = %q", got)
	}
	log.Warn("session not loaded", "err", fmt.Errorf("load session: %w", outage))
	if got, _ := read()["err"].(string); !strings.HasPrefix(got, "load session: ") || !strings.Contains(got, "connection refused") {
		t.Errorf("wrapped on the way up: err = %q", got)
	}
	log.Warn("declined", slog.Any("err", apperr.Invalid("quantity must be positive").Because(errors.New("strconv: parsing \"x\""))))
	if got, _ := read()["err"].(string); !strings.Contains(got, "quantity must be positive") || !strings.Contains(got, "strconv") {
		t.Errorf("a refusal with a cause: err = %q", got)
	}

	// Everything else is written as it always was
	log.Warn("plain", "err", refused, "count", 3, "name", "x", "nothing", error(nil))
	line := read()
	if line["err"] != refused.Error() || line["count"] != float64(3) || line["name"] != "x" || line["nothing"] != nil {
		t.Errorf("a plain line was rewritten: %v", line)
	}
}
