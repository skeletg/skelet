- **A flow on an order or account moment replaces the store's own email only when it is that
  email.** Any active flow on "order placed", "password reset" and the like kept core's mail
  back, even one that sent nothing, or a marketing flow that skips guests and customers who
  haven't opted in - they got no receipt at all. A flow now takes the moment only when it is
  marked transactional and every way through it reaches a send-email step. Any other flow
  runs as before, and the store's own email goes out beside it.
- **A transactional flow that can't build its email retries instead of moving on.** A
  template that failed to render, or a customer or channel that couldn't be read, was logged
  and skipped, with core's email already held back. The run now retries on its usual
  schedule and then fails with the reason.
- **A flow email is sent once per run.** A run that sent its mail and then couldn't save its
  place came back to the same step ten minutes later and sent it again. The run now claims
  the step before the message goes to the sender, as campaigns do.
- **Turning Lens or session replay off stops them being stored.** The settings, and both
  sampling rates, were only told to the storefront tracker; anything else posting to
  `/t/collect` or `/t/rec` was stored regardless. The server now holds to them, with the
  tracker's own sampling so the two agree on every visitor. A signed-in customer is still
  always recorded, and counts as one only when the request proves it.
- **The ingest queue consumer survives a queue server that isn't ready.** A failed lookup
  of the stream when it started ended the consumer for good while events kept being
  published. It now attaches again, backing off up to 30 seconds, and `/healthz` on the
  Signals process answers 503 once it hasn't reached the stream for two minutes.
