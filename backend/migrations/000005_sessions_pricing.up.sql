-- M3: coffee catalog (types, grades), buying sessions with site status,
-- versioned and approved coffee prices, reference (floor) prices and
-- site-based transport rates.

-- ---------------------------------------------------------------------------
-- Catalog
-- ---------------------------------------------------------------------------
CREATE TABLE coffee_types (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  code            text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,31}$'),
  name            text NOT NULL CHECK (length(trim(name)) > 0),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, code),
  UNIQUE (id, organization_id)
);

-- Coffee changes form along the chain; grades are defined per form.
CREATE TABLE coffee_grades (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  coffee_type_id  uuid NOT NULL,
  coffee_form     text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  code            text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,31}$'),
  name            text NOT NULL CHECK (length(trim(name)) > 0),
  description     text,
  sort_order      int NOT NULL DEFAULT 0,
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, coffee_type_id, coffee_form, code),
  UNIQUE (id, organization_id),
  FOREIGN KEY (coffee_type_id, organization_id) REFERENCES coffee_types (id, organization_id)
);

-- ---------------------------------------------------------------------------
-- Buying sessions
-- ---------------------------------------------------------------------------
CREATE TABLE coffee_sessions (
  id                 uuid PRIMARY KEY,
  organization_id    uuid NOT NULL REFERENCES organizations (id),
  code               text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,31}$'),
  name               text NOT NULL CHECK (length(trim(name)) > 0),
  currency           char(3) NOT NULL,
  starts_on          date NOT NULL,
  ends_on            date NOT NULL,
  status             text NOT NULL DEFAULT 'draft'
                       CHECK (status IN ('draft', 'open', 'closing_pending', 'closed', 'second_payment_settled', 'archived')),
  notes              text,
  reopen_count       int NOT NULL DEFAULT 0,
  opened_at          timestamptz,
  closing_started_at timestamptz,
  closed_at          timestamptz,
  created_by         uuid REFERENCES users (id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, code),
  UNIQUE (id, organization_id),
  CHECK (ends_on >= starts_on)
);

CREATE TABLE session_sites (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  session_id      uuid NOT NULL,
  facility_id     uuid NOT NULL,
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'open', 'closed')),
  opened_at       timestamptz,
  closed_at       timestamptz,
  UNIQUE (session_id, facility_id),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);
-- A site may be open in only one session at a time, so collection always
-- knows which session (and prices) apply.
CREATE UNIQUE INDEX session_sites_one_open_per_facility ON session_sites (facility_id) WHERE status = 'open';

-- Append-only history of session and site transitions (who, when, why).
CREATE TABLE session_events (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  session_id      uuid NOT NULL,
  facility_id     uuid,
  event           text NOT NULL,
  reason          text,
  actor_id        uuid REFERENCES users (id),
  occurred_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id)
);
CREATE INDEX session_events_session_idx ON session_events (session_id, occurred_at);

-- ---------------------------------------------------------------------------
-- Prices
-- ---------------------------------------------------------------------------
-- Regulator reference / floor price (e.g. NAEB) per session and coffee form.
CREATE TABLE reference_prices (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  session_id      uuid NOT NULL,
  coffee_form     text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  price_per_kg    numeric(12, 2) NOT NULL CHECK (price_per_kg > 0),
  source          text NOT NULL,
  effective_from  timestamptz NOT NULL,
  notes           text,
  created_by      uuid REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id)
);
CREATE INDEX reference_prices_lookup_idx ON reference_prices (session_id, coffee_form, effective_from DESC);

