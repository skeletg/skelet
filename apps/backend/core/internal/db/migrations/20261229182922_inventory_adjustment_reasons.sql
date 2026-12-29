-- migrate:up
-- Why a location's quantity was changed by hand - the merchant's own list, not the ledger's reason column, which stays
-- 'manual_adjustment' for those rows. code is what an integration sends and receives and never changes; name is what an
-- admin reads. Global, like the stock it describes
CREATE TABLE public.inventory_adjustment_reasons (
    id          uuid DEFAULT uuidv7() NOT NULL PRIMARY KEY,
    code        text NOT NULL,
    name        text NOT NULL,
    is_active   boolean DEFAULT true NOT NULL,
    sort_order  integer DEFAULT 0 NOT NULL,
    created_at  timestamp with time zone DEFAULT now() NOT NULL,
    updated_at  timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT inventory_adjustment_reasons_code_key UNIQUE (code),
    CONSTRAINT inventory_adjustment_reasons_code_check CHECK (code ~ '^[a-z0-9_-]+$'),
    CONSTRAINT inventory_adjustment_reasons_name_check CHECK (name <> ''::text)
);

-- What every install starts with. Ordinary rows: an admin can rename, deactivate or delete any of them
INSERT INTO public.inventory_adjustment_reasons (code, name, sort_order) VALUES
    ('received',             'Received from supplier', 10),
    ('returned_to_supplier', 'Returned to supplier',   20),
    ('damaged',              'Damaged',                30),
    ('lost',                 'Lost or stolen',         40),
    ('found',                'Found',                  50),
    ('stock_count',          'Stock count',            60);

-- migrate:down
DROP TABLE public.inventory_adjustment_reasons;
