package emailtemplate

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// An engine with one more filter, which panics the way a bug in the engine or in one of ours would
func withAFilterThatPanics(t *testing.T) {
	t.Helper()
	engine := newLiquidEngine()
	engine.RegisterFilter("explode", func(string) string { panic("index out of range in a filter") })
	was := liquidEngine
	liquidEngine = engine
	t.Cleanup(func() { liquidEngine = was })
}

// The trial render runs in a goroutine of its own, so a template that panics the renderer used to end the Signals process on Save - for every shop on it.
// It is refused as the template's fault, by its code, and the panic is in the log with its stack
func TestATemplateThatPanicsTheRendererIsRefusedAtSave(t *testing.T) {
	withAFilterThatPanics(t)
	logs := applogtest.Capture(t)
	svc := NewService(fakeRepo{}, nil)

	err := svc.SaveBlock(context.Background(), scripted(`Hello {{ customer.firstName | explode }}`))
	if err == nil {
		t.Fatal("a template that panics the renderer was saved")
	}
	if apperr.ClassOf(err) != apperr.ClassValidation || apperr.CodeOf(err) != "EMAIL_SCRIPT_RENDER_FAILED" {
		t.Errorf("refused as %s %s (%v), want VALIDATION EMAIL_SCRIPT_RENDER_FAILED", apperr.ClassOf(err), apperr.CodeOf(err), err)
	}
	if strings.Contains(err.Error(), "index out of range") {
		t.Errorf("the panic's own words reached the admin: %v", err)
	}
	panics := logs.Named("goroutine panicked")
	if len(panics) != 1 || panics[0].Level != slog.LevelError || panics[0].Text("what") != "emailtemplate: liquid render" ||
		panics[0].Text("panic") != "index out of range in a filter" || panics[0].Text("stack") == "" {
		t.Errorf("want one record for the render, with its stack; logged:\n%s", logs)
	}

	if err := svc.SaveBlock(context.Background(), scripted(`Hello {{ customer.firstName }}`)); err != nil {
		t.Errorf("an ordinary block was refused after the panic: %v", err)
	}
}

// A block saved before the engine learned to panic on it is met at send time, in the send's own goroutine. The mail goes out with the plainly
// interpolated body, as for any template error
func TestATemplateThatPanicsTheRendererAtSendFallsBackToThePlainBody(t *testing.T) {
	withAFilterThatPanics(t)
	logs := applogtest.Capture(t)
	svc := NewService(fakeRepo{}, nil)

	html, text := svc.renderScriptedHTML(scripted(`Hello {{ customer.firstName | explode }}`), map[string]string{"customer.firstName": "Sam"}, renderCtx{})
	if !strings.Contains(html, "Hello") || strings.Contains(html, "index out of range") {
		t.Errorf("html = %q, want the plain body and nothing of the panic", html)
	}
	if strings.TrimSpace(text) == "" {
		t.Error("the plain-text part is empty")
	}
	if n := len(logs.Named("goroutine panicked")); n != 1 {
		t.Errorf("%d panic records, want the one render's; logged:\n%s", n, logs)
	}
}
