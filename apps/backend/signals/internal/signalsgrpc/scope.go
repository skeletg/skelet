package signalsgrpc

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
)

// callScope opens the log scope of one call: the id of the request core is serving when it sent one that looks like an id (the check the HTTP
// surfaces make), else an id of the call's own; the method; and the address that called, which is how core's server, its worker and the ops CLI
// are told apart. Every line the call writes carries them, so one id finds the request in both processes' logs
func callScope(ctx context.Context, method string) context.Context {
	id := ""
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if sent := md.Get(signalsapi.RequestIDMetadata); len(sent) > 0 {
			id = sent[0]
		}
	}
	if !httpx.ValidRequestID(id) {
		id = uuid.NewString()
	}
	ctx = applog.With(applog.WithRequestID(ctx, id), "method", method)
	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		ctx = applog.With(ctx, "peer", p.Addr.String())
	}
	return ctx
}

// A wrapped stream is the only way to hand a streaming handler a different context
type scopedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s scopedStream) Context() context.Context { return s.ctx }
