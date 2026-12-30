package cache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
)

// A client as the processes make one, pointed at a closed port
func deadNamed(t *testing.T) *redis.Client {
	t.Helper()
	c := NameOutages(deadClient())
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func isCacheOutage(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: a client on a closed port answered", name)
	}
	v := apperr.Resolve(context.Background(), err)
	if v.Code != "CACHE_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepCache {
		t.Fatalf("%s: resolved to %s/%v (dependency %q), want CACHE_UNAVAILABLE: %v", name, v.Code, v.Class, v.Dependency, err)
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("%s: the outage is not marked retryable", name)
	}
	if _, refused := errors.AsType[*net.OpError](err); !refused {
		t.Errorf("%s: the refused dial is no longer in the chain: %v", name, err)
	}
	if got := apperr.Describe(err); got == err.Error() {
		t.Errorf("%s: nothing says why: %q", name, got)
	}
}

// A store that has nothing to fall back on hands the error up, and the boundary it reaches says Valkey is down
func TestATokenStoreCallOnAValkeyThatIsDownIsACacheOutage(t *testing.T) {
	ctx := context.Background()
	tokens := auth.NewRedisTokenBackend(deadNamed(t))

	_, err := tokens.Get(ctx, "verify:abc")
	isCacheOutage(t, "get", err)
	if ae, _ := apperr.AsAppError(err); ae == nil || ae.Op != "get" {
		t.Errorf("the call is not named: %v", err)
	}
	_, err = tokens.Consume(ctx, "verify:abc")
	isCacheOutage(t, "consume", err)
	isCacheOutage(t, "a transaction", tokens.Put(ctx, "verify:abc", auth.Token{Subject: uuid.New()}, time.Minute))
	isCacheOutage(t, "delete by subject", tokens.DeleteSubject(ctx, "verify", uuid.New()))

	// Wrapped on the way up, and stamped INTERNAL by a service that annotates whatever it is handed, it is still the outage
	wrapped := apperr.WrapClass(fmt.Errorf("verify email: %w", err), apperr.ClassInternal, "customer.Service.VerifyEmail")
	if v := apperr.Resolve(ctx, wrapped); v.Code != "CACHE_UNAVAILABLE" || v.Err.Op != "customer.Service.VerifyEmail" {
		t.Errorf("wrapped: resolved to %s, op %q", v.Code, v.Err.Op)
	}
}

// Everything that already fell back on any error still does: the hook names the error, it does not change who handles it
func TestWhatFellBackOnADeadValkeyStillDoes(t *testing.T) {
	ctx := context.Background()
	client := deadNamed(t)

	c := New(client, "product")
	if _, ok := GetJSON[cached](ctx, c, "k"); ok {
		t.Error("a dead client reported a hit")
	}
	c.SetJSON(ctx, "k", cached{Name: "x"}, time.Minute)
	c.Del(ctx, "k")
	c.DelPattern(ctx, "*")
	if _, ok := c.GetRaw(ctx, "k"); ok {
		t.Error("a dead client reported a raw hit")
	}
	if _, ok := NewAPQ(client, "apq", time.Minute).Get(ctx, "hash"); ok {
		t.Error("a dead client answered a persisted query")
	}

	limiter := ratelimit.NewRedis(client, 2, time.Minute)
	for want := int64(1); want <= 3; want++ {
		if n, ok := limiter.Take(ctx, "ip:1.2.3.4"); !ok || n != want {
			t.Fatalf("take %d: the in-process limiter answered %d, %v", want, n, ok)
		}
	}
}

