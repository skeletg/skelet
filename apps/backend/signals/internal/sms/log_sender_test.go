package sms

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// The development sender's line is the message: it goes through the structured logger, under the id of the call that sent it
func TestTheDevelopmentSenderLogsTheMessageUnderTheCallsId(t *testing.T) {
	logs := applogtest.Capture(t)
	if err := (LogSender{}).Send(applog.WithRequestID(context.Background(), "req-sms"), "+15550100", "Your order shipped"); err != nil {
		t.Fatal(err)
	}
	lines := logs.Named("sms: logged, not sent")
	if len(lines) != 1 || lines[0].Text("request_id") != "req-sms" || lines[0].Text("to") != "+15550100" || lines[0].Text("body") != "Your order shipped" {
		t.Errorf("want one line with the recipient, the body and the call's id, logged:\n%s", logs)
	}
}
