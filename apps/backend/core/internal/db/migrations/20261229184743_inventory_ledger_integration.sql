-- migrate:up
-- Who wrote a ledger row when it was not a signed-in admin: the integration whose token made the change. Until now such
-- a row recorded nobody. Null once that integration is deleted, like admin_id
ALTER TABLE public.inventory_reservations
    ADD COLUMN integration_id uuid REFERENCES public.integrations(id) ON DELETE SET NULL;
CREATE INDEX idx_inv_res_integration ON public.inventory_reservations USING btree (integration_id)
    WHERE (integration_id IS NOT NULL);

-- migrate:down
DROP INDEX public.idx_inv_res_integration;
ALTER TABLE public.inventory_reservations DROP COLUMN integration_id;
