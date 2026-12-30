- **A mistake the caller can fix is no longer answered `internal error`.** Some 650 errors across the backend
  were built without a class, so a missing name, an id that did not parse or a record in the wrong state reached a
  shopper or an integration as `INTERNAL`. Each now carries its class - `VALIDATION`, `NOT_FOUND`, `CONFLICT`,
  `UNAVAILABLE` - and answers `INVALID_INPUT`, `INVALID_ID`, `NOT_FOUND`, `CONFLICT`, `NOT_CONFIGURED` or
  `PROVIDER_BAD_RESPONSE`, or a code of its own where a client has to tell it from its neighbours. On the
  storefront API their sentences were replaced with `internal error`; a shopper reads them now, so each was held to
  fixed wording and the caller's own input, with the cause kept for the log. A test fails the build on an error
  built without a class.
- **A failure in the background is no longer lost.** Event subscribers, the outbox, scheduled jobs and the queue
  workers logged through the standard `log` package, which carries no level and never reached the error reporter.
  They log structured lines now, a fault at Error. Some 220 errors that were discarded with `_ =` are returned,
  logged with the record they concern, or say why they are safe to ignore; a stored JSON column that cannot be
  read logs its table and row instead of quietly reading as empty.
- **A blog post, category, tag or author is never saved without its storefront address.** The record and its URL
  rewrites are written in one transaction, so a taken path refuses the save with `URL_PATH_TAKEN` where it used to
  leave a post nobody could open.
- **A Signals failure says what it was.** The suite classified errors by matching their wording, and anything it
  did not recognise reached the dashboard as a validation error with the database's text. A failure now travels as
  a gRPC status chosen by its class, a fault reads `internal error` with the cause in the suite's log, and the
  request's id crosses the wire so core's log line and the suite's can be found together.
- **The dashboard shows a failure, and a reference to quote.** A failed save or load printed the server's raw
  message, or nothing at all - about 60 actions swallowed a rejection in silence. Every screen reads a failure
  through one reader: a refusal in the server's words, a fault as a plain sentence with the request id and a button
  that copies it. A delete refused because the record is in use, and a refusal about one field, are read from
  `extensions.references` and `extensions.field` instead of from the sentence.
- **A shopper reads a refusal in the page's language, never `internal error`.** The storefront looks a refusal up
  by its code and says it from the template's messages; `nextjs-vetrina` has a sentence in English and German for
  every code a shopper can be answered with. A fault, or a backend that did not answer, reads one plain sentence
  with a reference. `astro-shop` tells a fault by its class, and its error page shows the reference.
