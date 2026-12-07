DROP INDEX stock_movements_sales_idx;
DELETE FROM stock_movements WHERE kind = 'convert';
ALTER TABLE stock_movements
  DROP CONSTRAINT stock_movements_out_ck,
  DROP CONSTRAINT stock_movements_sign_ck,
  DROP CONSTRAINT stock_movements_kind_ck,
  DROP COLUMN currency, DROP COLUMN unit_price, DROP COLUMN purpose;
ALTER TABLE stock_movements
  ADD CONSTRAINT stock_movements_kind_check CHECK (kind IN ('in', 'out', 'adjust')),
  ADD CONSTRAINT stock_movements_sign_check CHECK ((kind = 'in' AND kg_delta > 0) OR (kind = 'out' AND kg_delta < 0) OR kind = 'adjust'),
  ADD CONSTRAINT stock_movements_dest_check CHECK (kind <> 'out' OR (destination_facility_id IS NOT NULL) <> (destination_other IS NOT NULL));
