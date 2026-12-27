-- Company reviews: what buyers say about the company itself. internal/companyreview is the only caller

-- name: LockCompanyReviewAspects :exec
-- One save of a channel's aspects at a time: two at once could each pass the limit on active aspects and together exceed it
SELECT pg_advisory_xact_lock(hashtextextended('company_review_aspects:' || sqlc.arg(channel_id)::uuid::text, 0));

-- name: ListCompanyReviewAspects :many
-- A channel's aspects in form order, retired ones included, each with how many reviews have rated it
SELECT a.id, a.channel_id, a.is_required, a.sort_order, a.retired_at, a.created_at, a.updated_at,
       (SELECT COUNT(*) FROM company_review_aspect_ratings r WHERE r.aspect_id = a.id)::bigint AS rating_count
FROM company_review_aspects a
WHERE a.channel_id = sqlc.arg(channel_id)
ORDER BY a.sort_order, a.id;

-- name: ListCompanyReviewAspectLabels :many
-- Every label of every aspect of a channel
SELECT l.aspect_id, l.locale, l.label
FROM company_review_aspect_labels l
JOIN company_review_aspects a ON a.id = l.aspect_id
WHERE a.channel_id = sqlc.arg(channel_id);

-- name: CreateCompanyReviewAspect :one
INSERT INTO company_review_aspects (channel_id, is_required, sort_order, retired_at)
VALUES (sqlc.arg(channel_id), sqlc.arg(is_required), sqlc.arg(sort_order),
        CASE WHEN sqlc.arg(retired)::boolean THEN now() END)
RETURNING id;

-- name: UpdateCompanyReviewAspect :execrows
-- Retiring keeps the moment it was first retired; taking it back clears it. The channel is in the filter so one channel's
-- save can never reach another's aspect
UPDATE company_review_aspects
SET is_required = sqlc.arg(is_required),
    sort_order  = sqlc.arg(sort_order),
    retired_at  = CASE WHEN sqlc.arg(retired)::boolean THEN COALESCE(retired_at, now()) END,
    updated_at  = now()
WHERE id = sqlc.arg(id) AND channel_id = sqlc.arg(channel_id);

-- name: DeleteCompanyReviewAspect :execrows
-- Refused by the ratings' foreign key while any review has rated it
DELETE FROM company_review_aspects WHERE id = sqlc.arg(id) AND channel_id = sqlc.arg(channel_id);

-- name: UpsertCompanyReviewAspectLabel :exec
INSERT INTO company_review_aspect_labels (aspect_id, locale, label)
VALUES (sqlc.arg(aspect_id), sqlc.arg(locale), sqlc.arg(label))
ON CONFLICT (aspect_id, locale) DO UPDATE SET label = EXCLUDED.label;

-- name: DeleteCompanyReviewAspectLabelsExcept :exec
-- The labels an aspect is saved with are all it keeps
DELETE FROM company_review_aspect_labels
WHERE aspect_id = sqlc.arg(aspect_id) AND NOT (locale = ANY(sqlc.arg(keep)::text[]));

-- name: GetCompanyReviewOrder :one
-- What deciding who may review needs to know about an order: whose it is, where it was placed and how far it got
SELECT id, number, channel_id, customer_id, email, status, billing_first_name, billing_last_name
FROM orders
WHERE id = sqlc.arg(id);

-- name: CustomerHasFulfilledOrder :one
-- Whether the customer has an order on the channel that was fulfilled - a cancelled one never is
SELECT EXISTS (
    SELECT 1 FROM orders
    WHERE customer_id = sqlc.arg(customer_id) AND channel_id = sqlc.arg(channel_id) AND status = 'fulfilled'
)::boolean AS has_order;

-- name: GetCompanyReviewCustomer :one
-- A customer of this channel by id - no row for another channel's
SELECT first_name, last_name FROM customers
WHERE id = sqlc.arg(id) AND channel_id = sqlc.arg(channel_id);

-- The three claims below are the write path's first statement, one per rule of "one review": per order, per customer
-- and channel, per guest address and channel. Each writes the review when there is none and otherwise changes nothing,
-- and either way leaves its row locked until the transaction ends - so the second of two submissions arriving together
-- waits for the first and then finds its row. inserted says which happened

-- name: ClaimOrderCompanyReview :one
INSERT INTO company_reviews (channel_id, subject, order_id, customer_id, author_email, author_name, verified_buyer, rating, comment, locale)
VALUES (sqlc.arg(channel_id), 'order', sqlc.arg(order_id)::uuid, sqlc.narg(customer_id), sqlc.narg(author_email),
        sqlc.arg(author_name), sqlc.arg(verified_buyer), sqlc.arg(rating), sqlc.arg(comment), sqlc.arg(locale))
