- **A request has a deadline.** A GraphQL query or mutation that runs too long is stopped and answered `TIMEOUT`
  (class `UNAVAILABLE`): 20 seconds on the storefront API, 60 on the admin API, 60 for the checkout steps and the calls
  that reach a payment gateway, 150 for the fields that wait on the AI provider. The statement it was waiting on is
  cancelled on the database server and a mutation's transaction is rolled back. `FRONT_REQUEST_TIMEOUT_MS` and
  `ADMIN_REQUEST_TIMEOUT_MS` set the two surfaces; `0` turns one off.
- **An outage has a name.** A dependency that cannot be reached answers `DATABASE_UNAVAILABLE`, `CACHE_UNAVAILABLE`,
  `STORAGE_UNAVAILABLE`, `SEARCH_UNAVAILABLE`, `MAIL_UNAVAILABLE`, `SIGNALS_UNAVAILABLE`, `ANALYTICS_UNAVAILABLE` or
  `REMOTE_PROVIDER_UNAVAILABLE`, class `UNAVAILABLE`, with `extensions.retryable: true` - where it answered
  `internal error` before. The log line and the error reporter name the dependency and the call. The System health
  page gains a **Mail relay** check that opens a conversation with the relay.
- **An event the outbox gave up on is kept, listed, and can be run again.** After 10 attempts an event is dead: the row
  stays in `event_outbox` with `dead_at` and its `last_error` for 90 days. The System health page gains an **Event
  outbox** check - what is due, how late, how many are dead - and a **Dead events** list with each event's last error and
  request id and a **Run again** button. The same from the ops CLI (`skelet cli outbox dead`, `skelet cli outbox retry
  <id>`) and the admin API (`deadOutboxEvents`, `retryDeadOutboxEvent`), for an admin with `scheduler.manage`; every
  attempt is in the audit log.
- **The dashboard tries a read again before it shows an error.** A query that could not reach the server, or was
  answered 502, 503, 504 or an error marked `retryable`, is sent twice more, after 0.3 and 1 second. Never a mutation.
  A save whose answer never came says "We could not confirm whether this was saved" and offers **Reload record**, which
  leaves in the dialog only what is still unsaved.
- **A storefront gives up on a backend that does not answer, and tries a read once more.** `gqlFetch` waits 10 seconds
  for a query, 30 for a mutation and 65 for the checkout's writes, or `timeoutMs`, and then treats the store as out of
  reach. A query that ran into an outage is sent once more after a quarter of a second, and leaves one log line for
  both tries with each one's request id. The proxied routes wait 30 seconds for the backend to start answering.
- **Goroutines and background loops are looked after in one place.** `lib/safego` starts a goroutine under a recover
  (`safego.Go`, `safego.Recover`, `safego.Caught`) and runs a loop until its process ends (`safego.Supervise`). A test
  fails on a goroutine in core or Signals that is neither recovered nor marked `//safego:recovered <where>`.
- **`docs/resilience.md`**: what keeps working while each dependency is down, who retries what, and where every limit
  is set.
