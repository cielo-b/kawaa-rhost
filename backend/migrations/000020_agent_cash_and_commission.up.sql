-- Agent money: the float the cooperative gives an agent to buy coffee with,
-- the agent's own money when they pre-finance a purchase, and the commission
-- they earn per kilo.
--
-- Three facts the cooperative needs and could not record before:
--
--   1. Cash in hand. The accountant issues a float (cash.float.issue) and the
--      agent spends it on farmers. Spending is already recorded: deliveries and
--      farmer_cash_payments carry cash_source = 'cooperative_float'. So only the
--      issues and returns need rows here; the balance is derived from both
--      sides, and a cash count at the site compares it with the real notes.
--
--   2. The agent's own money. Deliveries and payments with
--      cash_source = 'agent_own' are the agent pre-financing the cooperative.
--      Each one is settled at most once, through an agent_settlement.
--
--   3. Commission. The rate lives on the agent (one rate per kilo, set by an
--      administrator, no second approval), and every delivery the agent records
--      accrues one row with the rate as it was at that moment, so changing the
--      rate never rewrites what has already been earned.
--
-- Settlements pay 1 and 2 together: a statement lists the own-money items and
-- the commission rows it covers, the finance manager approves
-- (cash.reimburse.approve) and the accountant marks it paid (payment.execute).

-- 1. The rate per kilo, on the agent. 0 means no commission.
ALTER TABLE field_agents
  ADD COLUMN commission_per_kg numeric(12, 2) NOT NULL DEFAULT 0 CHECK (commission_per_kg >= 0);

-- 2. Float issued to an agent, and float handed back.
CREATE TABLE agent_cash_floats (
  id               uuid PRIMARY KEY,
  organization_id  uuid NOT NULL,
  agent_id         uuid NOT NULL,
  session_id       uuid NOT NULL,
  facility_id      uuid NOT NULL,          -- the site the cash is for
  kind             text NOT NULL CHECK (kind IN ('issued', 'returned')),
  currency         char(3) NOT NULL,
  amount           numeric(14, 2) NOT NULL CHECK (amount > 0),
  method           text NOT NULL DEFAULT 'cash' CHECK (method IN ('cash', 'mtn_momo', 'airtel_money', 'bank')),
  reference        text,                   -- mobile money transaction id, receipt number
  note             text,
  recorded_by      uuid NOT NULL REFERENCES users (id),
  recorded_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, organization_id),
  FOREIGN KEY (agent_id, organization_id) REFERENCES field_agents (id, organization_id),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);
CREATE INDEX agent_cash_floats_agent_idx ON agent_cash_floats (organization_id, agent_id, session_id);

-- 3. Commission earned on one delivery, at the rate in force when it was recorded.
CREATE TABLE agent_commissions (
  id               uuid PRIMARY KEY,
  organization_id  uuid NOT NULL,
  agent_id         uuid NOT NULL,
  session_id       uuid NOT NULL,
  facility_id      uuid NOT NULL,
  delivery_id      uuid NOT NULL,
  net_kg           numeric(12, 3) NOT NULL CHECK (net_kg > 0),
  rate_per_kg      numeric(12, 2) NOT NULL CHECK (rate_per_kg > 0),
  currency         char(3) NOT NULL,
  amount           numeric(14, 2) NOT NULL CHECK (amount >= 0),
  -- cancelled when its delivery is reversed or voided; it is then never paid.
  status           text NOT NULL DEFAULT 'earned' CHECK (status IN ('earned', 'cancelled')),
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, organization_id),
  UNIQUE (organization_id, delivery_id),   -- one accrual per delivery
  FOREIGN KEY (agent_id, organization_id) REFERENCES field_agents (id, organization_id),
  FOREIGN KEY (delivery_id, organization_id) REFERENCES deliveries (id, organization_id)
);
CREATE INDEX agent_commissions_agent_idx ON agent_commissions (organization_id, agent_id, session_id, status);

-- 4. What the cooperative owes an agent, and whether it has been paid.
CREATE TABLE agent_settlements (
  id                uuid PRIMARY KEY,
  organization_id   uuid NOT NULL,
  agent_id          uuid NOT NULL,
  session_id        uuid NOT NULL,
  currency          char(3) NOT NULL,
  own_money_amount  numeric(14, 2) NOT NULL CHECK (own_money_amount >= 0),
  commission_amount numeric(14, 2) NOT NULL CHECK (commission_amount >= 0),
  total_amount      numeric(14, 2) NOT NULL CHECK (total_amount > 0),
  -- pending_approval -> approved -> paid, or rejected (which frees its items).
  status            text NOT NULL CHECK (status IN ('pending_approval', 'approved', 'rejected', 'paid')),
  note              text,
  created_by        uuid NOT NULL REFERENCES users (id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  decided_by        uuid REFERENCES users (id),
  decided_at        timestamptz,
  decision_reason   text,
  paid_by           uuid REFERENCES users (id),
  paid_at           timestamptz,
  payout_method     text CHECK (payout_method IN ('cash', 'mtn_momo', 'airtel_money', 'bank')),
  payout_reference  text,
  UNIQUE (id, organization_id),
  FOREIGN KEY (agent_id, organization_id) REFERENCES field_agents (id, organization_id),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id)
);
CREATE INDEX agent_settlements_agent_idx ON agent_settlements (organization_id, agent_id, status);

-- What a statement covers. The unique index over the live items is the promise
-- that no delivery, payment or commission is ever paid to the agent twice;
-- rejecting a statement voids its items, which frees them for the next one.
-- (source_id has no foreign key: it is a delivery, a farmer_cash_payment or an
-- agent_commission, told apart by kind.)
CREATE TABLE agent_settlement_items (
  id               uuid PRIMARY KEY,
  organization_id  uuid NOT NULL,
  settlement_id    uuid NOT NULL,
  kind             text NOT NULL CHECK (kind IN ('own_money_delivery', 'own_money_payment', 'commission')),
  source_id        uuid NOT NULL,
  amount           numeric(14, 2) NOT NULL CHECK (amount > 0),
  voided           boolean NOT NULL DEFAULT false, -- its statement was rejected
  UNIQUE (id, organization_id),
  FOREIGN KEY (settlement_id, organization_id) REFERENCES agent_settlements (id, organization_id)
);
CREATE UNIQUE INDEX agent_settlement_items_live_uniq
  ON agent_settlement_items (organization_id, kind, source_id) WHERE NOT voided;
CREATE INDEX agent_settlement_items_settlement_idx ON agent_settlement_items (settlement_id);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['agent_cash_floats', 'agent_commissions', 'agent_settlements', 'agent_settlement_items']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform_admin() OR organization_id = app_org_id())
                    WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id())', t || '_tenant', t);
  END LOOP;
END
$$;

-- Issues, returns and accruals are evidence: insert and read only. A statement
-- moves through its states, and a commission is cancelled with its delivery.
GRANT SELECT, INSERT ON agent_cash_floats, agent_commissions, agent_settlements, agent_settlement_items TO kawaa_app;
GRANT UPDATE (status) ON agent_commissions TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason, paid_by, paid_at, payout_method, payout_reference)
  ON agent_settlements TO kawaa_app;
GRANT UPDATE (voided) ON agent_settlement_items TO kawaa_app;
