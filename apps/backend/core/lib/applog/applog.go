// Package applog is the slog wiring - one logger built at boot by Setup(env) and stamped onto slog.Default, and a scope kept on the context: what is known about the work in hand (the request's id, the operation, the caller, the channel, a job's run id) is added once with With and written on every line logged with that context
// Log with the context - slog.InfoContext(ctx, ...) - and the line carries the scope. Nobody passes ids by hand (scope.go), and the linter refuses a line that has a context in reach and does not pass it
package applog

import (
	"log/slog"
	"os"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Builds the root logger - JSON in production for log shippers, text in development for readability in the `skelet logs app` tail, with the level from LOG_LEVEL defaulting to info
func Setup(env string) *slog.Logger {
	level := parseLevel(os.Getenv("LOG_LEVEL"))
	opts := &slog.HandlerOptions{
		Level:       level,
		AddSource:   true, // file:line on every line - cheap, the single biggest win for "where did this come from", and it pairs with apperr.Error.Source() at the error site for the full trail
		ReplaceAttr: describeErrors,
	}
	var handler slog.Handler
	if env == "production" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	logger := slog.New(Scoped(handler))
	slog.SetDefault(logger)
	return logger
}

// An error is written with every cause a Because kept out of its message (apperr.Describe). The answer to a caller leaves the cause out; the log line is where it is read,
// and a line that logs "err", err must not lose it - an outage named at its seam says "the cache could not be reached", and the refused dial is the cause.
// Only what this handler writes is rewritten: a handler beside it that reads the error itself, as the reporter's does, is still handed the error
func describeErrors(_ []string, a slog.Attr) slog.Attr {
	if a.Value.Kind() == slog.KindAny {
		if err, ok := a.Value.Any().(error); ok && err != nil {
			a.Value = slog.StringValue(apperr.Describe(err))
		}
	}
	return a
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
