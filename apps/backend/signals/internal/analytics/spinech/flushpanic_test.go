package spinech

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
)

// A writer that panics on its first batch and stores every one after
type panickingCH struct {
	mu     sync.Mutex
	calls  int
	stored []string
}

func (c *panickingCH) write(_ context.Context, events []bufEvent) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.calls == 1 {
		var nobody *Store
		_ = nobody.conn // the nil pointer a bug would be
	}
	for _, e := range events {
		c.stored = append(c.stored, e.e.DedupeKey)
	}
	return nil
}

func (c *panickingCH) wrote() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.stored...)
}

// The flush loop is the only thing that empties the buffer. A pass that panics used to end the process; recovered where the goroutine starts it would end
// the loop instead, quietly, with every later event held in memory. It costs the one batch, says so with the stack, and the next pass writes
func TestAFlushThatPanicsCostsItsBatchAndTheLoopGoesOn(t *testing.T) {
	logs := applogtest.Capture(t)
	ch := &panickingCH{}
	s := &Store{
		seen: map[string]struct{}{}, seenRing: make([]string, 64), ids: map[string]pendingIdentity{},
		notify: make(chan struct{}, 1), closed: make(chan struct{}), write: ch.write,
	}
	add := func(key string) {
		s.mu.Lock()
		s.markSeen(key)
		s.buf = append(s.buf, bufEvent{e: analytics.SpineEvent{DedupeKey: key}, props: "{}"})
		s.mu.Unlock()
		s.notify <- struct{}{}
	}
	s.start()

	add("lost")
	deadline := time.Now().Add(10 * time.Second)
	for len(logs.Named("goroutine panicked")) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the pass that panicked logged nothing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	add("next")
	for len(ch.wrote()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("nothing was written after the panic: the flush loop is gone")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(s.closed)
	s.wg.Wait()

	if got := ch.wrote(); len(got) != 1 || got[0] != "next" {
		t.Errorf("stored %v, want only the event queued after the panic", got)
	}
	panics := logs.Named("goroutine panicked")
	if len(panics) != 1 || panics[0].Level != slog.LevelError || panics[0].Text("what") != "spinech: flush pass" || panics[0].Text("stack") == "" {
		t.Errorf("want one record for the pass, with its stack; logged:\n%s", logs)
	}
	s.mu.Lock()
	_, remembered := s.seen["lost"]
	s.mu.Unlock()
	if remembered {
		t.Error("the lost event's dedupe key is still remembered, so the queue's redelivery of it would be swallowed as a repeat")
	}
}
