-- Daily workers at a washing station.
--
-- When coffee arrives, a station hires casual labour by the day (offloading,
-- sorting, pulping, drying beds, bagging) and pays them the same day. Without a
-- record the same person is paid twice, someone is paid who did not work, and
-- the cooperative cannot say what a kilo cost to handle.
--
--   labour_workers     the register of people a station calls on
--   labour_attendance  one row per worker per day, with the rate that day
--   labour_payments    what was handed over (cash or mobile money), covering
--                      one or more attendance rows
--   labour_day_closures  a manager has reviewed a day and locked it
--
-- The clerk at the gate takes attendance and pays; only a manager closes or
-- reopens a day and changes a rate, so the person holding the cash cannot
-- rewrite the sheet.
INSERT INTO permissions (code, module, description) VALUES
  ('labour.read',              'labour', 'See a station''s daily workers, attendance, what is owed and the labour cost'),
  ('labour.worker.manage',     'labour', 'Add daily workers to a station and edit their details'),
  ('labour.attendance.record', 'labour', 'Record who worked at a station on a day'),
  ('labour.pay',               'labour', 'Pay daily workers what they are owed'),
  ('labour.rate.set',          'labour', 'Change a daily worker''s rate, or the rate for one day'),
  ('labour.close',             'labour', 'Close a day''s attendance, and reopen it');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'station_labour_clerk', 'Station Labour Clerk',
   'Takes attendance of the daily workers at a washing station and pays them');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('station_labour_clerk',    ARRAY['facility.read', 'labour.read', 'labour.worker.manage', 'labour.attendance.record', 'labour.pay']),
  ('washing_station_manager', ARRAY['labour.read', 'labour.worker.manage', 'labour.attendance.record', 'labour.pay',
                                    'labour.rate.set', 'labour.close']),
  ('organization_admin',      ARRAY['labour.read', 'labour.worker.manage', 'labour.attendance.record', 'labour.pay',
                                    'labour.rate.set', 'labour.close']),
  ('auditor',                 ARRAY['labour.read'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);

-- ---------------------------------------------------------------------------
-- The register
-- ---------------------------------------------------------------------------
CREATE TABLE labour_workers (
  id              uuid PRIMARY KEY, -- made on the phone, so a retried add is the same worker
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  full_name       text NOT NULL CHECK (length(trim(full_name)) > 0),
  phone           text,
  task            text,             -- what they usually do: sorting, offloading...
  daily_rate      numeric(12, 2) NOT NULL CHECK (daily_rate >= 0),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_by      uuid NOT NULL REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  UNIQUE (id, organization_id)
);
CREATE INDEX labour_workers_facility_idx ON labour_workers (facility_id, status);

-- ---------------------------------------------------------------------------
-- What was handed over. Made before the attendance rows that point at it.
-- ---------------------------------------------------------------------------
CREATE TABLE labour_payments (
  id              uuid PRIMARY KEY, -- made on the phone: a retry never pays twice
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  worker_id       uuid NOT NULL,
  amount          numeric(12, 2) NOT NULL CHECK (amount > 0),
  method          text NOT NULL CHECK (method IN ('cash', 'mobile_money')),
  reference       text,             -- the mobile money transaction, when there is one
  paid_by         uuid NOT NULL REFERENCES users (id),
  paid_at         timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (worker_id, organization_id) REFERENCES labour_workers (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  UNIQUE (id, organization_id)
);
CREATE INDEX labour_payments_worker_idx ON labour_payments (worker_id, paid_at DESC);

CREATE TABLE labour_attendance (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  worker_id       uuid NOT NULL,
  work_date       date NOT NULL,
  day_part        text NOT NULL CHECK (day_part IN ('full', 'half')),
  task            text,
  rate            numeric(12, 2) NOT NULL CHECK (rate >= 0), -- the full-day rate that day
  amount          numeric(12, 2) NOT NULL CHECK (amount >= 0), -- what the day earned: the rate, or half of it
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  payment_id      uuid,             -- set once paid; a paid day is never edited
  FOREIGN KEY (worker_id, organization_id) REFERENCES labour_workers (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (payment_id, organization_id) REFERENCES labour_payments (id, organization_id),
  UNIQUE (worker_id, work_date)
);
CREATE INDEX labour_attendance_day_idx ON labour_attendance (facility_id, work_date);
CREATE INDEX labour_attendance_unpaid_idx ON labour_attendance (worker_id) WHERE payment_id IS NULL;

CREATE TABLE labour_day_closures (
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  work_date       date NOT NULL,
  closed_by       uuid NOT NULL REFERENCES users (id),
  closed_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (facility_id, work_date),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);

ALTER TABLE labour_workers      ENABLE ROW LEVEL SECURITY;
ALTER TABLE labour_attendance   ENABLE ROW LEVEL SECURITY;
ALTER TABLE labour_payments     ENABLE ROW LEVEL SECURITY;
ALTER TABLE labour_day_closures ENABLE ROW LEVEL SECURITY;
CREATE POLICY labour_workers_tenant ON labour_workers
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY labour_attendance_tenant ON labour_attendance
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY labour_payments_tenant ON labour_payments
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY labour_day_closures_tenant ON labour_day_closures
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, UPDATE ON labour_workers TO kawaa_app;
-- A day that was marked by mistake is taken back, until it is paid.
GRANT SELECT, INSERT, UPDATE, DELETE ON labour_attendance TO kawaa_app;
-- What was paid is history: it is never changed or removed.
GRANT SELECT, INSERT ON labour_payments TO kawaa_app;
GRANT SELECT, INSERT, DELETE ON labour_day_closures TO kawaa_app;
