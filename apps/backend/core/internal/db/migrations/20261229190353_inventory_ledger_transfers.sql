-- migrate:up
-- A transfer's movements are ledger rows like a manual adjustment's: audit entries for a quantity that already changed
-- on the level, never holds. transfer_shipped lowers the source, transfer_received raises the destination, and
-- transfer_cancelled returns an in-transit shipment to the source
ALTER TABLE public.inventory_reservations
    ADD COLUMN transfer_id uuid REFERENCES public.inventory_transfers(id) ON DELETE RESTRICT;
CREATE INDEX idx_inv_res_transfer ON public.inventory_reservations USING btree (transfer_id) WHERE (transfer_id IS NOT NULL);

ALTER TABLE public.inventory_reservations DROP CONSTRAINT inventory_reservations_reason_check;
ALTER TABLE public.inventory_reservations ADD CONSTRAINT inventory_reservations_reason_check
    CHECK ((reason = ANY (ARRAY['order_placed'::text, 'order_cancelled'::text, 'order_fulfilled'::text, 'manual_adjustment'::text, 'order_returned'::text, 'order_edited'::text, 'order_deducted'::text, 'transfer_shipped'::text, 'transfer_received'::text, 'transfer_cancelled'::text])));
-- A transfer reason always names its transfer, and nothing else does
ALTER TABLE public.inventory_reservations ADD CONSTRAINT inventory_reservations_transfer_check
    CHECK (((reason = ANY (ARRAY['transfer_shipped'::text, 'transfer_received'::text, 'transfer_cancelled'::text])) = (transfer_id IS NOT NULL)));

-- What a product's stock history reads: its manual changes and transfer movements, newest first
CREATE INDEX idx_inv_res_item_history ON public.inventory_reservations USING btree (inventory_item_id, created_at DESC)
    WHERE (reason = ANY (ARRAY['manual_adjustment'::text, 'transfer_shipped'::text, 'transfer_received'::text, 'transfer_cancelled'::text]));

-- migrate:down
DROP INDEX public.idx_inv_res_item_history;
-- The old check can't come back while these rows exist. What goes is the record of transfer movements; the quantities
-- they moved are on the levels and stay
DELETE FROM public.inventory_reservations WHERE transfer_id IS NOT NULL;
ALTER TABLE public.inventory_reservations DROP CONSTRAINT inventory_reservations_transfer_check;
ALTER TABLE public.inventory_reservations DROP CONSTRAINT inventory_reservations_reason_check;
ALTER TABLE public.inventory_reservations ADD CONSTRAINT inventory_reservations_reason_check
    CHECK ((reason = ANY (ARRAY['order_placed'::text, 'order_cancelled'::text, 'order_fulfilled'::text, 'manual_adjustment'::text, 'order_returned'::text, 'order_edited'::text, 'order_deducted'::text])));
DROP INDEX public.idx_inv_res_transfer;
ALTER TABLE public.inventory_reservations DROP COLUMN transfer_id;
