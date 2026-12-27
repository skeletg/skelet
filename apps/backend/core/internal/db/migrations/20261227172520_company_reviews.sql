-- migrate:up
-- What a buyer says about the company itself rather than about a product: about one order, or about shopping on the
-- channel as a whole. Which of the two a channel asks for is its reviews/company/subject setting, and a row keeps the
-- subject it was written under, so changing the setting orphans nothing
--
-- An author is a customer, or a guest proving an order by its email. author_email is the guest's, lowercased, and is
-- only ever matched against - no API returns it
CREATE TABLE public.company_reviews (
    id              uuid DEFAULT uuidv7() NOT NULL PRIMARY KEY,
    channel_id      uuid NOT NULL REFERENCES public.channels(id) ON DELETE CASCADE,
    subject         text NOT NULL,
    order_id        uuid REFERENCES public.orders(id) ON DELETE CASCADE,
    customer_id     uuid REFERENCES public.customers(id) ON DELETE CASCADE,
    author_email    text,
    author_name     text DEFAULT ''::text NOT NULL,
    verified_buyer  boolean DEFAULT false NOT NULL,
    rating          smallint NOT NULL,
    comment         text DEFAULT ''::text NOT NULL,
    locale          text NOT NULL,
    status          text DEFAULT 'pending'::text NOT NULL,
    revision        integer DEFAULT 1 NOT NULL,
    -- Who decided and who answered: an admin, or the integration whose token did it. Both null once that one is deleted
    moderated_by    uuid REFERENCES public.admin_users(id) ON DELETE SET NULL,
    moderated_by_integration_id uuid REFERENCES public.integrations(id) ON DELETE SET NULL,
    moderated_at    timestamp with time zone,
    moderation_note text DEFAULT ''::text NOT NULL,
    reply           text,
    replied_by      uuid REFERENCES public.admin_users(id) ON DELETE SET NULL,
    replied_by_integration_id uuid REFERENCES public.integrations(id) ON DELETE SET NULL,
    replied_at      timestamp with time zone,
    submitted_at    timestamp with time zone DEFAULT now() NOT NULL,
    updated_at      timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT company_reviews_subject_check CHECK (subject = ANY (ARRAY['order'::text, 'company'::text])),
    CONSTRAINT company_reviews_status_check CHECK (status = ANY (ARRAY['pending'::text, 'approved'::text, 'rejected'::text])),
    CONSTRAINT company_reviews_rating_check CHECK (rating BETWEEN 1 AND 5),
    CONSTRAINT company_reviews_author_check CHECK (customer_id IS NOT NULL OR (order_id IS NOT NULL AND author_email IS NOT NULL)),
    CONSTRAINT company_reviews_order_subject_check CHECK (subject <> 'order'::text OR order_id IS NOT NULL)
);

-- One review per order; one per customer and channel; one per guest address and channel. The write path upserts on
-- these, which is what leaves one row when two submissions race
CREATE UNIQUE INDEX company_reviews_order_unique_idx ON public.company_reviews USING btree (order_id) WHERE (subject = 'order'::text);
CREATE UNIQUE INDEX company_reviews_customer_unique_idx ON public.company_reviews USING btree (channel_id, customer_id) WHERE (subject = 'company'::text AND customer_id IS NOT NULL);
CREATE UNIQUE INDEX company_reviews_guest_unique_idx ON public.company_reviews USING btree (channel_id, author_email) WHERE (subject = 'company'::text AND customer_id IS NULL);

-- The storefront's list, newest first, and the dashboard's queue
CREATE INDEX company_reviews_channel_approved_idx ON public.company_reviews USING btree (channel_id, submitted_at DESC, id DESC) WHERE (status = 'approved'::text);
CREATE INDEX company_reviews_channel_status_idx ON public.company_reviews USING btree (channel_id, status, submitted_at DESC, id DESC);

-- A customer's or an order's reviews by that id alone: what the two cascades and the erasure step look up, and what
-- none of the partial indexes above can answer
CREATE INDEX company_reviews_customer_idx ON public.company_reviews USING btree (customer_id) WHERE (customer_id IS NOT NULL);
CREATE INDEX company_reviews_order_idx ON public.company_reviews USING btree (order_id) WHERE (order_id IS NOT NULL);

-- migrate:down
DROP TABLE IF EXISTS public.company_reviews;
