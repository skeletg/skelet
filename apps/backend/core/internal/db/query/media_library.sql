-- name: CreateMediaAsset :one
INSERT INTO media_assets (
    id, directory_prefix, filename, object_key,
    mime_type, size_bytes, width, height, status,
    title, alt_text, caption, notes, created_by, updated_by, visibility
) VALUES (
    $1, $2, $3, $4,
    $5, $6, $7, $8, $9,
    $10, $11, $12, $13, $14, $15, $16
)
RETURNING *;

-- name: GetMediaAssetByID :one
SELECT * FROM media_assets WHERE id = $1;

-- name: GetMediaAssetsByIDs :many
SELECT * FROM media_assets WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListMediaAssetsByDirectory :many
SELECT * FROM media_assets
-- The folder's own files, not its subfolders' - starts_with because a folder name may hold LIKE's _ wildcard
WHERE starts_with(object_key, $1::text) AND strpos(substr(object_key, length($1::text) + 1), '/') = 0
  AND visibility = $2
ORDER BY created_at DESC, filename;

-- name: ListMediaAssetsByPathRecursive :many
-- The two stores are separate key spaces, so a prefix is only ever one store's
SELECT * FROM media_assets
WHERE starts_with(object_key, $1::text) AND visibility = $2
ORDER BY object_key, filename;

-- name: SearchMediaAssets :many
SELECT * FROM media_assets
WHERE
    starts_with(object_key, $1::text)
    AND ($2::text = '' OR starts_with(mime_type, $2::text || '/'))
    AND (
        $3::text = ''
        OR filename ILIKE '%' || escape_like($3::text) || '%'
        OR title ILIKE '%' || escape_like($3::text) || '%'
        OR alt_text ILIKE '%' || escape_like($3::text) || '%'
        OR caption ILIKE '%' || escape_like($3::text) || '%'
        OR notes ILIKE '%' || escape_like($3::text) || '%'
    )
    AND visibility = $7
-- $6 picks the order: '' or newest, oldest, name, largest. The picker pages by offset, so id settles every tie
ORDER BY
    CASE WHEN $6::text = 'name' THEN lower(filename) END ASC,
    CASE WHEN $6::text = 'largest' THEN size_bytes END DESC,
    CASE WHEN $6::text = 'oldest' THEN created_at END ASC,
    updated_at DESC, filename, id
LIMIT $4 OFFSET $5;

-- name: CountSearchMediaAssets :one
SELECT count(*) FROM media_assets
WHERE
    starts_with(object_key, $1::text)
    AND ($2::text = '' OR starts_with(mime_type, $2::text || '/'))
    AND (
        $3::text = ''
        OR filename ILIKE '%' || escape_like($3::text) || '%'
        OR title ILIKE '%' || escape_like($3::text) || '%'
        OR alt_text ILIKE '%' || escape_like($3::text) || '%'
        OR caption ILIKE '%' || escape_like($3::text) || '%'
        OR notes ILIKE '%' || escape_like($3::text) || '%'
    )
    AND visibility = $4;

-- name: ConfirmMediaAssetUpload :one
UPDATE media_assets
SET
    status = 'ready',
    width = $2,
    height = $3,
    updated_by = $4,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateMediaAssetMetadata :one
UPDATE media_assets
SET
    title = $2,
    alt_text = $3,
    caption = $4,
    notes = $5,
    updated_by = $6,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UpdateMediaAssetLocation :one
UPDATE media_assets
SET
    directory_prefix = $2,
    filename = $3,
    object_key = $4,
    updated_by = $5,
    visibility = $6,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteMediaAsset :exec
DELETE FROM media_assets WHERE id = $1;

-- name: DeleteMediaAssetsByDirectoryPrefix :exec
DELETE FROM media_assets
WHERE starts_with(object_key, $1::text) AND visibility = $2;

-- name: SetMediaFocalPoint :one
UPDATE media_assets
SET focal_x = $2, focal_y = $3
WHERE id = $1
RETURNING *;

-- name: GetMediaAssetByObjectKey :one
SELECT * FROM media_assets WHERE object_key = $1 AND status = 'ready';

-- name: ListOrphanProductOptionAssets :many
-- Customer option uploads that never made it onto a line (or whose line was removed) - cart and order line options snapshot the asset's PUBLIC URL, so reference = any file_url ending in the object key - order rows never delete, which correctly pins assets referenced by placed orders forever
SELECT * FROM media_assets
WHERE media_assets.object_key LIKE 'product-options/%'
  AND media_assets.created_at < sqlc.arg(cutoff)
  AND NOT EXISTS (
    SELECT 1 FROM cart_line_options c
    WHERE c.file_url != '' AND c.file_url LIKE '%' || escape_like(media_assets.object_key)
  )
  AND NOT EXISTS (
    SELECT 1 FROM order_line_options o
    WHERE o.file_url != '' AND o.file_url LIKE '%' || escape_like(media_assets.object_key)
  )
  -- One picked from the library as an option's or a choice's picture is in use too
  AND NOT EXISTS (SELECT 1 FROM catalog_product_options po WHERE po.image_asset_id = media_assets.id)
  AND NOT EXISTS (SELECT 1 FROM catalog_product_option_values pv WHERE pv.image_asset_id = media_assets.id)
ORDER BY media_assets.created_at
LIMIT sqlc.arg(max_rows);

-- A shopper's review upload that no review took: staged and never submitted, or published by a submission that was then
-- refused and never sent again. created_by IS NULL leaves alone a file an admin put in that folder through the library
-- name: ListUnattachedReviewUploads :many
SELECT * FROM media_assets
WHERE media_assets.directory_prefix LIKE 'reviews/%'
  AND media_assets.created_by IS NULL
  AND media_assets.created_at < sqlc.arg(cutoff)
  AND NOT EXISTS (SELECT 1 FROM review_media rm WHERE rm.asset_id = media_assets.id)
ORDER BY media_assets.created_at, media_assets.id
LIMIT sqlc.arg(max_rows);

-- Which of these keys a private row names, whatever its status: a file still staged, or one taken out of public reach.
-- An object in the private store under any other key belongs to no row
-- name: ListPrivateAssetKeys :many
SELECT object_key FROM media_assets
WHERE visibility = 'private'
  AND object_key = ANY(sqlc.arg(object_keys)::text[]);