// A request that has ended is not Valkey's fault, whatever the client says of the connection it gave up on
func TestACommandCutByItsContextIsNotAnOutage(t *testing.T) {
	client := deadNamed(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := client.Get(ctx, "k").Err()
	if err == nil {
		t.Fatal("a dead client answered")
	}
	if dep, named := apperr.DependencyOf(err); named {
		t.Errorf("named an outage of %q on a cancelled context: %v", dep, err)
	}
	if v := apperr.Resolve(ctx, err); !v.Abandoned || v.Code != apperr.CodeRequestCancelled {
		t.Errorf("resolved to %s (abandoned %v), want the caller having left", v.Code, v.Abandoned)
	}
}

type serverReply string

func (r serverReply) Error() string { return string(r) }
func (serverReply) RedisError()     {}

func TestOnlyAConnectionThatFailedIsAnOutage(t *testing.T) {
	live := context.Background()
	ended, cancel := context.WithCancel(live)
	cancel()
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}

	for name, tc := range map[string]struct {
		ctx  context.Context
		err  error
		want bool
	}{
		"a refused dial":                      {live, refused, true},
		"a read timeout":                      {live, &net.OpError{Op: "read", Net: "tcp", Err: errTimeout{}}, true},
		"the pool with no connection free":    {live, redis.ErrPoolTimeout, true},
		"the pool exhausted":                  {live, redis.ErrPoolExhausted, true},
		"a connection the server closed":      {live, fmt.Errorf("read: %w", io.EOF), true},
		"the dial's own timeout":              {live, fmt.Errorf("dial: %w", context.DeadlineExceeded), true},
		"a key that is not there":             {live, redis.Nil, false},
		"a script the server has not seen":    {live, serverReply("NOSCRIPT No matching script. Please use EVAL."), false},
		"a server still loading its dataset":  {live, serverReply("LOADING Redis is loading the dataset in memory"), false},
		"the client closed at shutdown":       {live, redis.ErrClosed, false},
		"a value that would not encode":       {live, errors.New("redis: can't marshal chan int"), false},
		"a refused dial under an ended call":  {ended, refused, false},
		"a read cut as the deadline passes":   {atItsDeadline{live}, &net.OpError{Op: "read", Net: "tcp", Err: errTimeout{}}, false},
		"somebody's own cancelled context":    {live, fmt.Errorf("get: %w", context.Canceled), false},
		"an outage that is already named":     {live, apperr.Outage(apperr.DepCache, "get", refused), false},
		"nothing":                             {live, nil, false},
		"a wrapped reply from the server":     {live, fmt.Errorf("exec: %w", serverReply("WRONGTYPE Operation against a key holding the wrong kind of value")), false},
		"a wrapped key that is not there":     {live, fmt.Errorf("get: %w", redis.Nil), false},
		"a reset under a transaction":         {live, fmt.Errorf("exec: %w", &net.OpError{Op: "write", Net: "tcp", Err: errors.New("broken pipe")}), true},
		"an unexpected end of the connection": {live, io.ErrUnexpectedEOF, true},
	} {
		if got := unreachable(tc.ctx, tc.err); got != tc.want {
			t.Errorf("%s: an outage = %v, want %v", name, got, tc.want)
		}
	}
}

// A context at its deadline whose own timer has not fired yet: Err is still nil. go-redis puts the context's deadline on the socket, so its read fails at this instant
type atItsDeadline struct{ context.Context }

func (atItsDeadline) Deadline() (time.Time, bool) { return time.Now().Add(-time.Millisecond), true }