ON CONFLICT (order_id) WHERE subject = 'order'
DO UPDATE SET updated_at = company_reviews.updated_at
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: ClaimCustomerCompanyReview :one
INSERT INTO company_reviews (channel_id, subject, customer_id, author_name, verified_buyer, rating, comment, locale)
VALUES (sqlc.arg(channel_id), 'company', sqlc.arg(customer_id)::uuid,
        sqlc.arg(author_name), sqlc.arg(verified_buyer), sqlc.arg(rating), sqlc.arg(comment), sqlc.arg(locale))
ON CONFLICT (channel_id, customer_id) WHERE subject = 'company' AND customer_id IS NOT NULL
DO UPDATE SET updated_at = company_reviews.updated_at
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: ClaimGuestCompanyReview :one
INSERT INTO company_reviews (channel_id, subject, order_id, author_email, author_name, verified_buyer, rating, comment, locale)
VALUES (sqlc.arg(channel_id), 'company', sqlc.arg(order_id)::uuid, sqlc.arg(author_email)::text,
        sqlc.arg(author_name), sqlc.arg(verified_buyer), sqlc.arg(rating), sqlc.arg(comment), sqlc.arg(locale))
ON CONFLICT (channel_id, author_email) WHERE subject = 'company' AND customer_id IS NULL
DO UPDATE SET updated_at = company_reviews.updated_at
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: GetCompanyReview :one
-- A review with its order's number, '' when it has no order
SELECT sqlc.embed(r), COALESCE(o.number, '')::text AS order_number
FROM company_reviews r
LEFT JOIN orders o ON o.id = r.order_id
WHERE r.id = sqlc.arg(id);

-- name: FindOrderCompanyReview :one
-- The review of an order, when it has one
SELECT id FROM company_reviews WHERE subject = 'order' AND order_id = sqlc.arg(order_id)::uuid;

-- name: FindCustomerCompanyReview :one
-- A customer's review of the company on a channel, when they wrote one
SELECT id FROM company_reviews
WHERE subject = 'company' AND channel_id = sqlc.arg(channel_id) AND customer_id = sqlc.arg(customer_id)::uuid;

-- name: FindGuestCompanyReview :one
-- A guest's review of the company on a channel, by the address of the order they proved
SELECT id FROM company_reviews
WHERE subject = 'company' AND channel_id = sqlc.arg(channel_id) AND author_email = sqlc.arg(author_email)::text AND customer_id IS NULL;

-- name: ReviseCompanyReview :exec
-- An author's changed review goes back to moderation: what an admin decided and answered was about the earlier text.
-- submitted_at stays the day it was first written; a guest's proving order becomes the one they hold now
UPDATE company_reviews
SET rating          = sqlc.arg(rating),
    comment         = sqlc.arg(comment),
    locale          = sqlc.arg(locale),
    author_name     = sqlc.arg(author_name),
    verified_buyer  = sqlc.arg(verified_buyer),
    order_id        = COALESCE(sqlc.narg(order_id), order_id),
    status          = 'pending',
    revision        = revision + 1,
    moderated_by    = NULL,
    moderated_by_integration_id = NULL,
    moderated_at    = NULL,
    moderation_note = '',
    reply           = NULL,
    replied_by      = NULL,
    replied_by_integration_id = NULL,
    replied_at      = NULL,
    updated_at      = now()
WHERE id = sqlc.arg(id);

-- name: ListCompanyReviewAspectRatings :many
-- The aspect ratings of some reviews, retired aspects' included
SELECT review_id, aspect_id, rating FROM company_review_aspect_ratings
WHERE review_id = ANY(sqlc.arg(review_ids)::uuid[]);

-- name: UpsertCompanyReviewAspectRating :exec
INSERT INTO company_review_aspect_ratings (review_id, aspect_id, rating)
VALUES (sqlc.arg(review_id), sqlc.arg(aspect_id), sqlc.arg(rating))
ON CONFLICT (review_id, aspect_id) DO UPDATE SET rating = EXCLUDED.rating;

-- name: DeleteCompanyReviewAspectRatings :exec
-- Takes a review's rating off the aspects named - the ones the form asked about and the author left unrated. A retired
-- aspect is never named, so what was said about it stays
DELETE FROM company_review_aspect_ratings
WHERE review_id = sqlc.arg(review_id) AND aspect_id = ANY(sqlc.arg(aspect_ids)::uuid[]);

