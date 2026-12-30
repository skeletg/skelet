- **A request that is stopped stops its statement, and keeps its connection.** A statement whose request ended had its
  connection closed under it, with the cancel sent in the background and never confirmed, and the pool paid a
  reconnect. The driver now sends the cancel request first, waits for the server's answer and returns the connection
  to the pool.
- **One stuck statement cannot stop a background loop.** The outbox, the scheduler, the webhook and tracking queues,
  the data-transfer loop and the revalidation queue claimed work on a context with no deadline, so a claim waiting on
  a lock held its loop for as long as the lock was held. Each statement of a loop's own now has 30 seconds.
- **What a payment gateway answered is recorded even when the request has ended.** An authorization, a capture, a
  refund or a void whose request was cut after the gateway answered could leave the ledger without it. The write
  that follows a gateway call now runs on a context of its own.
- **A panic in a goroutine no longer ends the process.** Work started off the request path - the stock coalescer, the
  currency refresh, the revalidation fan-out, a data job's heartbeat, carrier quotes, account mail, and in Signals
  the roster refresh, the archive upload and the ClickHouse flush loop among others - ran with no recovery, and a
  panic there took down every request in flight. A panic in an admin's notification stream ends that stream and
  leaves the others open.
- **A background loop that returned stayed dead, with nothing logged.** It is logged with its name and started again
  after a pause.
- **A mail relay that is down no longer suppresses the recipient.** A dial error that named port 587, a refused
  sign-in and a refused sender were read as a hard bounce of the address being written to.
- **A Liquid email template that panics the renderer** is refused at save as `EMAIL_SCRIPT_RENDER_FAILED`, and at send
  falls back to the plainly interpolated body like any template error.
- **An event the outbox gave up on was marked delivered,** which made it indistinguishable from one that was. An
  undecodable event now says whether no decoder is registered for its type or its payload could not be decoded.
