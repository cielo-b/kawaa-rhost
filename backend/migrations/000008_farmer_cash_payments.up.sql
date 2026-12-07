-- Cash an agent pays a farmer after the delivery ("collected today, paid tomorrow").
-- One payment settles one or more paid_now deliveries of the same farmer that
-- were not paid in cash at the scale. A delivery can be settled only once.
-- This is the field-cash part of farmer payments; payment batches, approvals
-- and the ledger come with M5 (finance).

CREATE TABLE farmer_cash_payments (
  id                 uuid PRIMARY KEY, -- client_transaction_id from the phone
  organization_id    uuid NOT NULL,
  farmer_id          uuid NOT NULL,
  facility_id        uuid NOT NULL,
  paid_by_member_id  uuid NOT NULL,
  device_id          uuid,
  cash_source        text NOT NULL CHECK (cash_source IN ('cooperative_float', 'agent_own')),
  currency           char(3) NOT NULL,
  amount             numeric(14, 2) NOT NULL CHECK (amount > 0), -- server total of the settled deliveries
  device_amount      numeric(14, 2),                            -- what the phone showed
  paid_at            timestamptz NOT NULL,                       -- device time of the payment
  server_received_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, organization_id),
  FOREIGN KEY (farmer_id, organization_id) REFERENCES farmers (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (paid_by_member_id, organization_id) REFERENCES organization_members (id, organization_id),
  FOREIGN KEY (device_id, organization_id) REFERENCES devices (id, organization_id)
);
CREATE INDEX farmer_cash_payments_farmer_idx ON farmer_cash_payments (organization_id, farmer_id);

CREATE TABLE farmer_cash_payment_items (
  payment_id      uuid NOT NULL,
  organization_id uuid NOT NULL,
  delivery_id     uuid NOT NULL UNIQUE, -- a delivery is paid at most once
  amount          numeric(14, 2) NOT NULL CHECK (amount >= 0),
  PRIMARY KEY (payment_id, delivery_id),
  FOREIGN KEY (payment_id, organization_id) REFERENCES farmer_cash_payments (id, organization_id),
  FOREIGN KEY (delivery_id, organization_id) REFERENCES deliveries (id, organization_id)
);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['farmer_cash_payments', 'farmer_cash_payment_items']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform_admin() OR organization_id = app_org_id())
                    WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id())', t || '_tenant', t);
  END LOOP;
END
$$;

-- Payments are evidence: insert and read only.
GRANT SELECT, INSERT ON farmer_cash_payments, farmer_cash_payment_items TO kawaa_app;
