package dbconn

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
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
	if unreadable.First(column + "\x00" + fmt.Sprint(row)) {
		slog.WarnContext(ctx, "stored json unreadable", "column", column, "row", row, "bytes", len(raw), "err", err)
	}
	return false
}

// rows remembered; past it the memory starts over
var unreadable = applog.NewThrottle(time.Minute, 4096)
