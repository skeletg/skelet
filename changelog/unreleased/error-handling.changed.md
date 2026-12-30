- **Breaking: the plain HTTP endpoints refuse with a JSON body.** Uploads, imports and exports, downloads, media,
  consent and the beacon endpoints answered an error as plain text, or as `{"error": "text"}`. They all answer
  `{"error":{"code","class","message","request_id"}}` as `application/json` now, with `field` when the refusal names
  one. The status codes are unchanged. A client that showed the body as text reads `error.message` instead; the
  dashboard and both storefront templates already do. The health probes and the MCP endpoint keep their bodies.
- **Log lines are structured, and many are reworded.** Every line written while serving a request carries
  `request_id`, and with it who called (`caller_kind`, `caller_id`), the channel and the GraphQL operation; work no
  request started carries a `run_id`. A line that was `[outbox] decode order.placed (row 6f1c...): <error>` is
  `outbox: event not decoded` with `event_type`, `outbox_row` and `err` as fields. An alert or a saved search that
  matches the old text needs another look, and the error reporter will receive failures it was never sent before.
- **Some errors answer with a different class or code.** An error resolves to its outermost classified part, so a
  sentinel wrapped with a detail keeps its code. `DATA_JOB_RUNNING` is `CONFLICT` and `DATA_STORAGE_MISSING` is
  `UNAVAILABLE`, where both were `VALIDATION`. A value a plugin may not set through an SDK event setter is
  `INTERNAL`. Over the Signals contract a conflict is `SIGNALS_ABORTED`, a fault is `SIGNALS_INTERNAL` with the
  message `internal error`, and an ingest event shed under load is `ResourceExhausted`.
- **A failure at boot is an Error line and exit status 1,** where it was `log.Fatalf`'s unstructured text.
- **A storefront action's result changed shape.** In `@skelet/storefront-core`, a failed action answers a message
  key for any code the table knows, on every action and not only on the code's home page - a wrong password is
  `invalidCredentials`, a rate limit `tooManyRequests`. Results gain `ref`, the request id of a fault, and the cart
  results `backendText`. `cart/coupon-errors` is gone; `errors/codes` replaces it. `GraphQLRequestError` and
  `BackendUnavailableError` carry `requestId`, and a call that is not cached sends `X-Request-Id`.
