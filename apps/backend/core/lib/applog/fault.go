package applog

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// Fault is a failure at a seam that knows more than the error says - today a database query: which one, and the line of Go that issued it
// The seam records it and logs nothing: most failed queries are handled (a unique violation becomes a CONFLICT the caller is told about), and only the boundary that ends up logging an error knows whether this was the one behind it
type Fault struct {
	Err    error
	Query  string // the sqlc query name, or the statement's first word
	Origin string // package/file.go:line of the call that issued it
}

const faultsKept = 16 // per request or run; a loop that fails the same query for hours must not grow without bound

type faultBox struct {
	mu     sync.Mutex
	faults []Fault
}

// RecordFault leaves a fault for the boundary to find. A context with no scope - boot, a CLI command - keeps nothing
func RecordFault(ctx context.Context, f Fault) {
	s := scopeOf(ctx)
	if s == nil || s.faults == nil || f.Err == nil {
		return
	}
	s.faults.mu.Lock()
	defer s.faults.mu.Unlock()
	if len(s.faults.faults) == faultsKept {
		copy(s.faults.faults, s.faults.faults[1:])
		s.faults.faults = s.faults.faults[:faultsKept-1]
	}
	s.faults.faults = append(s.faults.faults, f)
}

// FaultFor is the recorded fault whose error is err or is wrapped somewhere inside it - matched by identity, so a query that failed earlier and was handled is never pinned on a later, unrelated error
func FaultFor(ctx context.Context, err error) (Fault, bool) {
	s := scopeOf(ctx)
	if s == nil || s.faults == nil || err == nil {
		return Fault{}, false
	}
	s.faults.mu.Lock()
	defer s.faults.mu.Unlock()
	for _, f := range slices.Backward(s.faults.faults) {
		if errors.Is(err, f.Err) {
			return f, true
		}
	}
	return Fault{}, false
}
