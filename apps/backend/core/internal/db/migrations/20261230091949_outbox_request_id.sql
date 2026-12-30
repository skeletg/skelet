-- migrate:up
-- The id of the request that wrote the event, so the relay can log under it and a webhook delivery can be traced
-- back to it. NULL for an event no request was behind - a job's, a worker's, or one written before this column
ALTER TABLE public.event_outbox ADD COLUMN request_id text;

-- migrate:down
ALTER TABLE public.event_outbox DROP COLUMN request_id;
