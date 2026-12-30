- **Every error code is listed.** [docs/errors.md](../../docs/errors.md) is the contract for returning, logging
  and reading an error, and ends with a generated table of every code: the class, the sentence, which API can
  answer it and whether a storefront is expected to word it. `skelet gen` keeps it current and `skelet check
  codegen` fails when it has drifted.
- **An answer and its log line share an id.** `extensions.request_id`, the `X-Request-Id` header and the HTTP error
  body carry the id the server logged under. It follows the work on: `event_outbox`, `webhook_queue` and
  `webhook_deliveries` gain a `request_id` column, so a webhook delivery can be traced to the request that caused
  it, and a call to Signals sends it as `x-request-id`. A caller's own `X-Request-Id` is kept.
- **An error's log line says what failed and where.** Beside the code and class it names the operation, the source
  line that built the error and the whole chain of causes; when a query failed underneath, `db_query` and
  `db_origin` name the query and the repository line that ran it. The error reporter is tagged with the same.
- **`extensions.field` and `extensions.references`.** A refusal about one input names it, and a delete refused
  because the record is in use says how many records use it.
- **One way to build an error, and gates that hold it.** `lib/apperr` has a constructor for each class
  (`Invalid`, `NotFound`, `Conflict`, `Unavailable`, `Internal`), `Because` to keep a cause out of the message, and
  `Detail` to add a value for the client. `httpx.WriteError` answers for a plain handler. Lint refuses the `log`
  package, a slog call that drops its context, and an error discarded without a reason.
- **`readError`, `errorText` and `ErrorNotice` in the dashboard SDK,** so a plugin's screens read and show a
  failure the way the dashboard's own do.
- **The codes a shopper can be answered with are a list.** `graph/front/shopper_codes.go` generates
  `@skelet/storefront-core/errors/codes.gen.ts`, and `nextjs-vetrina`'s tests fail on a code with no sentence in a
  language the template ships.
