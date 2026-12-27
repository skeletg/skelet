-- migrate:up
-- A "what customers say" summary is written in one language, so a channel selling in several keeps one per locale.
-- What was generated before has no language on record: it takes the channel's default and is marked for another pass
ALTER TABLE public.product_review_summaries ADD COLUMN locale text;
UPDATE public.product_review_summaries s SET locale = c.default_locale, is_stale = true FROM public.channels c WHERE c.id = s.channel_id;
ALTER TABLE public.product_review_summaries ALTER COLUMN locale SET NOT NULL;
ALTER TABLE public.product_review_summaries DROP CONSTRAINT product_review_summaries_pkey;
ALTER TABLE public.product_review_summaries ADD CONSTRAINT product_review_summaries_pkey PRIMARY KEY (product_id, channel_id, locale);
ALTER TABLE public.product_review_summaries ADD CONSTRAINT product_review_summaries_locale_fkey FOREIGN KEY (locale) REFERENCES public.locales(code) ON UPDATE CASCADE ON DELETE CASCADE;

-- migrate:down
-- One summary per product and channel again: the channel's default locale's is the one that stays
ALTER TABLE public.product_review_summaries DROP CONSTRAINT IF EXISTS product_review_summaries_locale_fkey;
DELETE FROM public.product_review_summaries s USING public.channels c WHERE c.id = s.channel_id AND s.locale <> c.default_locale;
ALTER TABLE public.product_review_summaries DROP CONSTRAINT product_review_summaries_pkey;
ALTER TABLE public.product_review_summaries DROP COLUMN IF EXISTS locale;
ALTER TABLE public.product_review_summaries ADD CONSTRAINT product_review_summaries_pkey PRIMARY KEY (product_id, channel_id);
