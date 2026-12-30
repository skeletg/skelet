// Package safego is the one door a goroutine is started through. A panic in a goroutine nobody recovers ends the process - every request in flight with it - and Go
// gives a goroutine no recover it did not write itself. Started here, a panic is one Error record with what the goroutine was for, the panic and its stack, under
// the scope of the context it was given (the request, the job run), and the process lives.
//
// Three shapes, for the three ways a goroutine is started:
//
//	safego.Go(ctx, "reindex after import", func(ctx context.Context) { ... })   // instead of `go func() { ... }()`
//
//	g.Go(func() error {                                                         // a group, a wait group, time.AfterFunc: the first line inside
//		defer safego.Recover(ctx, "carrier quote")
//		...
//	})
//
//	defer func() {                                                              // a goroutine that owes its caller something when it dies
//		if safego.Caught(ctx, "notification stream", recover()) { ... }
//	}()
//
// goscan lists every place a goroutine starts, and the coverage tests fail on one that takes none of the three and does not say, with //safego:recovered, where
// its panic is caught instead
package safego

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
)

// Go runs fn on a new goroutine, under Recover. The goroutine gets ctx as it is: detach it first (context.WithoutCancel) when the work must outlive the request that started it
func Go(ctx context.Context, what string, fn func(context.Context)) {
	go func() {
		defer Recover(ctx, what)
		fn(ctx)
	}()
}

// Recover is deferred as the first line of a goroutine's function: `defer safego.Recover(ctx, "what this goroutine is for")`. A panic is logged and stops there;
// the goroutine ends, and whatever it deferred before this line still runs. It must be the deferred call itself - wrapped in another function it recovers nothing
func Recover(ctx context.Context, what string) {
	if rec := recover(); rec != nil {
		report(ctx, what, rec)
	}
}

// Caught is for a deferred function that has something to do when its goroutine panics - close a stream with an error, hand the failure to whoever waits.
// It is given recover()'s own answer, logs a panic as Recover does, and reports whether there was one:
//
//	defer func() {
//		if safego.Caught(ctx, "render", recover()) {
//			err = errRenderPanicked
//		}
//	}()
func Caught(ctx context.Context, what string, rec any) bool {
	if rec == nil {
		return false
	}
	report(ctx, what, rec)
	return true
}

// One record per panic. The context's scope - the request's id, the run's - is added by the handler, and an Error record reaches the reporter the way every other does
func report(ctx context.Context, what string, rec any) {
	slog.ErrorContext(ctx, "goroutine panicked",
		"what", what,
		"panic", fmt.Sprint(rec),
		"stack", string(debug.Stack()),
	)
}
