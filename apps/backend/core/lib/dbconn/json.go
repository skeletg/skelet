package dbconn

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// DecodeJSON reads a stored JSON column into dst, for code that carries on with dst as it stands when the column cannot be read. The caller gets its default either way; this is where the operator learns that a row holds something the code no longer understands, and which row. column is "table.column", row whatever finds the row again - its id, a slug, a composite key as text.
//
// An empty column is nothing to read, not a failure. It reports false only when the column could not be read, and then dst holds whatever was decoded before the value that did not fit.
//
// One unreadable row is read again by every request that touches it, so the warning for a column and row is written once a minute, not once a read
func DecodeJSON(ctx context.Context, column string, row any, raw []byte, dst any) bool {
	if len(raw) == 0 {
		return true
	}
	err := json.Unmarshal(raw, dst)
	if err == nil {
		return true
	}
	if unreadable.first(column + "\x00" + fmt.Sprint(row)) {
		slog.WarnContext(ctx, "stored json unreadable", "column", column, "row", row, "bytes", len(raw), "err", err)
	}
	return false
}

const (
	unreadableEvery = time.Minute
	unreadableKeep  = 4096 // rows remembered; past it the memory starts over, which costs a repeated line and nothing else
)

var unreadable = &warned{at: map[string]time.Time{}}

type warned struct {
	mu sync.Mutex
	at map[string]time.Time
}

func (w *warned) first(key string) bool {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	if last, ok := w.at[key]; ok && now.Sub(last) < unreadableEvery {
		return false
	}
	if len(w.at) >= unreadableKeep {
		clear(w.at)
	}
	w.at[key] = now
	return true
}
