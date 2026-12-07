-- The agent pays the transporter.
--
-- A trip's fee is already worked out when the coffee is handed over at the site
-- (transport_fees, with the farmer's and the cooperative's shares). What was
-- missing is the payment itself: in the field it is the agent who hands over
-- the cash, usually out of the float the cooperative gave them. So a payment
-- records whose money it was, exactly as a farmer payment does, and the agent's
-- cash in hand is reduced by it (see modules/agents/cash.go).
--
-- A payment is a lump against what the transporter is owed, not a line per
-- trip: an agent pays "for today's loads", and splitting that across trips
-- afterwards is the office's reconciliation, not the agent's arithmetic.

CREATE TABLE transporter_payments (
  id                 uuid PRIMARY KEY, -- client_transaction_id from the phone
  organization_id    uuid NOT NULL,
  transporter_id     uuid NOT NULL,
  session_id         uuid NOT NULL,
  facility_id        uuid NOT NULL,     -- the site whose loads this pays for
  paid_by_member_id  uuid NOT NULL,
  device_id          uuid,
  cash_source        text NOT NULL CHECK (cash_source IN ('cooperative_float', 'agent_own')),
  currency           char(3) NOT NULL,
  amount             numeric(14, 2) NOT NULL CHECK (amount > 0),
  note               text,
  paid_at            timestamptz NOT NULL,                 -- device time
  server_received_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, organization_id),
  FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (paid_by_member_id, organization_id) REFERENCES organization_members (id, organization_id),
  FOREIGN KEY (device_id, organization_id) REFERENCES devices (id, organization_id)
);
CREATE INDEX transporter_payments_transporter_idx
  ON transporter_payments (organization_id, transporter_id, session_id);
CREATE INDEX transporter_payments_payer_idx
  ON transporter_payments (organization_id, paid_by_member_id, session_id);

ALTER TABLE transporter_payments ENABLE ROW LEVEL SECURITY;
CREATE POLICY transporter_payments_tenant ON transporter_payments
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

-- Payments are evidence: insert and read only.
GRANT SELECT, INSERT ON transporter_payments TO kawaa_app;

-- An agent who paid a transporter out of their own pocket is owed it back, so
-- a settlement can cover one.
ALTER TABLE agent_settlement_items DROP CONSTRAINT agent_settlement_items_kind_check;
ALTER TABLE agent_settlement_items ADD CONSTRAINT agent_settlement_items_kind_check
  CHECK (kind IN ('own_money_delivery', 'own_money_payment', 'own_money_transporter_payment', 'commission'));
