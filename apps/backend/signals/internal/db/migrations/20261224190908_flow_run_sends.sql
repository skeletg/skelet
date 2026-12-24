-- migrate:up
-- A run's claim on a send-email step, taken before the message is handed to the sender. A run that can't save where it got to is
-- claimed again once its lease lapses and runs the step again - the claim is what stops that sending the mail a second time
CREATE TABLE public.flow_run_sends (
    run_id uuid NOT NULL REFERENCES public.flow_runs(id) ON DELETE CASCADE,
    node_id text NOT NULL,
    claimed_at timestamp with time zone DEFAULT now() NOT NULL,
    PRIMARY KEY (run_id, node_id)
);

-- migrate:down
DROP TABLE public.flow_run_sends;
