package signalsgrpc

import (
	"context"
	"log/slog"
	"path/filepath"
	"strconv"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// What a caller is told about a failure that is not theirs to correct. The cause stays in the suite's log
const internalMessage = "internal error"

// statusUnary is the net under every method: a call answers a gRPC status or nothing. An error that reaches here as anything else was not
// mapped by its handler - it would have travelled as UNKNOWN, carrying whatever text it held - so it is logged with its cause and answered INTERNAL
func statusUnary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		resp, err := handler(ctx, req)
		if err != nil {
			return nil, asStatus(ctx, err)
		}
		return resp, nil
	}
}

func statusStream() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if err := handler(srv, ss); err != nil {
			return asStatus(ss.Context(), err)
		}
		return nil
	}
}

// asStatus passes a gRPC status through as the handler made it. Anything else is a fault as far as the caller can know: one Error line, with
// the code and class the error has when it is a classified one, its origin and the whole chain of causes; the method, the request's id and
// the peer come from the call's scope
func asStatus(ctx context.Context, err error) error {
	if _, ok := status.FromError(err); ok {
		return err
	}
	attrs := []any{"grpc_code", codes.Internal.String()}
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
	if q, ok := applog.FaultFor(ctx, err); ok { // the query behind the error, when one failed
		attrs = append(attrs, "db_query", q.Query, "db_origin", q.Origin)
	}
	slog.ErrorContext(ctx, "signals grpc error", attrs...)
	return status.Error(codes.Internal, internalMessage)
}
