-- migrate:up
-- A rule's translation is stored under the locale's canonical lowercase code, the way the locales table spells it - a row
-- saved as "DE" was never read back for a "de" page. Where two spellings of one locale exist on a rule, the newer wording stays
DELETE FROM public.promotion_rule_contents c
USING public.promotion_rule_contents o
WHERE o.rule_id = c.rule_id
  AND lower(btrim(o.locale)) = lower(btrim(c.locale))
  AND o.locale <> c.locale
  AND (o.updated_at, o.locale) > (c.updated_at, c.locale);
UPDATE public.promotion_rule_contents SET locale = lower(btrim(locale)) WHERE locale <> lower(btrim(locale));

-- migrate:down
-- Nothing to undo: the spelling a row had before isn't kept, and both spellings read the same from here on
