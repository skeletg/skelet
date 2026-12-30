package applog

import (
	"context"
	"errors"
	"log/slog"
)

// Survived logs an error the caller carries on without. msg says what the reader got in its place ("cart lines keep their stored names"), and attrs name the record it concerns.
// A nil err logs nothing, so the call sits straight under the one that may fail. A request that was cancelled is not a failure of what it was reading
func Survived(ctx context.Context, err error, msg string, attrs ...any) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	slog.WarnContext(ctx, msg, append(attrs, "err", err)...)
}
