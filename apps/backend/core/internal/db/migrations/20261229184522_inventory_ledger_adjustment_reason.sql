-- migrate:up
-- The merchant's reason for a manual change. The ledger's own reason stays 'manual_adjustment' on those rows - this says
-- which kind. RESTRICT is what makes a reason in use undeletable: the reason list reports the refusal as "in use"
ALTER TABLE public.inventory_reservations
    ADD COLUMN adjustment_reason_id uuid REFERENCES public.inventory_adjustment_reasons(id) ON DELETE RESTRICT;
CREATE INDEX idx_inv_res_adjustment_reason ON public.inventory_reservations USING btree (adjustment_reason_id)
    WHERE (adjustment_reason_id IS NOT NULL);

-- migrate:down
DROP INDEX public.idx_inv_res_adjustment_reason;
ALTER TABLE public.inventory_reservations DROP COLUMN adjustment_reason_id;
