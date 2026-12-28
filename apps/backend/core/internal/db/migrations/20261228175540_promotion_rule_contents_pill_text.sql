-- migrate:up
-- A badge's pill is words on a product card, so it is translated like the rule's label: one per locale, beside the label and the
-- terms. Empty means this locale has none of its own and reads the next one down, ending at the rule's own pill_text
ALTER TABLE public.promotion_rule_contents ADD COLUMN pill_text text DEFAULT ''::text NOT NULL;

-- migrate:down
ALTER TABLE public.promotion_rule_contents DROP COLUMN IF EXISTS pill_text;
