package signalsgrpc

import (
	"context"
	"log/slog"
	"runtime/debug"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// A panicking handler must not take the whole server down with it - one bad method should answer INTERNAL and leave every other call on that connection working, the way the HTTP surfaces already do. The panic value never
// reaches the caller. The call's scope is opened here, under the recover, so the panic's own line carries the request's id
func recoverUnary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				logPanic(ctx, rec)
				err = status.Error(codes.Internal, internalMessage)
			}
		}()
		ctx = callScope(ctx, info.FullMethod)
		return handler(ctx, req)
	}
}

func recoverStream() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		ctx := ss.Context()
		defer func() {
			if rec := recover(); rec != nil {
				logPanic(ctx, rec)
				err = status.Error(codes.Internal, internalMessage)
			}
		}()
		ctx = callScope(ctx, info.FullMethod)
		return handler(srv, scopedStream{ServerStream: ss, ctx: ctx})
	}
}

// The method is in the scope, with the request's id and the peer
func logPanic(ctx context.Context, rec any) {
	slog.ErrorContext(ctx, "signals grpc handler panic recovered", "err", rec, "stack", string(debug.Stack()))
}
