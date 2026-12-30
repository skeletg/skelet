package archivefile

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

type panickingSink struct{}

func (panickingSink) Put(_ context.Context, _, _ string, body io.Reader) error {
	buf := make([]byte, 1)
	_, _ = body.Read(buf) // only so the writer side has started
	panic("the storage client fell over")
}

// The sweep deletes rows on Close's word. A sink that panics must cost the archive, be seen in the log, and leave the rows where they are
func TestASinkThatPanicsFailsTheArchiveAndIsLogged(t *testing.T) {
	logs := applogtest.Capture(t)
	f := New(context.Background(), panickingSink{}, "archive/events/2026-01.jsonl.gz")
	for range 3 {
		_ = f.Write(map[string]string{"row": "one"}) // the pipe may already be closed by the failed upload, which is what Close reports
	}
	err := f.Close()
	if err == nil {
		t.Fatal("an archive whose upload panicked closed clean, so its rows would be deleted")
	}
	if apperr.ClassOf(err) != apperr.ClassInternal || !strings.Contains(err.Error(), "archive upload panicked") {
		t.Errorf("closed with %v (%s), want the upload's fault", err, apperr.ClassOf(err))
	}
	panics := logs.Named("goroutine panicked")
	if len(panics) != 1 || panics[0].Level != slog.LevelError || panics[0].Text("what") != "archive upload: archive/events/2026-01.jsonl.gz" ||
		panics[0].Text("stack") == "" {
		t.Errorf("want one record for the upload, with its stack; logged:\n%s", logs)
	}
}
