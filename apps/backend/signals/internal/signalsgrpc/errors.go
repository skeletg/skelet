package signalsgrpc

import (
	"context"
	"log/slog"
	"path/filepath"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// What a caller is told about a failure that is not theirs to correct. The cause stays in the suite's log
const internalMessage = "internal error"

// grpcErr is how an error leaves a handler: as the gRPC status its class says, and never by what its text happens to hold. A status passes through as it was made.
// A refusal - what the caller sent, named or may not do - keeps its message, since that is the sentence the admin reads. A fault answers a fixed one and leaves its cause in the suite's log, under the
// id core sent with the call. Core's signalsErr reads each of these codes back into the same class.
//
// UNAVAILABLE on this wire says the suite cannot serve the call for now: core offers the write again, counts it against the suite's circuit, and the dashboard tells every admin Signals is down.
// It is answered for an outage of something the suite stands on - its database, ClickHouse - which is exactly that. A feature this deployment has not wired, or a provider of the suite's that failed,
// is the suite answering: the class UNAVAILABLE without a dependency behind it travels as INTERNAL, cause in the log. A call that ran out of time answers DEADLINE_EXCEEDED, and one whose caller
// left answers CANCELLED and is no fault at all.
// A handler whose domain has a finer answer for one sentinel (ALREADY_EXISTS for a taken slug, FAILED_PRECONDITION for a state that forbids the change) maps that one first and hands everything else here
//
//grpc:status hands back what it was given only when that already is a status
func grpcErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	v := apperr.Resolve(ctx, err)
	switch v.Class {
	case apperr.ClassValidation:
		return status.Error(codes.InvalidArgument, err.Error())
	case apperr.ClassNotFound:
		return status.Error(codes.NotFound, err.Error())
	case apperr.ClassConflict:
		return status.Error(codes.Aborted, err.Error())
	case apperr.ClassForbidden:
		return status.Error(codes.PermissionDenied, err.Error())
	case apperr.ClassAuth:
		return status.Error(codes.Unauthenticated, err.Error())
	case apperr.ClassRateLimited:
		return status.Error(codes.ResourceExhausted, err.Error())
	}
	switch {
	case v.Abandoned:
		slog.InfoContext(ctx, "request abandoned", "grpc_code", codes.Canceled.String(), "err", apperr.Describe(v.Err))
		return status.Error(codes.Canceled, v.Sentence())
	case v.Code == apperr.CodeTimeout:
		logVerdict(ctx, codes.DeadlineExceeded, v, err)
		return status.Error(codes.DeadlineExceeded, v.Sentence())
	case v.Dependency != "":
		logVerdict(ctx, codes.Unavailable, v, err)
		return status.Error(codes.Unavailable, v.Err.Message) // the outage's own fixed sentence: which of the suite's stores is down, and nothing of the driver's words
	}
	logVerdict(ctx, codes.Internal, v, err)
	return status.Error(codes.Internal, internalMessage)
}

// One Error line for a fault: the code and class the error has when it is a classified one, where it was made, the whole chain of causes, the dependency when it is an outage and the query behind it
// when one failed. The method, the request's id and the peer come from the call's scope
func logFault(ctx context.Context, answered codes.Code, err error) {
	logVerdict(ctx, answered, apperr.Resolve(ctx, err), err)
}

func logVerdict(ctx context.Context, answered codes.Code, v apperr.Verdict, err error) {
	attrs := []any{"grpc_code", answered.String()}
	if v.Code != "" {
		attrs = append(attrs, "code", v.Code, "class", v.Class.String())
	}
	if ae := v.Err; ae != nil {
		if ae.Op != "" {
			attrs = append(attrs, "op", ae.Op)
		}
		if file, line := ae.Source(); line > 0 {
			attrs = append(attrs, "origin", filepath.Base(file)+":"+strconv.Itoa(line))
		}
	}
	if v.Sentence() != "" {
		attrs = append(attrs, "err", apperr.Describe(v.Err))
	} else {
		attrs = append(attrs, "err", apperr.Describe(err))
	}
	if v.Dependency != "" {
		attrs = append(attrs, "dependency", string(v.Dependency))
	}
	if q, ok := applog.FaultFor(ctx, err); ok {
		attrs = append(attrs, "db_query", q.Query, "db_origin", q.Origin)
	}
	slog.ErrorContext(ctx, "signals grpc error", attrs...)
}
