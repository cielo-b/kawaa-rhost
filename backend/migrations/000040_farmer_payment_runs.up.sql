-- The cooperative paying its farmers.
--
-- A payment run pays many farmers in one go. It is drawn up by the accountant (payment.create),
-- approved by somebody else (payment.approve, or second_payment.approve for a second payment) and
-- then paid out (payment.execute), the same four-eyes steps as an agent's statement.
--
--   owed     pays what the cooperative owes each farmer for coffee it has bought and not yet paid for:
--            the deferred deliveries, and any the agent has not paid in cash. It never pays more than is
--            still owed on a delivery, whoever else has paid some of it.
--   second   a top-up on coffee already bought, worked out as kilos x a rate per kg for each grade the
--            accountant gives. It is a new debt to the farmers, booked when the run is approved and
--            cleared when it is paid. A delivery line can be in only one live second payment, so the
--            same coffee is never topped up twice.
--
-- Drawing a run up reserves what it covers; rejecting or cancelling frees it again. Nothing is deleted.
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('organization_admin', ARRAY['payment.create', 'payment.approve', 'payment.execute', 'second_payment.approve'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes)
ON CONFLICT DO NOTHING;

CREATE TABLE farmer_payment_runs (
  id              uuid PRIMARY KEY, -- made on the page: a retry never draws up two runs
  organization_id uuid NOT NULL REFERENCES organizations (id),
  kind            text NOT NULL CHECK (kind IN ('owed', 'second')),
  session_id      uuid,
  facility_id     uuid,
  note            text,
  params          jsonb NOT NULL DEFAULT '{}', -- the filters and rates it was drawn up with
  currency        char(3) NOT NULL,
  total_amount    numeric(16, 2) NOT NULL CHECK (total_amount > 0),
  status          text NOT NULL DEFAULT 'pending_approval'
                  CHECK (status IN ('pending_approval', 'approved', 'rejected', 'paid', 'cancelled')),
  created_by      uuid NOT NULL REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  decided_by      uuid REFERENCES users (id),
  decided_at      timestamptz,
  decision_reason text,
  paid_by         uuid REFERENCES users (id),
  paid_at         timestamptz,
  pay_method      text CHECK (pay_method IN ('cash', 'mobile_money', 'bank_transfer')),
  pay_reference   text,
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  UNIQUE (id, organization_id),
  CHECK (kind <> 'second' OR session_id IS NOT NULL)
);
CREATE INDEX farmer_payment_runs_status_idx ON farmer_payment_runs (organization_id, status, created_at DESC);

CREATE TABLE farmer_payment_run_lines (
  run_id          uuid NOT NULL,
  organization_id uuid NOT NULL,
  farmer_id       uuid NOT NULL,
  kg              numeric(14, 3),   -- the kilos a second payment was worked out on
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  PRIMARY KEY (run_id, farmer_id),
  FOREIGN KEY (run_id, organization_id) REFERENCES farmer_payment_runs (id, organization_id),
  FOREIGN KEY (farmer_id, organization_id) REFERENCES farmers (id, organization_id)
);
CREATE INDEX farmer_payment_run_lines_farmer_idx ON farmer_payment_run_lines (farmer_id);

-- What an owed run paid, delivery by delivery, so an agent can never pay again what the cooperative paid.
CREATE TABLE farmer_payment_items (
  run_id          uuid NOT NULL,
  organization_id uuid NOT NULL,
  farmer_id       uuid NOT NULL,
  delivery_id     uuid NOT NULL,
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  PRIMARY KEY (run_id, delivery_id),
  FOREIGN KEY (run_id, organization_id) REFERENCES farmer_payment_runs (id, organization_id),
  FOREIGN KEY (delivery_id, organization_id) REFERENCES deliveries (id, organization_id)
);
CREATE INDEX farmer_payment_items_delivery_idx ON farmer_payment_items (delivery_id);

-- The delivery lines a second payment covers. Live ones are unique, so no coffee is topped up twice.
CREATE TABLE farmer_second_items (
  run_id          uuid NOT NULL,
  organization_id uuid NOT NULL,
  delivery_id     uuid NOT NULL,
  line_no         int NOT NULL,
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  voided          boolean NOT NULL DEFAULT false,
  PRIMARY KEY (run_id, delivery_id, line_no),
  FOREIGN KEY (run_id, organization_id) REFERENCES farmer_payment_runs (id, organization_id),
  FOREIGN KEY (delivery_id, line_no) REFERENCES delivery_lines (delivery_id, line_no)
);
CREATE UNIQUE INDEX farmer_second_items_live_uq ON farmer_second_items (delivery_id, line_no) WHERE NOT voided;

ALTER TABLE farmer_payment_runs      ENABLE ROW LEVEL SECURITY;
ALTER TABLE farmer_payment_run_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE farmer_payment_items     ENABLE ROW LEVEL SECURITY;
ALTER TABLE farmer_second_items      ENABLE ROW LEVEL SECURITY;
CREATE POLICY farmer_payment_runs_tenant ON farmer_payment_runs
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY farmer_payment_run_lines_tenant ON farmer_payment_run_lines
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY farmer_payment_items_tenant ON farmer_payment_items
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY farmer_second_items_tenant ON farmer_second_items
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT ON farmer_payment_runs, farmer_payment_run_lines, farmer_payment_items, farmer_second_items TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason, paid_by, paid_at, pay_method, pay_reference) ON farmer_payment_runs TO kawaa_app;
GRANT UPDATE (voided) ON farmer_second_items TO kawaa_app;
