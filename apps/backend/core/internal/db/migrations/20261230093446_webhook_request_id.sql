-- migrate:up
-- The id of the request behind a delivery: stamped on the queue row when the event is queued, and copied to the record
-- of each attempt. NULL when no request was behind the event, and on rows written before these columns
ALTER TABLE public.webhook_queue ADD COLUMN request_id text;
ALTER TABLE public.webhook_deliveries ADD COLUMN request_id text;

-- migrate:down
ALTER TABLE public.webhook_deliveries DROP COLUMN request_id;
ALTER TABLE public.webhook_queue DROP COLUMN request_id;
