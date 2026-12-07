-- Coffee leaving a station waits for approval.
--
-- A storekeeper does not send coffee out or sell it on their own say: they ask, and somebody who
-- holds the stock approver role decides. Until then the kilos are RESERVED (they are still on the
-- books, but cannot be asked for twice). Approving writes the movements to the ledger; rejecting
-- frees the kilos and keeps the reason. The request is kept either way, so it can be explained.
INSERT INTO permissions (code, module, description) VALUES
  ('stock.out.approve', 'stock', 'Approve or reject coffee a storekeeper wants to send out or sell');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'stock_approver', 'Stock Approver',
   'Approves or rejects the coffee a storekeeper wants to send out of a washing station or sell');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('stock_approver',     ARRAY['facility.read', 'stock.read', 'stock.out.approve']),
  ('organization_admin', ARRAY['stock.out.approve'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);

CREATE TABLE stock_out_requests (
  id                      uuid PRIMARY KEY, -- made on the phone; it is the document id of the movements once approved
  organization_id         uuid NOT NULL,
  facility_id             uuid NOT NULL,
  purpose                 text NOT NULL CHECK (purpose IN ('transfer', 'sale')),
  destination_facility_id uuid,
  destination_other       text,             -- a named place, or the buyer of a sale
  reference               text,
  note                    text,
  currency                text,
  transporter_id          uuid,
  carrier_name            text,
  carrier_phone           text,
  carrier_plate           text,
  status                  text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
  requested_by            uuid NOT NULL REFERENCES users (id),
  requested_at            timestamptz NOT NULL DEFAULT now(),
  decided_by              uuid REFERENCES users (id),
  decided_at              timestamptz,
  decision_reason         text,
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (destination_facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id)
);
CREATE INDEX stock_out_requests_facility_idx ON stock_out_requests (facility_id, requested_at DESC);

CREATE TABLE stock_out_request_lines (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  request_id      uuid NOT NULL REFERENCES stock_out_requests (id),
  line_no         int NOT NULL,
  grade_id        uuid,
  coffee_form     text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  kg              numeric(12, 3) NOT NULL CHECK (kg > 0),
  sacks           int NOT NULL CHECK (sacks >= 0),
  unit_price      numeric(14, 2),           -- per kg, on a sale
  UNIQUE (request_id, line_no),
  FOREIGN KEY (grade_id, organization_id) REFERENCES coffee_grades (id, organization_id)
);

ALTER TABLE stock_out_requests      ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_out_request_lines ENABLE ROW LEVEL SECURITY;
CREATE POLICY stock_out_requests_tenant ON stock_out_requests
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY stock_out_request_lines_tenant ON stock_out_request_lines
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

-- A request is decided once; its lines never change.
GRANT SELECT, INSERT ON stock_out_requests TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason) ON stock_out_requests TO kawaa_app;
GRANT SELECT, INSERT ON stock_out_request_lines TO kawaa_app;
