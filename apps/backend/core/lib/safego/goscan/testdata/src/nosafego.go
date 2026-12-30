package sites

import "context"

type safego struct{}

func (safego) Recover(context.Context, string) {}

// A value that happens to be called safego is not the package: this file does not import it
func lookalike(ctx context.Context) {
	var safego safego
	go func() {
		defer safego.Recover(ctx, "not the package")
	}()
}