-- Every row is one version of the price for a key
-- (session, site, grade, payment terms). The price that applies at time T is
-- the approved version with the latest effective_from <= T. Nothing is edited
-- in place; a change is a new version that must be approved.
CREATE TABLE coffee_prices (
  id                     uuid PRIMARY KEY,
  organization_id        uuid NOT NULL,
  session_id             uuid NOT NULL,
  facility_id            uuid NOT NULL,
  grade_id               uuid NOT NULL,
  payment_terms          text NOT NULL CHECK (payment_terms IN ('paid_now', 'deferred')),
  version                int NOT NULL CHECK (version > 0),
  currency               char(3) NOT NULL,
  price_per_kg           numeric(12, 2) NOT NULL CHECK (price_per_kg > 0),
  deferred_due_days      int CHECK (deferred_due_days BETWEEN 1 AND 730),
  effective_from         timestamptz NOT NULL,
  reference_price_per_kg numeric(12, 2),
  below_reference        boolean NOT NULL DEFAULT false,
  status                 text NOT NULL DEFAULT 'pending_approval'
                           CHECK (status IN ('pending_approval', 'approved', 'rejected', 'withdrawn')),
  notes                  text,
  created_by             uuid REFERENCES users (id),
  created_at             timestamptz NOT NULL DEFAULT now(),
  decided_by             uuid REFERENCES users (id),
  decided_at             timestamptz,
  decision_reason        text,
  UNIQUE (session_id, facility_id, grade_id, payment_terms, version),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (grade_id, organization_id) REFERENCES coffee_grades (id, organization_id),
  CHECK ((payment_terms = 'deferred') = (deferred_due_days IS NOT NULL)),
  -- The approver must not be the person who proposed the price.
  CHECK (decided_by IS NULL OR status = 'withdrawn' OR decided_by IS DISTINCT FROM created_by)
);
CREATE INDEX coffee_prices_lookup_idx ON coffee_prices (session_id, facility_id, grade_id, payment_terms, effective_from DESC)
  WHERE status = 'approved';

-- Transport rates per site (optionally narrowed by zone and vehicle type),
-- versioned and approved like coffee prices.
CREATE TABLE transport_rates (
  id                   uuid PRIMARY KEY,
  organization_id      uuid NOT NULL,
  session_id           uuid NOT NULL,
  facility_id          uuid NOT NULL,
  zone                 text, -- e.g. a village or area within the site; NULL = whole site
  vehicle_type         text CHECK (vehicle_type IN ('foot', 'bicycle', 'motorcycle', 'car', 'pickup', 'truck')),
  coffee_form          text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  version              int NOT NULL CHECK (version > 0),
  currency             char(3) NOT NULL,
  model                text NOT NULL CHECK (model IN ('per_kg', 'per_sack', 'per_trip', 'per_kg_with_min')),
  rate                 numeric(12, 2) NOT NULL CHECK (rate >= 0),
  minimum_per_trip     numeric(12, 2) CHECK (minimum_per_trip >= 0),
  payer                text NOT NULL CHECK (payer IN ('cooperative', 'farmer', 'split')),
  farmer_share_percent numeric(5, 2) CHECK (farmer_share_percent > 0 AND farmer_share_percent < 100),
  effective_from       timestamptz NOT NULL,
  status               text NOT NULL DEFAULT 'pending_approval'
                         CHECK (status IN ('pending_approval', 'approved', 'rejected', 'withdrawn')),
  notes                text,
  created_by           uuid REFERENCES users (id),
  created_at           timestamptz NOT NULL DEFAULT now(),
  decided_by           uuid REFERENCES users (id),
  decided_at           timestamptz,
  decision_reason      text,
  UNIQUE NULLS NOT DISTINCT (session_id, facility_id, zone, vehicle_type, coffee_form, version),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  CHECK ((model = 'per_kg_with_min') = (minimum_per_trip IS NOT NULL)),
  CHECK ((payer = 'split') = (farmer_share_percent IS NOT NULL)),
  CHECK (decided_by IS NULL OR status = 'withdrawn' OR decided_by IS DISTINCT FROM created_by)
);
CREATE INDEX transport_rates_lookup_idx ON transport_rates (session_id, facility_id, coffee_form, effective_from DESC)
  WHERE status = 'approved';

-- ---------------------------------------------------------------------------
-- Row-level security and privileges
-- ---------------------------------------------------------------------------
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['coffee_types', 'coffee_grades', 'coffee_sessions', 'session_sites', 'session_events',
                           'reference_prices', 'coffee_prices', 'transport_rates']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform_admin() OR organization_id = app_org_id())
                    WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id())', t || '_tenant', t);
  END LOOP;
END
$$;

GRANT SELECT, INSERT, UPDATE ON coffee_types, coffee_grades, coffee_sessions, session_sites TO kawaa_app;
GRANT SELECT, INSERT ON session_events, reference_prices TO kawaa_app; -- append-only history
-- Prices: only the status/decision columns may change after creation.
GRANT SELECT, INSERT ON coffee_prices, transport_rates TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason, effective_from) ON coffee_prices, transport_rates TO kawaa_app;

-- New permission for maintaining the grade catalog.
INSERT INTO permissions (code, module, description) VALUES
  ('grade.manage', 'catalog', 'Maintain coffee types and grades');
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'grade.manage' FROM roles r
WHERE r.organization_id IS NULL AND r.code IN ('organization_admin', 'cooperative_admin', 'quality_inspector');
