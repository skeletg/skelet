package config

import (
	"context"
	"log/slog"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// String, Bool and Int are for the callers that treat a setting they cannot read as unset: the zero value comes back, and the reason is logged here, so no caller has to drop it. A caller that must not carry on without the setting calls Get* and returns the error.
// They take whatever reads settings - the Service, or the narrow interface a package declares over it

func String(ctx context.Context, r interface {
	GetString(ctx context.Context, path string, scope Scope) (string, error)
}, path string, scope Scope) string {
	v, err := r.GetString(ctx, path, scope)
	if err != nil {
		unread(ctx, path, scope, err)
	}
	return v
}

func Bool(ctx context.Context, r interface {
	GetBool(ctx context.Context, path string, scope Scope) (bool, error)
}, path string, scope Scope) bool {
	v, err := r.GetBool(ctx, path, scope)
	if err != nil {
		unread(ctx, path, scope, err)
	}
	return v
}

func Int(ctx context.Context, r interface {
	GetInt(ctx context.Context, path string, scope Scope) (int64, error)
}, path string, scope Scope) int64 {
	v, err := r.GetInt(ctx, path, scope)
	if err != nil {
		unread(ctx, path, scope, err)
	}
	return v
}

// One unreadable setting is asked for by every request, so it is named once a minute
var unreadSettings = applog.NewThrottle(time.Minute, 1024)

func unread(ctx context.Context, path string, scope Scope, err error) {
	if unreadSettings.First(scopeKey(scope, path)) {
		slog.WarnContext(ctx, "setting unreadable, read as unset", "path", path, "scope", scopeKey(scope, ""), "err", err)
	}
}
