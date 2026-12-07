-- Fails if a delivery was paid in several parts; those must be resolved first.
ALTER TABLE farmer_cash_payment_items DROP CONSTRAINT farmer_cash_payment_items_amount_check;
ALTER TABLE farmer_cash_payment_items ADD CONSTRAINT farmer_cash_payment_items_amount_check CHECK (amount >= 0);
DROP INDEX IF EXISTS farmer_cash_payment_items_delivery_idx;
ALTER TABLE farmer_cash_payment_items ADD CONSTRAINT farmer_cash_payment_items_delivery_id_key UNIQUE (delivery_id);
