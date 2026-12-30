- **A request that ran longer than its deadline now fails with `TIMEOUT`.** The defaults are 20 seconds on the
  storefront API and 60 on the admin API, with longer limits for checkout, payment and AI fields - the list is in
  `docs/env.md`. An import script or a report that relied on a slow admin query needs
  `ADMIN_REQUEST_TIMEOUT_MS` raised, or `0` to turn the deadline off. Subscriptions and the endpoints that stream
  keep the limits they had. A proxy in front has to wait at least as long as the longest deadline.
- **The worker's `/healthz` can answer 503.** It names a loop that has not come round within its limit - 5 minutes for
  the scheduler, 10 for the webhook, tracking and data-transfer queues, 15 for the outbox - so an orchestrator that
  probes it now restarts a stuck worker. The API's probes are unchanged.
- **An event that runs out of attempts is no longer marked delivered.** It is dead instead, and the **Event outbox**
  health check reads BAD while any event is. A query of `event_outbox` that took `delivered_at IS NULL` to mean
  "pending" should also ask for `dead_at IS NULL`.
- **Codes where `INTERNAL` was answered.** Beside the outage codes: a caller who closed the connection is
  `REQUEST_CANCELLED`, logged once at Info as `request abandoned` and not sent to the error reporter; a mail server
  that refuses the recipient is `MAIL_REJECTED`, a `VALIDATION`; a token-store call during a Valkey outage is
  `CACHE_UNAVAILABLE`. Over the Signals contract an outage travels as gRPC `Unavailable` and a timeout as
  `DeadlineExceeded`.
- **Some log records are renamed.** A recovered panic is always `goroutine panicked` with `what` and the stack, where
  `queue send panicked`, `outbox: dispatch panicked`, `revalidate: warm task panicked` and others were written before.
  A loop that ends logs `background loop restarting` with `loop`, `after` and `panicked`. An operation cut by its
  deadline is one `graphql error` line with `fields_cut`, not a line a field. A dead event logs `outbox: event is dead
  after its last attempt`. Every error attribute on stdout is written with its cause.
- **A storefront read waits at most 10 seconds for the backend,** and a write 30. A fork that calls `gqlFetch` for
  something slower passes `timeoutMs`. A storefront mutation given a longer deadline in core's `frontFieldDeadlines`
  needs the same field in `@skelet/storefront-core`'s `slow-writes.ts`, and `skelet check contracts` fails when the
  two differ. The proxied routes answer 504 when the backend takes the connection and does not start answering
  within 30 seconds.
- **A database DSN that does not parse is refused at boot at once,** not after thirty seconds of failed pings.
