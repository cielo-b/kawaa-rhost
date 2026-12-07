-- Dropping these only makes reads slower.
DROP INDEX IF EXISTS stock_movements_org_idx;
DROP INDEX IF EXISTS stock_out_requests_org_idx;
DROP INDEX IF EXISTS stock_out_request_lines_request_idx;
DROP INDEX IF EXISTS stock_sale_payments_request_idx;
DROP INDEX IF EXISTS stock_counts_org_idx;
DROP INDEX IF EXISTS buyer_advances_org_idx;
DROP INDEX IF EXISTS labour_attendance_org_idx;
DROP INDEX IF EXISTS labour_payments_org_idx;
DROP INDEX IF EXISTS ledger_lines_org_idx;
DROP INDEX IF EXISTS weight_variances_org_idx;
DROP INDEX IF EXISTS coffee_prices_org_idx;
DROP INDEX IF EXISTS farmer_payment_runs_org_idx;
