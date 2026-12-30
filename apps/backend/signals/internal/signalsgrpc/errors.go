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
// Nothing here answers UNAVAILABLE. On this wire that code says the suite itself could not be reached: core offers the write again, counts it against the suite's circuit, and the dashboard tells every
// admin Signals is down. A feature this deployment has not wired, or a provider of the suite's that failed, is the suite answering - so the class UNAVAILABLE travels as INTERNAL, cause in the log.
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
	switch apperr.ClassOf(err) {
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
	logFault(ctx, codes.Internal, err)
	return status.Error(codes.Internal, internalMessage)
}

// One Error line for a fault: the code and class the error has when it is a classified one, where it was made, the whole chain of causes and the query behind it when one failed.
// The method, the request's id and the peer come from the call's scope
func logFault(ctx context.Context, answered codes.Code, err error) {
	attrs := []any{"grpc_code", answered.String()}
	if code := apperr.CodeOf(err); code != "" {
		attrs = append(attrs, "code", code, "class", apperr.ClassOf(err).String())
	}
	if ae, ok := apperr.AsAppError(err); ok {
		if ae.Op != "" {
			attrs = append(attrs, "op", ae.Op)
		}
		if file, line := ae.Source(); line > 0 {
			attrs = append(attrs, "origin", filepath.Base(file)+":"+strconv.Itoa(line))
		}
	}
	attrs = append(attrs, "err", apperr.Describe(err))
	if q, ok := applog.FaultFor(ctx, err); ok {
		attrs = append(attrs, "db_query", q.Query, "db_origin", q.Origin)
	}
	slog.ErrorContext(ctx, "signals grpc error", attrs...)
}
