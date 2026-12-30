-- migrate:up
-- An event that ran out of attempts was marked delivered so the relay would stop claiming it, which made it read as handled and kept nothing of why it
-- was not. It is kept as dead instead: dead_at is when it was given up on, last_error is the last thing a subscriber (or the decoder) said. A row that is
-- still retrying carries last_error too. Dead rows leave the index the relay claims from, and get one of their own for the list and the count
ALTER TABLE public.event_outbox ADD COLUMN dead_at timestamp with time zone, ADD COLUMN last_error text;
DROP INDEX public.idx_event_outbox_due;
CREATE INDEX idx_event_outbox_due ON public.event_outbox USING btree (next_attempt_at) WHERE ((delivered_at IS NULL) AND (dead_at IS NULL));
CREATE INDEX idx_event_outbox_dead ON public.event_outbox USING btree (dead_at) WHERE (dead_at IS NOT NULL);

-- migrate:down
-- Back to what a dead row was before: a delivered one, which is the only state the older relay will not claim again. Its error is lost with the column
UPDATE public.event_outbox SET delivered_at = dead_at WHERE dead_at IS NOT NULL AND delivered_at IS NULL;
DROP INDEX public.idx_event_outbox_dead;
DROP INDEX public.idx_event_outbox_due;
CREATE INDEX idx_event_outbox_due ON public.event_outbox USING btree (next_attempt_at) WHERE (delivered_at IS NULL);
ALTER TABLE public.event_outbox DROP COLUMN dead_at, DROP COLUMN last_error;
