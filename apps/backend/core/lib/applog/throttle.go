package applog

import (
	"sync"
	"time"
)

// Throttle lets a warning about one broken thing through once per window. A row that does not decode or a setting that cannot be read is met again by every request that touches it, and one line says as much as a thousand
type Throttle struct {
	window time.Duration
	keep   int
	mu     sync.Mutex
	at     map[string]time.Time
}

// NewThrottle remembers up to keep keys; past that it starts over, which costs a repeated line and nothing else
func NewThrottle(window time.Duration, keep int) *Throttle {
	return &Throttle{window: window, keep: keep, at: map[string]time.Time{}}
}

// First reports whether key has not been let through within the window, and counts this as its turn
func (t *Throttle) First(key string) bool {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if last, ok := t.at[key]; ok && now.Sub(last) < t.window {
		return false
	}
	if len(t.at) >= t.keep {
		clear(t.at)
	}
	t.at[key] = now
	return true
}
