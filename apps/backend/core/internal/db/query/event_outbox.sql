-- ==================== Event outbox (internal/outbox relay) ====================

-- name: InsertOutboxEvent :one
-- request_id is the id of the request the event was written in, NULL when there was none
INSERT INTO event_outbox (event_type, payload, request_id)
VALUES (sqlc.arg(event_type), sqlc.arg(payload), sqlc.narg(request_id))
RETURNING *;

-- name: ClaimDueOutboxEvents :many
-- Lease-based relay claim: atomically bump next_attempt_at into the future (the lease) for up to $1 due rows and return them - the claim transaction is just this UPDATE - dispatch happens OUTSIDE any tx so a slow subscriber (webhook retry chain) never holds a DB transaction open - if the process dies mid-dispatch the lease expires and the row is re-claimed: at-least-once - FOR UPDATE SKIP LOCKED keeps replicas and overlapping ticks from double-claiming
UPDATE event_outbox
SET attempts = attempts + 1,
    next_attempt_at = NOW() + make_interval(secs => sqlc.arg(lease_seconds)::int)
WHERE id IN (
    SELECT id FROM event_outbox
    WHERE delivered_at IS NULL AND dead_at IS NULL AND next_attempt_at <= NOW()
    ORDER BY created_at
    LIMIT sqlc.arg(batch_size)
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: MarkOutboxDelivered :exec
UPDATE event_outbox
SET delivered_at = NOW()
WHERE id = $1;

-- name: DeleteDeliveredOutboxBefore :execrows
DELETE FROM event_outbox
WHERE delivered_at IS NOT NULL AND delivered_at < $1::timestamptz;

-- name: RescheduleOutboxEvent :exec
-- Shortens the claim lease after a subscriber failure, so the retry comes on a backoff rather than when the full lease runs out - and keeps what the
-- subscriber said, so a row that is still retrying says why
UPDATE event_outbox
SET next_attempt_at = NOW() + make_interval(secs => sqlc.arg(delay_seconds)::int),
    last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id) AND delivered_at IS NULL AND dead_at IS NULL;

-- name: MarkOutboxDead :exec
-- The row ran out of attempts. It is kept, out of the relay's reach, with the last error: not delivered, which it was not
UPDATE event_outbox
SET dead_at = NOW(),
    last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id) AND delivered_at IS NULL;

-- name: DeleteDeadOutboxBefore :execrows
DELETE FROM event_outbox
WHERE dead_at IS NOT NULL AND dead_at < $1::timestamptz;

-- name: ListDeadOutboxEvents :many
-- The most recently dead first. Never the payload: it holds what the event was about, and this is read to see why it failed
SELECT id, event_type, attempts, created_at, dead_at, last_error, request_id
FROM event_outbox
WHERE dead_at IS NOT NULL
ORDER BY dead_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: GetOutboxEventState :one
-- Whether a row is there and what state it is in, to tell "not dead" from "no such event"
SELECT id, delivered_at, dead_at FROM event_outbox WHERE id = $1;

-- name: RequeueDeadOutboxEvent :one
-- Back to the queue with its attempts reset, due now. Only a dead row: one being delivered is the relay's, and a delivered one is done.
-- last_error stays until the next attempt replaces it, so the row still says what it died of
UPDATE event_outbox
SET dead_at = NULL,
    attempts = 0,
    next_attempt_at = NOW()
WHERE id = $1 AND dead_at IS NOT NULL
RETURNING event_type;

-- name: OutboxBacklog :one
-- What the relay owes right now: the rows that are due and that no claim is holding (a claimed row's next_attempt_at is its lease, in the future,
-- and a row waiting out a retry backoff is not due yet), how far past due the oldest of them is, and how many rows are dead
SELECT
    (SELECT count(*) FROM event_outbox d WHERE d.dead_at IS NOT NULL)::bigint AS dead,
    count(*)::bigint AS due,
    COALESCE(EXTRACT(EPOCH FROM NOW() - MIN(o.next_attempt_at)), 0)::float8 AS oldest_late_seconds
FROM event_outbox o
WHERE o.delivered_at IS NULL AND o.dead_at IS NULL AND o.next_attempt_at <= NOW();
