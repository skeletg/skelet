-- What the merchant names at checkout, per locale - delivery options, the built-in carrier's shipping methods and
-- payment methods. Locales are stored lower-case, as the locales table holds them

-- name: ListDeliveryOptionTranslations :many
SELECT * FROM delivery_option_translations
WHERE option_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY locale;

-- name: UpsertDeliveryOptionTranslation :one
INSERT INTO delivery_option_translations (option_id, locale, name, description)
VALUES (sqlc.arg(option_id), LOWER(sqlc.arg(locale)), sqlc.arg(name), sqlc.arg(description))
ON CONFLICT (option_id, locale) DO UPDATE
SET name        = EXCLUDED.name,
    description = EXCLUDED.description,
    updated_at  = NOW()
RETURNING *;

-- name: DeleteDeliveryOptionTranslationsNotIn :exec
DELETE FROM delivery_option_translations
WHERE option_id = sqlc.arg(option_id) AND NOT (locale = ANY(sqlc.arg(keep)::text[]));

-- name: ListShippingMethodTranslations :many
SELECT * FROM shipping_method_translations
WHERE method_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY locale;

-- name: UpsertShippingMethodTranslation :one
INSERT INTO shipping_method_translations (method_id, locale, name)
VALUES (sqlc.arg(method_id), LOWER(sqlc.arg(locale)), sqlc.arg(name))
ON CONFLICT (method_id, locale) DO UPDATE
SET name       = EXCLUDED.name,
    updated_at = NOW()
RETURNING *;

-- name: DeleteShippingMethodTranslationsNotIn :exec
DELETE FROM shipping_method_translations
WHERE method_id = sqlc.arg(method_id) AND NOT (locale = ANY(sqlc.arg(keep)::text[]));

-- name: ListPaymentMethodTranslations :many
SELECT * FROM payment_method_translations
WHERE payment_method_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY locale;

-- name: UpsertPaymentMethodTranslation :one
INSERT INTO payment_method_translations (payment_method_id, locale, display_name, instructions)
VALUES (sqlc.arg(payment_method_id), LOWER(sqlc.arg(locale)), sqlc.arg(display_name), sqlc.arg(instructions))
ON CONFLICT (payment_method_id, locale) DO UPDATE
SET display_name = EXCLUDED.display_name,
    instructions = EXCLUDED.instructions,
    updated_at   = NOW()
RETURNING *;

-- name: DeletePaymentMethodTranslationsNotIn :exec
DELETE FROM payment_method_translations
WHERE payment_method_id = sqlc.arg(payment_method_id) AND NOT (locale = ANY(sqlc.arg(keep)::text[]));

-- name: GetPaymentMethodID :one
-- A payment method is addressed by its channel and provider everywhere but here, where the translations hang off the row
SELECT id FROM payment_methods WHERE channel_id = sqlc.arg(channel_id) AND provider_slug = sqlc.arg(provider_slug);
