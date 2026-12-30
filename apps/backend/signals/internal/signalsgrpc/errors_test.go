package signalsgrpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/signals/internal/behavioralsegment"
	"github.com/skeletg/skelet/apps/backend/signals/internal/board"
	"github.com/skeletg/skelet/apps/backend/signals/internal/campaign"
	"github.com/skeletg/skelet/apps/backend/signals/internal/flow"
)

// A refusal travels as the code its class has and with its own sentence, which is what the admin reads - and writes nothing to the log.
// The wording decides nothing: an error that only says "not found" is not a NotFound
func TestARefusalTravelsAsItsClassWithItsMessage(t *testing.T) {
	logs := applogtest.Capture(t)
	for name, tc := range map[string]struct {
		err  error
		want codes.Code
		says string
	}{
		"what the caller sent":            {apperr.Invalid("email name is required"), codes.InvalidArgument, "email name is required"},
		"a validation wrapped on its way": {fmt.Errorf("block 2: %w", apperr.Invalid("video block: add the video URL")), codes.InvalidArgument, "block 2: video block: add the video URL"},
		"a thing that is not there":       {apperr.NotFound("revision"), codes.NotFound, "revision not found"},
		"a registered sentinel":           {fmt.Errorf("%w: name is required", flow.ErrInvalid), codes.InvalidArgument, "invalid flow: name is required"},
		"a registered miss":               {flow.ErrNotFound, codes.NotFound, "flow not found"},
		"a state that forbids it":         {apperr.Conflict("another email group already uses that name"), codes.Aborted, "another email group already uses that name"},
		"something the caller may not do": {board.ErrForbidden, codes.PermissionDenied, "you can't do that on this board"},
		"a caller nobody knows":           {apperr.New("UNAUTHENTICATED", apperr.ClassAuth, "sign in first"), codes.Unauthenticated, "sign in first"},
		"more than the suite will take":   {apperr.New("SPINE_BUFFER_FULL", apperr.ClassRateLimited, "ingest buffer full"), codes.ResourceExhausted, "ingest buffer full"},
		"a refusal that kept its cause":   {apperr.Invalid("that date does not parse").Because(errors.New("parsing time \"x\"")), codes.InvalidArgument, "that date does not parse"},
	} {
		st, _ := status.FromError(grpcErr(context.Background(), tc.err))
		if st.Code() != tc.want || st.Message() != tc.says {
			t.Errorf("%s: answered %s %q, want %s %q", name, st.Code(), st.Message(), tc.want, tc.says)
		}
	}
	if n := len(logs.Named("signals grpc error")); n != 0 {
		t.Errorf("refusals wrote %d error lines, want none:\n%s", n, logs)
	}
}

// A fault tells the caller nothing of what went wrong and tells the log all of it, under the request's id
func TestAFaultIsScrubbedAndItsCauseIsLogged(t *testing.T) {
	for name, tc := range map[string]struct {
		err              error
		want             codes.Code
		says             string
		cause, code, cls string
	}{
		"an error with no class":               {fmt.Errorf("load campaign: %w", errors.New("pq: connection refused")), codes.Internal, "internal error", "pq: connection refused", "", ""},
		"one that only says not found":         {errors.New("relation \"campaigns\" not found in the catalog"), codes.Internal, "internal error", "not found in the catalog", "", ""},
		"a state the code should not be in":    {apperr.Internal("count members").Because(errors.New("clickhouse: read timeout")), codes.Internal, "internal error", "clickhouse: read timeout", "INTERNAL", "INTERNAL"},
		"a subsystem that is not wired":        {apperr.Unavailable("lens: no object store, which is where replay chunks live"), codes.Internal, "internal error", "no object store", "NOT_CONFIGURED", "UNAVAILABLE"},
		"an upstream that answered an error":   {apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "storefront api answered 502"), codes.Internal, "internal error", "storefront api answered 502", "PROVIDER_BAD_RESPONSE", "UNAVAILABLE"},
		"a classified fault under a plain one": {fmt.Errorf("render: %w", apperr.Internalf("the %q email group is missing", "transactional")), codes.Internal, "internal error", "email group is missing", "INTERNAL", "INTERNAL"},
	} {
		logs := applogtest.Capture(t)
		ctx := applog.WithRequestID(context.Background(), "req-fault")
		st, _ := status.FromError(grpcErr(ctx, tc.err))
		if st.Code() != tc.want || st.Message() != tc.says {
			t.Errorf("%s: answered %s %q, want %s %q and nothing of the cause", name, st.Code(), st.Message(), tc.want, tc.says)
		}
		lines := logs.Named("signals grpc error")
		if len(lines) != 1 {
			t.Fatalf("%s: want one line, logged:\n%s", name, logs)
		}
		l := lines[0]
		if l.Level != slog.LevelError || l.Text("request_id") != "req-fault" || l.Text("grpc_code") != tc.want.String() ||
			!strings.Contains(l.Text("err"), tc.cause) || l.Text("code") != tc.code || l.Text("class") != tc.cls {
			t.Errorf("%s: want an Error line with the cause, the code answered and the request's id, logged:\n%s", name, logs)
		}
	}
}

