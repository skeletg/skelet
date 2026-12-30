package sites

import (
	"context"
	clock "time"

	sg "github.com/skeletg/skelet/apps/backend/core/lib/safego"
)

// The names follow the imports, not the spelling
func aliased(ctx context.Context) {
	sg.Go(ctx, "under another name", func(context.Context) {})
	go func() {
		defer sg.Recover(ctx, "under another name")
	}()
	clock.AfterFunc(clock.Second, func() {})
}
