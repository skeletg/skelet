# Resilience

What the platform does when something it depends on is slow or gone: how long a request
may run, what each outage is called and what keeps working through it, who asks again, and
what happens to background work that fails. [errors.md](errors.md) is the contract for one
error; this page is about the ones nobody caused.

## A request has a deadline

A GraphQL query or mutation that runs too long is stopped, and the caller is answered
`TIMEOUT` (class `UNAVAILABLE`, "the request took too long"). The statement it was waiting
on is cancelled on the database server, a mutation's transaction is rolled back, and an
outbound call is abandoned.

| Surface | Default | Set with |
|---|---|---|
| Storefront API | 20 s | `FRONT_REQUEST_TIMEOUT_MS` |
| Admin API | 60 s | `ADMIN_REQUEST_TIMEOUT_MS` |
| The checkout's steps and the calls that reach a payment gateway (storefront) | 60 s | `frontFieldDeadlines` in `internal/wiring/deadlines.go` |
| The fields that wait on the AI provider (admin) | 150 s | `adminFieldDeadlines`, same file |

`0` turns a surface's deadline off. The fields with a deadline of their own, and what the
streaming endpoints do instead, are listed in [env.md](env.md#request-deadlines).

Three things follow from it:

- **A caller who leaves is not a fault.** When the browser closes the connection the work
  stops the same way, the answer is `REQUEST_CANCELLED`, and the log has one
  `request abandoned` line at Info. Nothing is reported
- **What a payment gateway answered is written down anyway.** By the time a gateway answers
  it has held, taken or returned the money, whatever became of the request. The ledger
  write that follows runs on `order.RecordContext(ctx)`: the request's values without its
  deadline, and 10 seconds of its own
- **A background loop's own statements are bounded too.** A claim, a sweep or the record of
  an outcome runs on `dbconn.Bound(ctx)`, 30 seconds, so a database that stops answering
  costs a loop one pass and not its life

Code holds to the deadline by passing the request's `ctx` down. A call made on
`context.Background()` inside a request outlives the request, and nothing cuts it.

## When a dependency is down

An outage is named at the one place each dependency's calls pass through, not by the
service that ran into it. That place returns `apperr.Outage(dep, call, cause)`:

| | |
|---|---|
| Code | `<DEPENDENCY>_UNAVAILABLE` |
| Class | `UNAVAILABLE` |
| Message | a fixed sentence ("the search cluster could not be reached"); the cause stays in the log |
| `extensions.retryable` | `true` - asking again in a moment can help |

A service does not build one itself. It returns what it was handed, wrapped with `%w`, and
the boundary - the GraphQL presenter, `httpx.WriteError`, the Signals contract - asks
`apperr.Resolve` what the error is. An outage wrapped in a service's `INTERNAL` still reads
as the outage.

**An expired or cancelled context is never an outage.** A call cut by the request's own
deadline is `TIMEOUT`, and a seam asks `apperr.Ended(ctx)` before it names anything. That
is why `TIMEOUT` carries no `retryable`: the request already cost its whole time.

| Dependency | Code | Keeps working | Refused while it is down | Health check |
|---|---|---|---|---|
| Commerce database | `DATABASE_UNAVAILABLE` | pages a storefront already holds in its cache | everything else | Datastores: Commerce database; `/health` |
| Valkey | `CACHE_UNAVAILABLE` | caches read as a miss and the read goes to Postgres; rate limits and the login lockout are enforced per process | renewing a session, a password-reset or verification link, a draft preview, live notifications | Datastores: Valkey (auth/primary), Valkey (cache) |
| OpenSearch | `SEARCH_UNAVAILABLE` | search and every listing, answered by the Postgres tier: slower, plainer ranking, fewer facets | nothing, until the Postgres tier is at its own limit - then the same code with no `retryable`, since that limit protects the commerce pool | Search: Serving tier, OpenSearch cluster |
| Object storage | `STORAGE_UNAVAILABLE` | everything that does not read or write a file | an upload, a private download | Datastores: Object storage |
| Mail relay | `MAIL_UNAVAILABLE` | order mail waits: its event is replayed by the outbox until the relay answers | a send made inside a request, which answers with the code | Delivery: Mail relay |
| Signals | `SIGNALS_UNAVAILABLE` | the store - storefront, checkout and admin. The customer and consent events the suite is owed wait in the outbox | the dashboard's Signals pages, which say so in a banner | Signals pipeline |
| ClickHouse (inside Signals) | `ANALYTICS_UNAVAILABLE` | the rest of the suite | reports that read the event spine | Signals pipeline: Event spine |
| A remote provider | `REMOTE_PROVIDER_UNAVAILABLE` | whatever its failure policy says: under `fail_open` core's own behaviour stands in | the operation, under `fail_closed` | the provider's breaker state in the admin |

A mail server that answers and refuses the recipient is not an outage: that is
`MAIL_REJECTED`, a `VALIDATION`, and it is not retried. A remote provider whose circuit is
open answers `REMOTE_PROVIDER_CIRCUIT_OPEN` with no `retryable`, because the breaker is
already the thing waiting. Running without Valkey or OpenSearch by choice is a different
case with its own table: [env.md](env.md#valkey), [env.md](env.md#search). Provider
failure policies and the breaker: [remote-providers.md](remote-providers.md).

The health checks are on the dashboard's **System health** page (`settings.manage`). A
check that fails shows the dependency's own error, not the sentence a caller was answered.

## Who asks again

Nothing retries a write on its own. A mutation that was sent may have gone through, and
only the person who sent it can decide to send it again.

| Who | Asks again | When | Never |
|---|---|---|---|
| The dashboard | a query, twice more: after 0.3 s and after 1 s | the server could not be reached, a 502, 503 or 504, or an error marked `retryable` | a mutation; a `TIMEOUT` |
| A storefront | a query, once more after 0.25 s | the same three | a mutation; a `TIMEOUT`; its own deadline; a caller who left |
| The outbox | an event whose subscriber failed, up to 10 times with a growing pause | any error from the subscriber | once the event is dead - see below |
| Webhook delivery | [webhooks.md](webhooks.md) | | |

**The dashboard** does this in one link, `src/lib/retry-link.ts`, with the rule itself in
`readError(...).retryable`. A page shows its error only after the third try failed. A save
is different: when its answer never came the confirm dialog says "We could not confirm
whether this was saved" and offers **Reload record**, which reads the record again and
leaves in the dialog only what is still unsaved.

**A storefront** waits a limited time for the backend, in
`packages/storefront-core/graphql.ts`:

| Call | Waits | |
|---|---|---|
| A query | 10 s | both tries and the pause between them |
| A mutation | 30 s | longer than the backend's 20, so the backend's answer is the one the shopper gets |
| A mutation that selects a field in `SLOW_WRITES` | 65 s | the backend gives those 60. `skelet check contracts` fails when `slow-writes.ts` and `frontFieldDeadlines` differ |
| Any call, with `timeoutMs` | what the caller says | |

Past it the call throws `BackendUnavailableError`, which a page words as the store being
out of reach. A read that was tried twice leaves one log line for both tries:

```
backend call Product was tried twice: first answered HTTP 503 Service Unavailable from ... request_id=a1; then went through request_id=b2
```

Raising `FRONT_REQUEST_TIMEOUT_MS` past 30 seconds does not make a storefront wait longer:
its limits are its own. The proxied routes (`backend-proxy.ts`) wait 30 seconds for the
backend to start answering and answer 504 past that; a download that has started is never
cut.

**An integrator** can follow the same rule: retry a read when `extensions.retryable` is
true, with a pause; treat `TIMEOUT` on a mutation as "unknown" and read the record before
sending it again.

## Goroutines

A panic in a goroutine nobody recovers ends the process, and with it every request in
flight. So a goroutine is started through `lib/safego`:

```go
safego.Go(ctx, "currency rates: refresh", func(ctx context.Context) { ... })

g.Go(func() error {
	defer safego.Recover(ctx, "carrier quote")   // first line inside an errgroup's Go, or a time.AfterFunc
	...
})

defer func() {
	if safego.Caught(ctx, "archive upload", recover()) {   // when the panic has to become something: an error, a closed channel
		err = apperr.Internal("the upload failed")
	}
}()
```

A recovered panic is one `goroutine panicked` record at Error with `what`, the panic and
its stack, under the request or run id the context carries, and it reaches the error
reporter like any other.

`lib/safego/coverage_test.go` (core) and `internal/goroutine_coverage_test.go` (Signals)
read every `go` statement, every `.Go(` that takes a function and every `time.AfterFunc`
outside `cmd/` and tests, and fail on one that is not recovered. Where the recovery is
somewhere the scan cannot see - the function called recovers, or the goroutine only waits
on a channel - the line says so:

```go
go srv.Serve(ln) //safego:recovered net/http recovers each handler
```

The directive on a line with no goroutine fails the same test.

## Background loops

A long-running loop runs under `safego.Supervise`. When it returns or panics while the
process is still up, that is logged at Error with the loop's name and it is started again
after 5, 10, 20, 40, then 60 seconds; the pause goes back to 5 once a run has lasted a
minute. A loop that has nothing to do here (no Valkey to subscribe to) calls `safego.Done`
and is left alone.

A loop can also be alive and stuck. One that calls `safego.Beat(ctx)` each time it comes
round has a stall limit, set where the loops are parked (`internal/wiring/loops.go`):

| Loop | Stall limit |
|---|---|
| scheduler | 5 min |
| webhook queue, tracking queue, data transfer | 10 min |
| outbox | 15 min |
| notification hub, promotion cache relay | none - they block on a subscription |

The worker's `/healthz` answers 503 with `stalled: <loop> (<how long>)` when any loop is
past its limit, and `ok` otherwise. An orchestrator that probes it restarts the worker;
the compose healthcheck already points there. The API's own probes do not change. Signals'
loops (the ingest consumer, the traffic rollup) are restarted the same way and have no
stall limit.

## Dead events

An event the outbox could not deliver in 10 attempts is **dead**. The row stays in
`event_outbox` with `dead_at` and `last_error`; it is not marked delivered, which it was
not. When one dies:

- the log has an Error record with `event_type`, `outbox_row`, `attempt` and the
  `request_id` of the request that wrote it
- admins are notified
- the **Event outbox** check on the System health page turns BAD and stays so while any
  event is dead. It is also WARN when the oldest event that is due is more than 5 minutes
  late and BAD past 30, which is a relay that is not keeping up

A dead event is kept for 90 days. To see them and run one again:

| | Lists | Runs one again |
|---|---|---|
| Dashboard | System health → **Dead events**: the event, when it was written and when it died, how many attempts, the last error whole, and the request id to search the log by | **Run again** on its row |
| Ops CLI | `skelet cli outbox dead [--limit n]` | `skelet cli outbox retry <id>` |
| Admin API | `deadOutboxEvents(limit)` | `retryDeadOutboxEvent(id)` |

All three need `scheduler.manage`, except the CLI, which runs with the server's own
access. Running an event again puts it back in the queue with its attempts at zero; the
relay claims it on its next pass and **every** subscriber of that event runs again, the
ones that succeeded the first time included, as with any replay. Fix the cause first: the
last error says what it was. The attempt is in the audit log, by the admin or by `cli`.

An event that is not dead answers `OUTBOX_EVENT_NOT_DEAD` (`CONFLICT`), and an id that
does not exist `OUTBOX_EVENT_NOT_FOUND`.

## Where each limit is set

| Limit | Value | Where |
|---|---|---|
| Storefront and admin request deadline | 20 s, 60 s | `FRONT_REQUEST_TIMEOUT_MS`, `ADMIN_REQUEST_TIMEOUT_MS` |
| Fields with their own deadline | 60 s, 150 s | `apps/backend/core/internal/wiring/deadlines.go` |
| Writing down a gateway's answer | 10 s | `internal/order/record_context.go` |
| One statement of a background loop | 30 s | `lib/dbconn/bound.go` |
| Loop restart pauses | 5 s to 60 s | `lib/safego/supervise.go` |
| Loop stall limits | 5 to 15 min | `internal/wiring/loops.go` |
| Outbox attempts, and how long a dead event is kept | 10, 90 days | `internal/outbox/outbox.go` |
| Event outbox check: late, very late | 5 min, 30 min | `internal/wiring/health.go` |
| Dashboard retry pauses | 0.3 s, 1 s | `apps/dashboard/src/lib/retry-link.ts` |
| Storefront deadlines and retry pause | 10 s, 30 s, 65 s; 0.25 s | `packages/storefront-core/graphql.ts`, `slow-writes.ts` |
| Storefront proxy, wait for headers | 30 s | `packages/storefront-core/backend-proxy.ts` |
| Storefront experiments list | 3 s | `packages/storefront-core/experiments/server.ts` |
