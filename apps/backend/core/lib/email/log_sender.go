package email

import (
	"context"
	"log/slog"
)

// Logs the message instead of sending - local dev only, since the log stream is the wrong trust boundary for tokens and you lose bounce and complaint signals
type LogSender struct{}

func (LogSender) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	slog.InfoContext(ctx, "email written to the log instead of being sent", "to", msg.To, "from", msg.From, "subject", msg.Subject, "text", msg.TextBody)
	return nil
}
