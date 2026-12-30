package sms

import (
	"context"
	"log/slog"
)

// Logs the SMS instead of sending - the local-dev provider, so flows can be exercised without a real gateway
type LogSender struct{}

func (LogSender) Send(ctx context.Context, to, body string) error {
	slog.InfoContext(ctx, "sms: logged, not sent", "to", to, "body", body)
	return nil
}
