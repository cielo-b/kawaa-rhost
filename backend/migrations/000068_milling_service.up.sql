-- A dry mill screens other people's coffee for a fee. Their coffee never belongs to the cooperative,
-- so it is kept here, apart from its own stock: it can be neither sold nor counted as its own.
CREATE TABLE milling_fees (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  price_per_kg    numeric(12, 2) NOT NULL CHECK (price_per_kg > 0), -- per kilo of parchment received
  currency        char(3) NOT NULL,
  effective_from  timestamptz NOT NULL,
  notes           text,
  created_by      uuid NOT NULL REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX milling_fees_org_idx ON milling_fees (organization_id, effective_from DESC);

CREATE TABLE milling_clients (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  name            text NOT NULL CHECK (length(btrim(name)) > 0),
  name_key        text NOT NULL,
  contact         text,
  created_by      uuid NOT NULL REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, name_key),
  UNIQUE (id, organization_id)
);

-- One visit: what a client brought, what it was screened into, and when they took it away.
CREATE TABLE milling_lots (
  id              uuid PRIMARY KEY, -- made on the phone or page: a retry never receives twice
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  client_id       uuid NOT NULL,
  number          text NOT NULL,
  received_kg     numeric(12, 3) NOT NULL CHECK (received_kg > 0),
  received_sacks  int NOT NULL CHECK (received_sacks >= 0),
  fee_per_kg      numeric(12, 2) NOT NULL, -- the fee in force when it came in
  currency        char(3) NOT NULL,
  amount          numeric(14, 2) NOT NULL CHECK (amount >= 0),
  note            text,
  received_by     uuid NOT NULL REFERENCES users (id),
  received_at     timestamptz NOT NULL DEFAULT now(),
  screened_kg     numeric(12, 3),
  screened_by     uuid REFERENCES users (id),
  screened_at     timestamptz,
  released_by     uuid REFERENCES users (id),
  released_at     timestamptz,
  collected_by    text,
  on_credit       boolean NOT NULL DEFAULT false, -- let go before it was paid for
  UNIQUE (organization_id, number),
  UNIQUE (id, organization_id),
  CHECK (released_at IS NULL OR screened_at IS NOT NULL),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (client_id, organization_id) REFERENCES milling_clients (id, organization_id)
);
CREATE INDEX milling_lots_org_idx ON milling_lots (organization_id, facility_id, received_at DESC);

CREATE TABLE milling_outputs (
  lot_id          uuid NOT NULL,
  organization_id uuid NOT NULL,
  screen_id       uuid NOT NULL,
  kg              numeric(12, 3) NOT NULL CHECK (kg > 0),
  sacks           int NOT NULL CHECK (sacks >= 0),
  PRIMARY KEY (lot_id, screen_id),
  FOREIGN KEY (lot_id, organization_id) REFERENCES milling_lots (id, organization_id),
  FOREIGN KEY (screen_id, organization_id) REFERENCES coffee_grades (id, organization_id)
);

CREATE TABLE milling_payments (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  lot_id          uuid NOT NULL,
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  method          text NOT NULL CHECK (method IN ('cash', 'mobile_money', 'bank_transfer', 'cheque')),
  reference       text,
  received_by     uuid NOT NULL REFERENCES users (id),
  received_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (lot_id, organization_id) REFERENCES milling_lots (id, organization_id)
);
CREATE INDEX milling_payments_lot_idx ON milling_payments (lot_id);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['milling_fees', 'milling_clients', 'milling_lots', 'milling_outputs', 'milling_payments'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform_admin() OR organization_id = app_org_id())
                     WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id())', t || '_tenant', t);
    EXECUTE format('GRANT SELECT, INSERT ON %I TO kawaa_app', t);
  END LOOP;
END $$;
GRANT UPDATE (screened_kg, screened_by, screened_at, released_by, released_at, collected_by, on_credit) ON milling_lots TO kawaa_app;

-- Whoever sets the fee, takes the money or approves a release on credit needs to see the dry mill.
INSERT INTO role_permissions (role_id, permission_code)
SELECT DISTINCT rp.role_id, 'drymill.read' FROM role_permissions rp
 WHERE rp.permission_code IN ('pricing.create', 'stock.payment.record', 'stock.out.approve')
ON CONFLICT DO NOTHING;
