-- migrate:up
-- How many bytes of session recording a channel has stored on a day (UTC). Replay ingest adds to it and stops storing at
-- the channel's daily ceiling, so made-up sessions cannot fill the store
CREATE TABLE public.lens_replay_usage (
    channel_id uuid NOT NULL,
    day date NOT NULL,
    bytes bigint DEFAULT 0 NOT NULL,
    CONSTRAINT lens_replay_usage_pkey PRIMARY KEY (channel_id, day)
);

-- migrate:down
DROP TABLE public.lens_replay_usage;