// UNAVAILABLE on this wire says the suite could not be reached: core retries the write and the dashboard tells every admin Signals is down.
// So only what already travelled as that still does - a test send the provider failed - and its words stay in the log
func TestOnlyAFailedTestSendTravelsAsUnavailable(t *testing.T) {
	logs := applogtest.Capture(t)
	failed := fmt.Errorf("%w: %w", campaign.ErrSendFailed, errors.New("smtp: 451 try later"))
	st, _ := status.FromError(campaignErr(applog.WithRequestID(context.Background(), "req-test-send"), failed))
	if st.Code() != codes.Unavailable || st.Message() != "internal error" {
		t.Errorf("answered %s %q, want Unavailable with nothing of the provider's words", st.Code(), st.Message())
	}
	lines := logs.Named("signals grpc error")
	if len(lines) != 1 || lines[0].Text("request_id") != "req-test-send" || lines[0].Text("code") != "CAMPAIGN_TEST_SEND_FAILED" || !strings.Contains(lines[0].Text("err"), "smtp: 451 try later") {
		t.Errorf("want the provider's words in one line under the request's id, logged:\n%s", logs)
	}
	for name, err := range map[string]error{
		"a feature that is not wired":       apperr.Unavailable("sms sender not configured"),
		"a provider that answered an error": apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "sms: twilio status 503"),
	} {
		if got := status.Code(campaignErr(context.Background(), err)); got != codes.Internal {
			t.Errorf("%s -> %v, want Internal: the suite answered, it is not down", name, got)
		}
	}
}

// What a handler already decided stands, and nil stays nil
func TestAStatusAndNilPassThroughUntouched(t *testing.T) {
	logs := applogtest.Capture(t)
	if err := grpcErr(context.Background(), nil); err != nil {
		t.Errorf("nil became %v", err)
	}
	made := status.Error(codes.FailedPrecondition, "the segment engine is not configured")
	if got := grpcErr(context.Background(), made); got != made { //nolint:errorlint // the same value, not an equal one: nothing may rebuild it
		t.Errorf("a status came back as %v", got)
	}
	if n := len(logs.Named("signals grpc error")); n != 0 {
		t.Errorf("wrote %d error lines, want none:\n%s", n, logs)
	}
}

// A definition's sentinels are named for a Go reader; the admin reads them without the package in front
func TestADefinitionErrorLosesItsPackagePrefix(t *testing.T) {
	st, _ := status.FromError(definitionError(context.Background(), fmt.Errorf("%w", behavioralsegment.ErrEmptyGroup)))
	if st.Code() != codes.InvalidArgument || st.Message() != "a group needs at least one condition" {
		t.Errorf("answered %s %q", st.Code(), st.Message())
	}
	if got := status.Code(definitionError(context.Background(), behavioralsegment.ErrNotBehavioral)); got != codes.FailedPrecondition {
		t.Errorf("not behavioral -> %v, want FailedPrecondition", got)
	}
	if got := status.Code(definitionError(context.Background(), errors.New("clickhouse: read timeout"))); got != codes.Internal {
		t.Errorf("a storage failure -> %v, want Internal", got)
	}
}

// Core reads a refusal of a moment as "no flow wanted it" and lets it go, so a moment no flow could take must never travel as one - whatever class the failure has
func TestAMomentNoFlowCouldTakeIsNeverARefusal(t *testing.T) {
	logs := applogtest.Capture(t)
	missing := apperr.NotFoundf("email node n1: library email %q is not one of the flow's channel", "e1")
	_, err := enrollAnswer(applog.WithRequestID(context.Background(), "req-enroll"), "order_shipped", 0, missing)
	st, _ := status.FromError(err)
	if st.Code() != codes.Internal || st.Message() != "internal error" {
		t.Fatalf("answered %s %q, want Internal with nothing of the cause", st.Code(), st.Message())
	}
	lines := logs.Named("signals grpc error")
	if len(lines) != 1 || lines[0].Text("request_id") != "req-enroll" || !strings.Contains(lines[0].Text("err"), "enroll order_shipped") || !strings.Contains(lines[0].Text("err"), "library email") {
		t.Errorf("want the cause in one line under the request's id, logged:\n%s", logs)
	}
}
