-- migrate:up
-- A coupon code belongs to a channel - the one its rule runs on - or to every channel when the rule is global. The code row carries
-- that channel so the unique index can sit on it: two channels may each run WELCOME10, one channel may not run it twice, and two
-- global rules may not share it (NULLS NOT DISTINCT). That a global code also blocks every channel is not something an index can
-- say - the code writers check it under one advisory lock, see LockPromotionCodes
ALTER TABLE public.promotion_codes ADD COLUMN channel_id uuid;

ALTER TABLE ONLY public.promotion_codes
    ADD CONSTRAINT promotion_codes_channel_id_fkey FOREIGN KEY (channel_id) REFERENCES public.channels(id) ON DELETE CASCADE;

UPDATE public.promotion_codes c
SET channel_id = r.channel_id
FROM public.promotion_rules r
WHERE r.id = c.rule_id AND r.channel_id IS NOT NULL;

-- The column is the rule's channel and nothing else, so two triggers keep it and no writer sets it: none can get it wrong, and a
-- process still running the code from before this migration fills it too
CREATE FUNCTION public.promotion_codes_set_channel() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.channel_id := (SELECT r.channel_id FROM public.promotion_rules r WHERE r.id = NEW.rule_id);
    RETURN NEW;
END;
$$;

CREATE TRIGGER promotion_codes_set_channel BEFORE INSERT OR UPDATE OF rule_id, channel_id ON public.promotion_codes
    FOR EACH ROW EXECUTE FUNCTION public.promotion_codes_set_channel();

CREATE FUNCTION public.promotion_rules_move_codes() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    UPDATE public.promotion_codes SET channel_id = NEW.channel_id WHERE rule_id = NEW.id;
    RETURN NULL;
END;
$$;

CREATE TRIGGER promotion_rules_move_codes AFTER UPDATE OF channel_id ON public.promotion_rules
    FOR EACH ROW WHEN (OLD.channel_id IS DISTINCT FROM NEW.channel_id) EXECUTE FUNCTION public.promotion_rules_move_codes();

ALTER TABLE ONLY public.promotion_codes DROP CONSTRAINT promotion_codes_code_key;

ALTER TABLE ONLY public.promotion_codes
    ADD CONSTRAINT promotion_codes_channel_id_code_key UNIQUE NULLS NOT DISTINCT (channel_id, code);

-- migrate:down
-- Back to one code per install. This fails while two channels share a code, on purpose - the other way is deleting someone's codes
ALTER TABLE ONLY public.promotion_codes DROP CONSTRAINT IF EXISTS promotion_codes_channel_id_code_key;

ALTER TABLE ONLY public.promotion_codes
    ADD CONSTRAINT promotion_codes_code_key UNIQUE (code);

DROP TRIGGER IF EXISTS promotion_rules_move_codes ON public.promotion_rules;
DROP FUNCTION IF EXISTS public.promotion_rules_move_codes();
DROP TRIGGER IF EXISTS promotion_codes_set_channel ON public.promotion_codes;
DROP FUNCTION IF EXISTS public.promotion_codes_set_channel();

ALTER TABLE public.promotion_codes DROP COLUMN IF EXISTS channel_id;