-- name: ListCompanyReviews :many
-- The dashboard's list, newest first. Each filter is left out by passing null; channel_ids null is every channel and an
-- empty array is none
SELECT sqlc.embed(r), COALESCE(o.number, '')::text AS order_number
FROM company_reviews r
LEFT JOIN orders o ON o.id = r.order_id
WHERE (sqlc.narg('channel_ids')::uuid[] IS NULL OR r.channel_id = ANY(sqlc.narg('channel_ids')::uuid[]))
  AND (sqlc.narg('status')::text IS NULL OR r.status = sqlc.narg('status')::text)
  AND (sqlc.narg('rating')::smallint IS NULL OR r.rating = sqlc.narg('rating')::smallint)
  AND (sqlc.narg('locale')::text IS NULL OR r.locale = sqlc.narg('locale')::text)
ORDER BY r.submitted_at DESC, r.id DESC
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');

-- name: CountCompanyReviewsByStatus :many
-- The dashboard's count tiles: how many reviews stand in each status under the list's channel, rating and locale
-- filters - so a tile says what the list shows once that status is picked
SELECT r.status, COUNT(*)::int AS count
FROM company_reviews r
WHERE (sqlc.narg('channel_ids')::uuid[] IS NULL OR r.channel_id = ANY(sqlc.narg('channel_ids')::uuid[]))
  AND (sqlc.narg('rating')::smallint IS NULL OR r.rating = sqlc.narg('rating')::smallint)
  AND (sqlc.narg('locale')::text IS NULL OR r.locale = sqlc.narg('locale')::text)
GROUP BY r.status;

-- name: ModerateCompanyReview :one
-- Records an admin's decision - who, when and why - and reports where the review stood before, so the caller can
-- tell a decision from a repeat of one
WITH before AS (
    SELECT b.id, b.status FROM company_reviews b WHERE b.id = sqlc.arg(id) FOR UPDATE
)
UPDATE company_reviews r
SET status                      = sqlc.arg(status),
    moderated_by                = sqlc.narg(moderated_by),
    moderated_by_integration_id = sqlc.narg(moderated_by_integration_id),
    moderated_at                = now(),
    moderation_note             = sqlc.arg(moderation_note),
    updated_at                  = now()
FROM before
WHERE r.id = before.id
RETURNING before.status AS previous_status;

-- name: SetCompanyReviewReply :execrows
-- The company's public answer, given to an approved review only - no row changes for any other
UPDATE company_reviews
SET reply                     = sqlc.arg(reply)::text,
    replied_by                = sqlc.narg(replied_by),
    replied_by_integration_id = sqlc.narg(replied_by_integration_id),
    replied_at                = now(),
    updated_at                = now()
WHERE id = sqlc.arg(id) AND status = 'approved';

-- name: ClearCompanyReviewReply :execrows
-- Takes the company's answer back, wherever the review stands. No row changes when it had none
UPDATE company_reviews
SET reply = NULL, replied_by = NULL, replied_by_integration_id = NULL, replied_at = NULL, updated_at = now()
WHERE id = sqlc.arg(id) AND reply IS NOT NULL;

-- name: CompanyReviewSummary :one
-- What a storefront says of a channel: how many approved reviews it has, their average, and how many gave each number
-- of stars. Every language and both subjects count - the same rows ListApprovedCompanyReviews pages through
SELECT COUNT(*)::int                           AS count,
       COALESCE(AVG(rating), 0)::float8        AS average,
       COUNT(*) FILTER (WHERE rating = 1)::int AS stars_1,
       COUNT(*) FILTER (WHERE rating = 2)::int AS stars_2,
       COUNT(*) FILTER (WHERE rating = 3)::int AS stars_3,
       COUNT(*) FILTER (WHERE rating = 4)::int AS stars_4,
       COUNT(*) FILTER (WHERE rating = 5)::int AS stars_5
FROM company_reviews
WHERE channel_id = sqlc.arg(channel_id) AND status = 'approved';

-- name: CompanyReviewAspectAverages :many
-- The average of each aspect the channel asks about, over its approved reviews. A retired aspect has no row, and
-- neither has one nobody rated yet
SELECT ar.aspect_id, AVG(ar.rating)::float8 AS average, COUNT(*)::int AS count
FROM company_review_aspect_ratings ar
JOIN company_reviews r ON r.id = ar.review_id
JOIN company_review_aspects a ON a.id = ar.aspect_id
WHERE r.channel_id = sqlc.arg(channel_id) AND r.status = 'approved' AND a.retired_at IS NULL
GROUP BY ar.aspect_id;

-- name: ListApprovedCompanyReviews :many
-- The storefront's list: a channel's approved reviews, newest first
SELECT sqlc.embed(r), COALESCE(o.number, '')::text AS order_number
FROM company_reviews r
LEFT JOIN orders o ON o.id = r.order_id
WHERE r.channel_id = sqlc.arg(channel_id) AND r.status = 'approved'
ORDER BY r.submitted_at DESC, r.id DESC
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');
