-- migrate:up
-- A stock transfer moves products from one location to another in two steps. Shipping it takes each line off the source
-- level; receiving it puts what arrived on the destination level. In between the stock is in no level at all, which is
-- what keeps it from being sold - "in transit" is these rows, not a counter anywhere. Global, like the locations it names
CREATE SEQUENCE public.inventory_transfer_number_seq;

CREATE TABLE public.inventory_transfers (
    id                      uuid DEFAULT uuidv7() NOT NULL PRIMARY KEY,
    number                  text DEFAULT ('TR-'::text || lpad((nextval('public.inventory_transfer_number_seq'::regclass))::text, 6, '0'::text)) NOT NULL,
    -- RESTRICT: a location a transfer names is deactivated, not deleted, so no transfer loses an end
    source_location_id      uuid NOT NULL REFERENCES public.inventory_locations(id) ON DELETE RESTRICT,
    destination_location_id uuid NOT NULL REFERENCES public.inventory_locations(id) ON DELETE RESTRICT,
    status                  text DEFAULT 'draft'::text NOT NULL,
    note                    text DEFAULT ''::text NOT NULL,
    shipped_at              timestamp with time zone,
    received_at             timestamp with time zone,
    cancelled_at            timestamp with time zone,
    created_at              timestamp with time zone DEFAULT now() NOT NULL,
    updated_at              timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inventory_transfers_number_key UNIQUE (number),
    CONSTRAINT inventory_transfers_status_check CHECK (status = ANY (ARRAY['draft'::text, 'in_transit'::text, 'received'::text, 'cancelled'::text])),
    CONSTRAINT inventory_transfers_locations_check CHECK (source_location_id <> destination_location_id)
);
CREATE INDEX idx_inv_transfers_status_created ON public.inventory_transfers USING btree (status, created_at DESC);
CREATE INDEX idx_inv_transfers_source ON public.inventory_transfers USING btree (source_location_id);
CREATE INDEX idx_inv_transfers_destination ON public.inventory_transfers USING btree (destination_location_id);

-- A line outlives its product: product_id goes null and the SKU it had stays, so a finished transfer still reads. The
-- name is not copied - it is catalog content keyed by locale, shown live while the product exists
CREATE TABLE public.inventory_transfer_lines (
    id                  uuid DEFAULT uuidv7() NOT NULL PRIMARY KEY,
    transfer_id         uuid NOT NULL REFERENCES public.inventory_transfers(id) ON DELETE CASCADE,
    product_id          uuid REFERENCES public.catalog_products(id) ON DELETE SET NULL,
    sku                 text NOT NULL,
    quantity            numeric(14,4) NOT NULL,
    -- Null until the transfer is received. Below quantity is a shortfall: it reached neither location
    received_quantity   numeric(14,4),
    shortfall_reason_id uuid REFERENCES public.inventory_adjustment_reasons(id) ON DELETE RESTRICT,
    shortfall_note      text DEFAULT ''::text NOT NULL,
    "position"          integer DEFAULT 0 NOT NULL,
    CONSTRAINT inventory_transfer_lines_transfer_product_key UNIQUE (transfer_id, product_id),
    CONSTRAINT inventory_transfer_lines_quantity_check CHECK (quantity > (0)::numeric),
    CONSTRAINT inventory_transfer_lines_received_check CHECK (received_quantity IS NULL OR (received_quantity >= (0)::numeric AND received_quantity <= quantity))
);
CREATE INDEX idx_inv_transfer_lines_product ON public.inventory_transfer_lines USING btree (product_id) WHERE (product_id IS NOT NULL);
CREATE INDEX idx_inv_transfer_lines_shortfall_reason ON public.inventory_transfer_lines USING btree (shortfall_reason_id) WHERE (shortfall_reason_id IS NOT NULL);

-- Who did what to a transfer and when: an admin, or the integration whose token did it. Both null once that one is deleted
CREATE TABLE public.inventory_transfer_events (
    id             uuid DEFAULT uuidv7() NOT NULL PRIMARY KEY,
    transfer_id    uuid NOT NULL REFERENCES public.inventory_transfers(id) ON DELETE CASCADE,
    action         text NOT NULL,
    admin_id       uuid REFERENCES public.admin_users(id) ON DELETE SET NULL,
    integration_id uuid REFERENCES public.integrations(id) ON DELETE SET NULL,
    created_at     timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inventory_transfer_events_action_check CHECK (action = ANY (ARRAY['created'::text, 'shipped'::text, 'received'::text, 'cancelled'::text]))
);
CREATE INDEX idx_inv_transfer_events_transfer ON public.inventory_transfer_events USING btree (transfer_id, created_at);

-- migrate:down
DROP TABLE public.inventory_transfer_events;
DROP TABLE public.inventory_transfer_lines;
DROP TABLE public.inventory_transfers;
DROP SEQUENCE public.inventory_transfer_number_seq;
