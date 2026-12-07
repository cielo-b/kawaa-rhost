-- Stock at a washing station, kept by a storekeeper.
--
-- Coffee comes in on the loads the receptionist weighs (counted by grade from
-- dispatch_lines, never copied), may be taken in by hand, and goes out to a dry
-- mill, a warehouse or somewhere else. The storekeeper counts what is there, and
-- a count that differs from the books is put right in the books: at once when
-- the difference is no more than the limit the administrator has set, otherwise
-- when somebody else approves it.
--
--   stock_movements   the ledger: coffee taken in by hand, sent out, and the
--                     adjustments a count leads to. Append-only: nothing here
--                     is ever changed or removed, so every kilo can be traced.
--   stock_counts      each counted line, what the books said, the difference
--                     and what became of it
--
-- On hand = kilos received on loads + the ledger. Sacks are known from the
-- first accepted count of a line onwards: loads record sacks only as a total.
INSERT INTO permissions (code, module, description) VALUES
  ('stock.read',             'stock', 'See what coffee a station holds, its movements and counts'),
  ('stock.move',             'stock', 'Take coffee in by hand, and send it out of a station'),
  ('stock.count',            'stock', 'Count the coffee a station holds'),
  ('stock.approve',          'stock', 'Decide a count that differs from the books by more than the allowed amount'),
  ('stock.tolerance.manage', 'stock', 'Set the difference in a count that is accepted without approval');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'station_storekeeper', 'Station Storekeeper',
   'Keeps the coffee stock of a washing station: takes it in, sends it out and counts it');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('station_storekeeper',     ARRAY['facility.read', 'stock.read', 'stock.move', 'stock.count']),
  ('washing_station_manager', ARRAY['stock.read', 'stock.move', 'stock.count', 'stock.approve']),
  ('organization_admin',      ARRAY['stock.read', 'stock.move', 'stock.count', 'stock.approve', 'stock.tolerance.manage']),
  ('auditor',                 ARRAY['stock.read'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);

-- The difference in a count, in kg, accepted without approval. Set by the
-- administrator; 0 means every difference waits to be approved.
ALTER TABLE organizations
  ADD COLUMN stock_free_adjust_kg numeric(12, 3) NOT NULL DEFAULT 5 CHECK (stock_free_adjust_kg >= 0);

CREATE TABLE stock_movements (
  id                      uuid PRIMARY KEY,
  organization_id         uuid NOT NULL,
  facility_id             uuid NOT NULL,
  document_id             uuid NOT NULL, -- one send-out, stock-in or count, with all its lines; made on the phone
  line_no                 int NOT NULL,
  kind                    text NOT NULL CHECK (kind IN ('in', 'out', 'adjust')),
  grade_id                uuid,          -- NULL: not by grade
  coffee_form             text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  kg_delta                numeric(12, 3) NOT NULL,
  sacks_delta             int NOT NULL DEFAULT 0,
  destination_facility_id uuid,          -- where it went, for an out
  destination_other       text,          -- or somewhere that is not a site of the cooperative
  reference               text,
  note                    text,
  count_id                uuid,          -- the count an adjustment came from
  moved_by                uuid NOT NULL REFERENCES users (id),
  moved_at                timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'in' AND kg_delta > 0) OR (kind = 'out' AND kg_delta < 0) OR kind = 'adjust'),
  CHECK (kind <> 'out' OR (destination_facility_id IS NOT NULL) <> (destination_other IS NOT NULL)),
  UNIQUE (document_id, line_no),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (grade_id, organization_id) REFERENCES coffee_grades (id, organization_id),
  FOREIGN KEY (destination_facility_id, organization_id) REFERENCES facilities (id, organization_id)
);
CREATE INDEX stock_movements_facility_idx ON stock_movements (facility_id, moved_at DESC);

CREATE TABLE stock_counts (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  document_id     uuid NOT NULL,         -- the count sheet: sent with an id made on the phone
  grade_id        uuid,
  coffee_form     text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  counted_kg      numeric(12, 3) NOT NULL CHECK (counted_kg >= 0),
  counted_sacks   int NOT NULL CHECK (counted_sacks >= 0),
  book_kg         numeric(12, 3) NOT NULL, -- what the books said at the time
  book_sacks      int NOT NULL,
  diff_kg         numeric(12, 3) NOT NULL, -- counted - book
  diff_sacks      int NOT NULL,
  allowed_kg      numeric(12, 3) NOT NULL, -- the limit in force, so it can be explained later
  status          text NOT NULL CHECK (status IN ('accepted', 'pending', 'rejected')),
  note            text,
  counted_by      uuid NOT NULL REFERENCES users (id),
  counted_at      timestamptz NOT NULL DEFAULT now(),
  decided_by      uuid REFERENCES users (id),
  decided_at      timestamptz,
  decision_reason text,
  UNIQUE NULLS NOT DISTINCT (document_id, grade_id, coffee_form),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (grade_id, organization_id) REFERENCES coffee_grades (id, organization_id)
);
CREATE INDEX stock_counts_facility_idx ON stock_counts (facility_id, counted_at DESC);

ALTER TABLE stock_movements ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_counts    ENABLE ROW LEVEL SECURITY;
CREATE POLICY stock_movements_tenant ON stock_movements
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY stock_counts_tenant ON stock_counts
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

-- The ledger is history: it is added to, never changed. A count is decided once.
GRANT SELECT, INSERT ON stock_movements TO kawaa_app;
GRANT SELECT, INSERT ON stock_counts TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason) ON stock_counts TO kawaa_app;
