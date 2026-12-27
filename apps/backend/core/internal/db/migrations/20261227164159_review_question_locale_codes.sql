-- migrate:up
-- A question's wording is stored under the locale's canonical lowercase code, the way the locales table spells it - a row
-- saved as "de-AT" was never read back for a "de-at" page. Where two spellings of one locale exist, the newer wording stays
DELETE FROM public.review_question_content c
USING public.review_question_content o
WHERE o.question_id = c.question_id
  AND lower(btrim(o.locale)) = lower(btrim(c.locale))
  AND o.locale <> c.locale
  AND (o.updated_at, o.locale) > (c.updated_at, c.locale);
UPDATE public.review_question_content SET locale = lower(btrim(locale)) WHERE locale <> lower(btrim(locale));

-- migrate:down
-- Nothing to undo: the spelling a row had before isn't kept, and both spellings read the same from here on
