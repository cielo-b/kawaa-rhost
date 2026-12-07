-- Partial farmer payments: a delivery can be paid in several parts (e.g. 10,000
-- today, the rest next week). The service keeps the parts of one delivery from
-- adding up to more than its total (deliveries are locked while a payment is
-- recorded), so the "paid at most once" unique key is replaced by an index.

ALTER TABLE farmer_cash_payment_items DROP CONSTRAINT farmer_cash_payment_items_delivery_id_key;
CREATE INDEX farmer_cash_payment_items_delivery_idx ON farmer_cash_payment_items (delivery_id);

-- A part is never zero: deliveries the money did not reach get no item.
ALTER TABLE farmer_cash_payment_items DROP CONSTRAINT farmer_cash_payment_items_amount_check;
ALTER TABLE farmer_cash_payment_items ADD CONSTRAINT farmer_cash_payment_items_amount_check CHECK (amount > 0);
