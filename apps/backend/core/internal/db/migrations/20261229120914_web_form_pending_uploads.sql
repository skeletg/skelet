-- migrate:up
-- A form upload that has been signed and not yet named by a submission. The row is written when the upload is signed and
-- deleted when a submission keeps the file, so what is left after a day is a file nobody sent the form for - and the only
-- record that it exists, since a form upload has no row anywhere else until it is submitted
CREATE TABLE public.web_form_pending_uploads (
    object_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT web_form_pending_uploads_pkey PRIMARY KEY (object_key)
);

CREATE INDEX web_form_pending_uploads_created_idx ON public.web_form_pending_uploads USING btree (created_at);

-- migrate:down
-- Uploads signed before the rollback are then never swept, as before this table existed
DROP TABLE public.web_form_pending_uploads;
