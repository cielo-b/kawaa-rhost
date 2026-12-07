-- What buyers paid for coffee a station sold.
--
-- A sale is one approved send-out (stock_out_requests, purpose = 'sale'), priced afterwards by a
-- sales manager. The accountant records each payment that arrives against it, so the office can
-- see what a sale came to, what has been paid and what is still owed. A sale may be paid in
-- several parts, by cash, mobile money, bank transfer or cheque.
--
-- Payments are never edited or deleted. A wrong one is voided with a reason, and stops counting;
-- the row and who voided it stay.
--
--   stock.payment.record   record, and void, what a buyer paid
--
-- Seeing the sales with what is paid needs stock.read plus a price permission or this one.
INSERT INTO permissions (code, module, description) VALUES
  ('stock.payment.record', 'stock', 'Record what a buyer paid for coffee a station sold');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('finance_officer',    ARRAY['stock.read', 'stock.price.view', 'stock.payment.record']),
  ('organization_admin', ARRAY['stock.payment.record'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes)
ON CONFLICT DO NOTHING;

CREATE TABLE stock_sale_payments (
  id              uuid PRIMARY KEY, -- made on the phone or page: a retry never records it twice
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  request_id      uuid NOT NULL REFERENCES stock_out_requests (id),
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  method          text NOT NULL CHECK (method IN ('cash', 'mobile_money', 'bank_transfer', 'cheque')),
  reference       text,             -- transaction, cheque or slip number
  note            text,
  received_at     timestamptz NOT NULL DEFAULT now(),
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  voided_at       timestamptz,
  voided_by       uuid REFERENCES users (id),
  void_reason     text,
  CHECK ((voided_at IS NULL) = (voided_by IS NULL) AND (voided_at IS NULL) = (void_reason IS NULL)),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);
CREATE INDEX stock_sale_payments_request_idx ON stock_sale_payments (request_id);
CREATE INDEX stock_sale_payments_facility_idx ON stock_sale_payments (facility_id, received_at DESC);

ALTER TABLE stock_sale_payments ENABLE ROW LEVEL SECURITY;
CREATE POLICY stock_sale_payments_tenant ON stock_sale_payments
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT ON stock_sale_payments TO kawaa_app;
GRANT UPDATE (voided_at, voided_by, void_reason) ON stock_sale_payments TO kawaa_app;
