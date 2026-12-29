-- name: CreateInventoryTransfer :one
-- The number comes from the column's default, so it is taken from the sequence in the same statement
INSERT INTO inventory_transfers (source_location_id, destination_location_id, note)
VALUES (sqlc.arg(source_location_id), sqlc.arg(destination_location_id), sqlc.arg(note))
RETURNING *;

-- name: GetInventoryTransfer :one
SELECT * FROM inventory_transfers WHERE id = $1;

-- name: GetInventoryTransferForUpdate :one
-- Every step that changes a transfer reads it under this lock first, so two ships of one draft - or a ship racing an
-- edit of its lines - can't both act on the status they read
SELECT * FROM inventory_transfers WHERE id = $1 FOR UPDATE;

-- name: UpdateInventoryTransferHeader :one
UPDATE inventory_transfers
SET source_location_id = sqlc.arg(source_location_id),
    destination_location_id = sqlc.arg(destination_location_id),
    note = sqlc.arg(note),
    updated_at = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetInventoryTransferStatus :one
-- A step of the transfer's life, with the date that step owns
UPDATE inventory_transfers
SET status = sqlc.arg(status),
    shipped_at = CASE WHEN sqlc.arg(status)::text = 'in_transit' THEN NOW() ELSE shipped_at END,
    received_at = CASE WHEN sqlc.arg(status)::text = 'received' THEN NOW() ELSE received_at END,
    cancelled_at = CASE WHEN sqlc.arg(status)::text = 'cancelled' THEN NOW() ELSE cancelled_at END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteInventoryTransferLines :exec
DELETE FROM inventory_transfer_lines WHERE transfer_id = $1;

-- name: InsertInventoryTransferLine :one
INSERT INTO inventory_transfer_lines (transfer_id, product_id, sku, quantity, "position")
VALUES (sqlc.arg(transfer_id), sqlc.arg(product_id), sqlc.arg(sku), sqlc.arg(quantity), sqlc.arg(position))
RETURNING *;

-- name: ListInventoryTransferLines :many
SELECT * FROM inventory_transfer_lines WHERE transfer_id = $1 ORDER BY "position", id;

-- name: SetInventoryTransferLineReceipt :exec
-- What arrived of a line. Below its quantity is a shortfall, which reached neither location
UPDATE inventory_transfer_lines
SET received_quantity = sqlc.arg(received_quantity)::float8,
    shortfall_reason_id = sqlc.narg(shortfall_reason_id),
    shortfall_note = sqlc.arg(shortfall_note)
WHERE id = sqlc.arg(id);

-- name: InsertInventoryTransferEvent :exec
INSERT INTO inventory_transfer_events (transfer_id, action, admin_id, integration_id)
VALUES (sqlc.arg(transfer_id), sqlc.arg(action), sqlc.narg(admin_id), sqlc.narg(integration_id));

-- name: ListInventoryTransferEvents :many
-- The actor's name is read live: both joins come back null once the admin or the integration is deleted
SELECT e.action, e.created_at, e.admin_id, e.integration_id,
       a.first_name AS admin_first_name, a.last_name AS admin_last_name, a.email AS admin_email,
       i.name AS integration_name
FROM inventory_transfer_events e
LEFT JOIN admin_users a ON a.id = e.admin_id
LEFT JOIN integrations i ON i.id = e.integration_id
WHERE e.transfer_id = $1
ORDER BY e.created_at, e.id;

-- name: ListFilteredInventoryTransfers :many
-- Newest first. The WHERE is CountFilteredInventoryTransfers' word for word, so a page and its count can't disagree
SELECT sqlc.embed(t),
       (SELECT count(*) FROM inventory_transfer_lines l WHERE l.transfer_id = t.id)::int AS line_count
FROM inventory_transfers t
WHERE (sqlc.arg(search)::text = '' OR t.number ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%')
  AND (cardinality(sqlc.arg(statuses)::text[]) = 0 OR t.status = ANY(sqlc.arg(statuses)::text[]))
  AND (cardinality(sqlc.arg(source_location_ids)::uuid[]) = 0 OR t.source_location_id = ANY(sqlc.arg(source_location_ids)::uuid[]))
  AND (cardinality(sqlc.arg(destination_location_ids)::uuid[]) = 0 OR t.destination_location_id = ANY(sqlc.arg(destination_location_ids)::uuid[]))
ORDER BY t.created_at DESC, t.id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountFilteredInventoryTransfers :one
SELECT COUNT(*) FROM inventory_transfers t
WHERE (sqlc.arg(search)::text = '' OR t.number ILIKE '%' || escape_like(sqlc.arg(search)::text) || '%')
  AND (cardinality(sqlc.arg(statuses)::text[]) = 0 OR t.status = ANY(sqlc.arg(statuses)::text[]))
  AND (cardinality(sqlc.arg(source_location_ids)::uuid[]) = 0 OR t.source_location_id = ANY(sqlc.arg(source_location_ids)::uuid[]))
  AND (cardinality(sqlc.arg(destination_location_ids)::uuid[]) = 0 OR t.destination_location_id = ANY(sqlc.arg(destination_location_ids)::uuid[]));

-- name: ListInventoryTransferNumbersInTransit :many
-- Stock these hold is in no level and no item quantity - what a mode flip would lose
SELECT number FROM inventory_transfers WHERE status = 'in_transit' ORDER BY created_at, id;

-- name: ListInventoryTransfersByIDs :many
SELECT sqlc.embed(t),
       (SELECT count(*) FROM inventory_transfer_lines l WHERE l.transfer_id = t.id)::int AS line_count
FROM inventory_transfers t
WHERE t.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListIncomingForProduct :many
-- What is on its way to each location for one product: the lines of the transfers in transit. No column stores this -
-- it is only ever this sum, so there is no counter to drift
SELECT t.destination_location_id, SUM(l.quantity)::float8 AS quantity
FROM inventory_transfer_lines l
JOIN inventory_transfers t ON t.id = l.transfer_id
WHERE l.product_id = sqlc.arg(product_id)::uuid AND t.status = 'in_transit'
GROUP BY t.destination_location_id
ORDER BY t.destination_location_id;
