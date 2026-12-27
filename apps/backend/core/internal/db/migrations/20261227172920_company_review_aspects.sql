-- migrate:up
-- What a channel asks its buyers to rate beside the overall score - delivery, packaging, support. Each channel has its
-- own. An aspect leaves the form by being retired, not deleted, once a review has rated it: the ratings it collected
-- keep their meaning, and the key below refuses the delete
CREATE TABLE public.company_review_aspects (
    id          uuid DEFAULT uuidv7() NOT NULL PRIMARY KEY,
    channel_id  uuid NOT NULL REFERENCES public.channels(id) ON DELETE CASCADE,
    is_required boolean DEFAULT false NOT NULL,
    sort_order  integer DEFAULT 0 NOT NULL,
    retired_at  timestamp with time zone,
    created_at  timestamp with time zone DEFAULT now() NOT NULL,
    updated_at  timestamp with time zone DEFAULT now() NOT NULL
);
CREATE INDEX company_review_aspects_channel_idx ON public.company_review_aspects USING btree (channel_id, sort_order, id);

-- An aspect's name in each language the channel sells in. locale is stored lowercase
CREATE TABLE public.company_review_aspect_labels (
    aspect_id uuid NOT NULL REFERENCES public.company_review_aspects(id) ON DELETE CASCADE,
    locale    text NOT NULL,
    label     text NOT NULL,
    PRIMARY KEY (aspect_id, locale)
);
CREATE INDEX idx_company_review_aspect_labels_locale ON public.company_review_aspect_labels USING btree (locale);

-- The aspect key is checked when the statement ends rather than at once, so deleting a channel - which takes its
-- reviews and its aspects together - isn't refused by whichever goes first
CREATE TABLE public.company_review_aspect_ratings (
    review_id uuid NOT NULL REFERENCES public.company_reviews(id) ON DELETE CASCADE,
    aspect_id uuid NOT NULL REFERENCES public.company_review_aspects(id),
    rating    smallint NOT NULL,
    PRIMARY KEY (review_id, aspect_id),
    CONSTRAINT company_review_aspect_ratings_rating_check CHECK (rating BETWEEN 1 AND 5)
);
CREATE INDEX company_review_aspect_ratings_aspect_idx ON public.company_review_aspect_ratings USING btree (aspect_id);

-- migrate:down
DROP TABLE IF EXISTS public.company_review_aspect_ratings;
DROP TABLE IF EXISTS public.company_review_aspect_labels;
DROP TABLE IF EXISTS public.company_review_aspects;
