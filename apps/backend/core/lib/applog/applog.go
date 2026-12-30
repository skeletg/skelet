// Package applog is the slog wiring - one logger built at boot by Setup(env) and stamped onto slog.Default, and a scope kept on the context: what is known about the work in hand (the request's id, the operation, the caller, the channel, a job's run id) is added once with With and written on every line logged with that context
// Log with the context - slog.InfoContext(ctx, ...) - and the line carries the scope. Nobody passes ids by hand (scope.go), and the linter refuses a line that has a context in reach and does not pass it
package applog

import (
	"log/slog"
	"os"
	"strings"
)

// Builds the root logger - JSON in production for log shippers, text in development for readability in the `skelet logs app` tail, with the level from LOG_LEVEL defaulting to info
func Setup(env string) *slog.Logger {
	level := parseLevel(os.Getenv("LOG_LEVEL"))
	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: true, // file:line on every line - cheap, the single biggest win for "where did this come from", and it pairs with apperr.Error.Source() at the error site for the full trail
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
