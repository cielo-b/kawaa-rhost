ALTER TABLE stock_sale_payments DROP CONSTRAINT stock_sale_payments_advance_ck;
DROP INDEX IF EXISTS stock_sale_payments_advance_idx;
DELETE FROM stock_sale_payments WHERE method = 'advance';
ALTER TABLE stock_sale_payments DROP CONSTRAINT stock_sale_payments_method_check;
ALTER TABLE stock_sale_payments ADD CONSTRAINT stock_sale_payments_method_check
  CHECK (method IN ('cash', 'mobile_money', 'bank_transfer', 'cheque'));
ALTER TABLE stock_sale_payments DROP COLUMN advance_id;
DROP TABLE buyer_advance_refunds;
DROP TABLE buyer_advances;
