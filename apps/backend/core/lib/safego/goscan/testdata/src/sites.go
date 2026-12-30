// Package sites is read by goscan's tests, never compiled: every way a goroutine starts, recovered and not
package sites

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/skeletg/skelet/apps/backend/core/lib/safego"
)

type service struct{ wg sync.WaitGroup }

func (s *service) run(context.Context) {}

func (s *service) Start(ctx context.Context) {
	safego.Go(ctx, "the door", s.run) // want: recovered, by safego.Go

	go func() { // want: recovered, opens with the defer
		defer safego.Recover(ctx, "opens with it")
		s.run(ctx)
	}()

	go func() { // want: recovered, the defers it opens with include it
		defer s.wg.Done()
		defer safego.Recover(ctx, "second of two defers")
		s.run(ctx)
	}()

	go func() { // want: recovered, a deferred function that calls Caught
		defer func() {
			if safego.Caught(ctx, "owes an answer", recover()) {
				s.wg.Done()
			}
		}()
		s.run(ctx)
	}()

	go func() { // want: NOT recovered, nothing deferred
		s.run(ctx)
	}()

	go func() { // want: NOT recovered, the defer comes after work that can panic
		s.run(ctx)
		defer safego.Recover(ctx, "too late")
	}()

	go func() { // want: NOT recovered, its own recover is not safego's
		defer func() { _ = recover() }()
		s.run(ctx)
	}()

	go s.run(ctx) // want: NOT recovered, a named function the scan cannot read

	go s.run(ctx) //safego:recovered run recovers each pass itself

	//safego:recovered only waits on the context
	go func() {
		<-ctx.Done()
	}()
}

func groups(ctx context.Context, s *service) error {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { // want: recovered
		defer safego.Recover(gctx, "group member")
		return nil
	})
	g.Go(func() error { // want: NOT recovered
		return nil
	})
	var wg sync.WaitGroup
	wg.Go(func() { s.run(ctx) })                                        // want: NOT recovered
	wg.Go(work(ctx))                                                    //safego:recovered work returns a function that recovers
	wg.Go(func() { defer safego.Recover(ctx, "one line"); s.run(ctx) }) // want: recovered
	wg.Wait()
	return g.Wait()
}

func work(context.Context) func() { return func() {} }

func timers(ctx context.Context, s *service) {
	time.AfterFunc(time.Second, func() { // want: recovered
		defer safego.Recover(ctx, "debounced flush")
		s.run(ctx)
	})
	time.AfterFunc(time.Second, func() { s.run(ctx) }) // want: NOT recovered
	time.AfterFunc(time.Second, s.flush)               // want: NOT recovered, named
	t := time.NewTimer(time.Second)                    // not a site
	_ = t
}

func (s *service) flush() {}

// A directive that holds nothing up
func stray(ctx context.Context) {
	//safego:recovered there is no goroutine on the line below
	_ = ctx.Err()

	go func() { <-ctx.Done() }() //safego:recovered
}

// Not sites: a method named Go that is handed no function, and a field called Go
type runner struct{ Go func() }

func (r runner) call() {
	r.Go()
	var b builder
	b.Go("north", 3)
}

type builder struct{}

func (builder) Go(string, int) {}
