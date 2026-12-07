REVOKE UPDATE (payment_due_on) ON stock_out_requests FROM kawaa_app;
ALTER TABLE stock_out_requests DROP COLUMN payment_due_on;
