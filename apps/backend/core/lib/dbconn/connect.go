package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/stdlib"
)

type Option func(*config)

type config struct {
	tracer   pgx.QueryTracer
	maxConns int // 0 = default (25)
}

// Attaches a pgx-level tracer to every connection Connect opens, which is how otelpgx gets a span per SQL execution - a nil tracer is silently ignored so callers needn't branch on whether OTel is initialised
func WithQueryTracer(t pgx.QueryTracer) Option {
	return func(c *config) { c.tracer = t }
}

// Sizes the pool independently, e.g. a smaller dedicated analytics-read pool alongside the larger primary so heavy reads can't exhaust the primary's budget - n <= 0 keeps the default of 25
func WithMaxConns(n int) Option {
	return func(c *config) {
		if n > 0 {
			c.maxConns = n
		}
	}
}

// How long a connection waits for the server to answer a cancel request before its socket is closed under it instead
const cancelBackstop = time.Second

// Opens a postgres connection through the pgx driver, retrying Ping with jittered backoff for up to 30s so transient unavailability - a rolling upgrade, failover, container start ordering - doesn't crash the process at boot
// Use WithQueryTracer for OTel pgx instrumentation.
//
// A context that ends while a statement runs stops the statement on the server and keeps the connection: the driver sends a cancel request, waits for the server's 57014, and the connection
// goes back to the pool whole. pgx's default puts a deadline on the socket instead, which gives the connection up - the statement is cancelled in the background as it closes, nothing waits to
// see that it was, and every request that is cut costs the pool a new connection at the moment the database is slowest.
// The socket deadline is still there behind the cancel request, cancelBackstop later, for a server or a proxy that does not answer one.
// A transaction is the exception: database/sql rolls it back on the context that has ended, which the driver cannot send, so that one connection is closed and the server aborts the transaction
func Connect(databaseURL string, opts ...Option) (*sql.DB, error) {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}

	// The DSN parsing is the one sql.Open("pgx", ...) applies internally
	pgxCfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse db config: %w", err)
	}
	if cfg.tracer != nil {
		pgxCfg.Tracer = cfg.tracer
	}
	pgxCfg.BuildContextWatcherHandler = func(pc *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: pc, CancelRequestDelay: 0, DeadlineDelay: cancelBackstop}
	}
	conn := stdlib.OpenDB(*pgxCfg)

	// Bound the pool so a traffic spike can't exhaust Postgres connections, since a default sql.DB allows unlimited open conns
	maxConns := cfg.maxConns
	if maxConns <= 0 {
		maxConns = 25
	}
	conn.SetMaxOpenConns(maxConns)
	conn.SetMaxIdleConns(maxConns)
	conn.SetConnMaxLifetime(5 * time.Minute)
	conn.SetConnMaxIdleTime(5 * time.Minute)

	deadline := time.Now().Add(30 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := conn.PingContext(ctx)
		cancel()
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("ping db: %w", err)
		}
		time.Sleep(300*time.Millisecond + time.Duration(rand.Int63n(int64(400*time.Millisecond))))
	}
}
