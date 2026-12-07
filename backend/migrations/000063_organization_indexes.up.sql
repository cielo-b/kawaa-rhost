-- Reads of one organization's rows from tables that had no index leading with it, so each scanned
-- every organization's rows. It shows most where many are read in turn, as in a regulator's overview.
CREATE INDEX IF NOT EXISTS stock_movements_org_idx ON stock_movements (organization_id, moved_at);
CREATE INDEX IF NOT EXISTS stock_out_requests_org_idx ON stock_out_requests (organization_id, decided_at);
CREATE INDEX IF NOT EXISTS stock_out_request_lines_request_idx ON stock_out_request_lines (request_id);
CREATE INDEX IF NOT EXISTS stock_sale_payments_request_idx ON stock_sale_payments (request_id);
CREATE INDEX IF NOT EXISTS stock_counts_org_idx ON stock_counts (organization_id, counted_at);
CREATE INDEX IF NOT EXISTS buyer_advances_org_idx ON buyer_advances (organization_id, received_at);
CREATE INDEX IF NOT EXISTS labour_attendance_org_idx ON labour_attendance (organization_id, work_date);
CREATE INDEX IF NOT EXISTS labour_payments_org_idx ON labour_payments (organization_id, paid_at);
CREATE INDEX IF NOT EXISTS ledger_lines_org_idx ON ledger_lines (organization_id, account_id);
CREATE INDEX IF NOT EXISTS weight_variances_org_idx ON weight_variances (organization_id);
CREATE INDEX IF NOT EXISTS coffee_prices_org_idx ON coffee_prices (organization_id, session_id);
CREATE INDEX IF NOT EXISTS farmer_payment_runs_org_idx ON farmer_payment_runs (organization_id, session_id);
