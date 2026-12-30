package cache

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/redis/go-redis/v9"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// NameOutages makes client say when Valkey could not be reached: a command or a pipeline that failed on the connection - a dial refused, no connection free in the pool,
// a socket that broke, the client's own read or write timeout - comes back as apperr.Outage(cache, <the command>), which every boundary answers CACHE_UNAVAILABLE.
// Nothing else changes. What the server answered passes as it came - redis.Nil, a script's NOSCRIPT that the client reloads on, a WRONGTYPE - and so does the error of a context
// that has ended, which is the request's and never Valkey's. The cause stays in the chain, so a caller that asks errors.Is of it reads what it read before.
// Every client the processes open goes through here once, where it is made. A nil client, a deployment without Valkey, is handed back as it is
func NameOutages(client *redis.Client) *redis.Client {
	if client != nil {
		client.AddHook(outageHook{})
	}
	return client
}

type outageHook struct{}

// A dial that fails comes back through the command that needed the connection, and is named there
func (outageHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (outageHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if !unreachable(ctx, err) {
			return err
		}
		out := apperr.Outage(apperr.DepCache, cmd.Name(), err)
		cmd.SetErr(out) // what the caller reads: the client hands back the command, not this return value
		return out
	}
}

// Plain and transactional pipelines both
func (outageHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		err := next(ctx, cmds)
		for _, cmd := range cmds { // a connection that broke fails every command queued on it
			if own := cmd.Err(); unreachable(ctx, own) {
				cmd.SetErr(apperr.Outage(apperr.DepCache, cmd.Name(), own))
			}
		}
		if !unreachable(ctx, err) {
			return err
		}
		return apperr.Outage(apperr.DepCache, "pipeline", err)
	}
}

func unreachable(ctx context.Context, err error) bool {
	if err == nil || apperr.Ended(ctx) || errors.Is(err, context.Canceled) {
		return false
	}
	if _, named := apperr.DependencyOf(err); named { // already said, by this hook on the way out of a pipeline
		return false
	}
	if _, answered := errors.AsType[redis.Error](err); answered { // the server replied; redis.Nil is one of these
		return false
	}
	if errors.Is(err, redis.ErrClosed) { // this process closed its own client: it is shutting down
		return false
	}
	if errors.Is(err, redis.ErrPoolTimeout) || errors.Is(err, redis.ErrPoolExhausted) {
		return true
	}
	if _, network := errors.AsType[net.Error](err); network { // refused, reset, or the client's own read or write timeout
		return true
	}
	// A deadline here is the dial's own timeout: the caller's context is still live, or the first line would have answered
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded)
}
