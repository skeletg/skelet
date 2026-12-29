-- ==================== Adjustment reasons ====================

-- name: ListInventoryAdjustmentReasons :many
SELECT * FROM inventory_adjustment_reasons
WHERE sqlc.arg(include_inactive)::boolean OR is_active
ORDER BY sort_order, name;

-- name: GetInventoryAdjustmentReasonByID :one
SELECT * FROM inventory_adjustment_reasons WHERE id = $1;

-- name: GetInventoryAdjustmentReasonByCode :one
SELECT * FROM inventory_adjustment_reasons WHERE code = $1;

-- name: CreateInventoryAdjustmentReason :one
INSERT INTO inventory_adjustment_reasons (code, name, is_active, sort_order)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateInventoryAdjustmentReason :one
-- The code is not here on purpose: integrations send and receive it, so it never changes once a reason exists
UPDATE inventory_adjustment_reasons
SET name       = COALESCE(sqlc.narg(name)::text, name),
    is_active  = COALESCE(sqlc.narg(is_active)::boolean, is_active),
    sort_order = COALESCE(sqlc.narg(sort_order)::integer, sort_order),
    updated_at = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteInventoryAdjustmentReason :execrows
DELETE FROM inventory_adjustment_reasons WHERE id = $1;