// A Valkey that takes the connection and never answers. The client gives up at its own read timeout, and what that is depends on the request: one that still has
// time is told the cache is unavailable, one that has run out in the meantime is told it ran out of time. A client set to put the context's deadline on the socket
// (ContextTimeoutEnabled) fails at the deadline's very instant, which is the case Ended reads the clock for
func TestASilentValkeyIsAnOutageOnlyToARequestThatStillHasTime(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() }) // held open and silent
		}
	}()
	silent := func(byContext bool) *redis.Client {
		c := NameOutages(redis.NewClient(&redis.Options{
			Addr: ln.Addr().String(), ReadTimeout: 150 * time.Millisecond, MaxRetries: -1, ContextTimeoutEnabled: byContext,
		}))
		t.Cleanup(func() { _ = c.Close() })
		return c
	}

	inTime, done := context.WithTimeout(context.Background(), time.Minute)
	defer done()
	err = silent(false).Get(inTime, "k").Err()
	if v := apperr.Resolve(inTime, err); v.Code != "CACHE_UNAVAILABLE" {
		t.Errorf("with time left, a silent Valkey resolved to %q: %v", v.Code, err)
	}

	outOfTime, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err = silent(false).Get(outOfTime, "k").Err()
	if dep, named := apperr.DependencyOf(err); named {
		t.Errorf("named an outage of %q for a request that had run out of time: %v", dep, apperr.Describe(err))
	}
	if v := apperr.Resolve(outOfTime, err); v.Code != apperr.CodeTimeout {
		t.Errorf("out of time, resolved to %q, want %s", v.Code, apperr.CodeTimeout)
	}

	byContext := silent(true)
	for i := range 25 {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		err := byContext.Get(ctx, "k").Err()
		if dep, named := apperr.DependencyOf(err); named {
			t.Fatalf("attempt %d: named an outage of %q for a read cut at the request's deadline: %v", i, dep, apperr.Describe(err))
		}
		if v := apperr.Resolve(ctx, err); v.Code != apperr.CodeTimeout {
			t.Fatalf("attempt %d: resolved to %q, want %s", i, v.Code, apperr.CodeTimeout)
		}
		cancel()
	}
}

type errTimeout struct{}

func (errTimeout) Error() string { return "i/o timeout" }
func (errTimeout) Timeout() bool { return true }

// What a working server answers comes back exactly as it did before the hook: a miss is still redis.Nil itself, a script it has never seen is still loaded and run, and a
// refusal is still the server's
func TestWhatTheServerAnsweredIsPassedThroughAsItCame(t *testing.T) {
	client := NameOutages(liveClient(t))
	ctx := context.Background()
	key := "outage-test:" + uuid.NewString()
	t.Cleanup(func() { client.Del(context.Background(), key) })

	if err := client.Get(ctx, key).Err(); err != redis.Nil { //nolint:errorlint // identity is the point: nothing wrapped it
		t.Errorf("a missing key answered %v, want redis.Nil itself", err)
	}

	// EVALSHA of a script this server has never been sent answers NOSCRIPT, and the client falls back to EVAL on exactly that
	fresh := redis.NewScript("return '" + uuid.NewString() + "'")
	if exists, err := fresh.Exists(ctx, client).Result(); err != nil || len(exists) != 1 || exists[0] {
		t.Fatalf("the script is already loaded, so nothing would be tested: %v %v", exists, err)
	}
	if got, err := fresh.Run(ctx, client, nil).Text(); err != nil || len(got) != 36 {
		t.Errorf("a script the server had not seen answered %q, %v", got, err)
	}

	if err := client.Set(ctx, key, "a string", time.Minute).Err(); err != nil {
		t.Fatalf("set: %v", err)
	}
	err := client.LPush(ctx, key, "x").Err()
	if _, answered := errors.AsType[redis.Error](err); !answered {
		t.Fatalf("the wrong kind of value answered %v, want the server's refusal", err)
	}
	if dep, named := apperr.DependencyOf(err); named {
		t.Errorf("a refusal from a working server was named an outage of %q", dep)
	}

	// The same through a pipeline: one command refused, the others answered
	cmds, err := client.Pipelined(ctx, func(p redis.Pipeliner) error {
		p.Get(ctx, key)
		p.LPush(ctx, key, "x")
		return nil
	})
	if _, named := apperr.DependencyOf(err); named || err == nil {
		t.Errorf("the pipeline answered %v", err)
	}
	if len(cmds) != 2 || cmds[0].Err() != nil {
		t.Errorf("the command beside the refused one answered %v", cmds)
	}
}
