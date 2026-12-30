package signalsgrpc

import (
	"context"

	"google.golang.org/grpc"
)

// statusUnary is the net under every method: a call answers a gRPC status or nothing. An error that reaches here as anything else was not
// mapped by its handler - it would have travelled as UNKNOWN, carrying whatever text it held - so grpcErr answers it by its class: a classified
// refusal as the refusal it is, and anything else as a fault, logged with its cause
func statusUnary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		resp, err := handler(ctx, req)
		if err != nil {
			return nil, grpcErr(ctx, err)
		}
		return resp, nil
	}
}

func statusStream() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if err := handler(srv, ss); err != nil {
			return grpcErr(ss.Context(), err)
		}
		return nil
	}
}
