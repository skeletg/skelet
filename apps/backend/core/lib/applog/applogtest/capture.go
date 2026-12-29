// Package applogtest lets a test read what was logged: the records, with the attributes the context's scope added to them
package applogtest

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

type Record struct {
	Level   slog.Level
	Message string
	Attrs   map[string]any
}

// Text is an attribute as a string, "" when the record has none by that name
func (r Record) Text(key string) string {
	v, ok := r.Attrs[key]
	if !ok {
		return ""
	}
	return slog.AnyValue(v).String()
}

type Log struct {
	mu      sync.Mutex
	records []Record
}

// Capture replaces slog's default logger until the test ends with one that keeps every record, scoped the way production's is. The default is process-wide, so a test that captures must not run in parallel
func Capture(t testing.TB) *Log {
	t.Helper()
	l := &Log{}
	prev := slog.Default()
	slog.SetDefault(slog.New(applog.Scoped(&handler{log: l})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return l
}

func (l *Log) Records() []Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Record(nil), l.records...)
}

// Named is every record with exactly this message
func (l *Log) Named(message string) []Record {
	var out []Record
	for _, r := range l.Records() {
		if r.Message == message {
			out = append(out, r)
		}
	}
	return out
}

// At is every record logged at this level
func (l *Log) At(level slog.Level) []Record {
	var out []Record
	for _, r := range l.Records() {
		if r.Level == level {
			out = append(out, r)
		}
	}
	return out
}

func (l *Log) String() string {
	var b strings.Builder
	for _, r := range l.Records() {
		b.WriteString(r.Level.String() + " " + r.Message)
		for k, v := range r.Attrs {
			b.WriteString(" " + k + "=" + slog.AnyValue(v).String())
		}
		b.WriteByte('\n')
	}
	return b.String()
}

type handler struct {
	log   *Log
	attrs []slog.Attr
}

func (h *handler) Enabled(context.Context, slog.Level) bool { return true }

func (h *handler) Handle(_ context.Context, r slog.Record) error {
	rec := Record{Level: r.Level, Message: r.Message, Attrs: map[string]any{}}
	for _, a := range h.attrs {
		rec.Attrs[a.Key] = a.Value.Resolve().Any()
	}
	r.Attrs(func(a slog.Attr) bool {
		rec.Attrs[a.Key] = a.Value.Resolve().Any()
		return true
	})
	h.log.mu.Lock()
	h.log.records = append(h.log.records, rec)
	h.log.mu.Unlock()
	return nil
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{log: h.log, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}

func (h *handler) WithGroup(string) slog.Handler { return h }
