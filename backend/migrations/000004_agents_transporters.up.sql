-- Field agent and transporter profiles with site assignment history.
-- Assignments drive site access: assigning grants the field_agent / transporter
-- role at that facility, ending the assignment removes it.

-- Per-organization counters for human-readable codes (A0001, T0001, ...).
CREATE TABLE code_counters (
  organization_id uuid NOT NULL REFERENCES organizations (id),
  kind            text NOT NULL,
  last_value      bigint NOT NULL,
  PRIMARY KEY (organization_id, kind)
);

CREATE TABLE field_agents (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  member_id       uuid NOT NULL,
  agent_code      text NOT NULL,
  employment_type text NOT NULL DEFAULT 'commissioned' CHECK (employment_type IN ('employee', 'commissioned', 'volunteer')),
  payout_method   text NOT NULL DEFAULT 'cash' CHECK (payout_method IN ('cash', 'mtn_momo', 'airtel_money', 'bank')),
  payout_account  text,
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  notes           text,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, member_id),
  UNIQUE (organization_id, agent_code),
  UNIQUE (id, organization_id),
  FOREIGN KEY (member_id, organization_id) REFERENCES organization_members (id, organization_id)
);

CREATE TABLE agent_assignments (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  agent_id        uuid NOT NULL,
  facility_id     uuid NOT NULL,
  started_at      timestamptz NOT NULL DEFAULT now(),
  ended_at        timestamptz,
  assigned_by     uuid REFERENCES users (id),
  ended_by        uuid REFERENCES users (id),
  FOREIGN KEY (agent_id, organization_id) REFERENCES field_agents (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE UNIQUE INDEX agent_assignments_active_uniq ON agent_assignments (agent_id, facility_id) WHERE ended_at IS NULL;
CREATE INDEX agent_assignments_facility_idx ON agent_assignments (facility_id) WHERE ended_at IS NULL;

CREATE TABLE transporters (
  id                    uuid PRIMARY KEY,
  organization_id       uuid NOT NULL REFERENCES organizations (id),
  transporter_code      text NOT NULL,
  kind                  text NOT NULL DEFAULT 'individual' CHECK (kind IN ('individual', 'company')),
  name                  text NOT NULL CHECK (length(trim(name)) > 0),
  contact_person        text,
  phone                 text CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
  national_id_encrypted text,
  national_id_index     text,
  national_id_last4     text,
  vehicle_type          text NOT NULL DEFAULT 'foot' CHECK (vehicle_type IN ('foot', 'bicycle', 'motorcycle', 'car', 'pickup', 'truck')),
  plate_number          text,
  member_id             uuid, -- set when the transporter can log in to the app
  payout_method         text NOT NULL DEFAULT 'cash' CHECK (payout_method IN ('cash', 'mtn_momo', 'airtel_money', 'bank')),
  payout_account        text,
  status                text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  notes                 text,
  created_by            uuid REFERENCES users (id),
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, transporter_code),
  UNIQUE (id, organization_id),
  FOREIGN KEY (member_id, organization_id) REFERENCES organization_members (id, organization_id),
  CHECK ((national_id_encrypted IS NULL) = (national_id_index IS NULL))
);
CREATE UNIQUE INDEX transporters_national_id_uniq ON transporters (organization_id, national_id_index)
  WHERE national_id_index IS NOT NULL;
CREATE UNIQUE INDEX transporters_member_uniq ON transporters (organization_id, member_id)
  WHERE member_id IS NOT NULL;

CREATE TABLE transporter_assignments (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  transporter_id  uuid NOT NULL,
  facility_id     uuid NOT NULL,
  started_at      timestamptz NOT NULL DEFAULT now(),
  ended_at        timestamptz,
  assigned_by     uuid REFERENCES users (id),
  ended_by        uuid REFERENCES users (id),
  FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE UNIQUE INDEX transporter_assignments_active_uniq ON transporter_assignments (transporter_id, facility_id) WHERE ended_at IS NULL;
CREATE INDEX transporter_assignments_facility_idx ON transporter_assignments (facility_id) WHERE ended_at IS NULL;

-- Row-level security
ALTER TABLE code_counters ENABLE ROW LEVEL SECURITY;
CREATE POLICY code_counters_tenant ON code_counters
  USING (organization_id = app_org_id()) WITH CHECK (organization_id = app_org_id());

ALTER TABLE field_agents ENABLE ROW LEVEL SECURITY;
CREATE POLICY field_agents_tenant ON field_agents
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE agent_assignments ENABLE ROW LEVEL SECURITY;
CREATE POLICY agent_assignments_tenant ON agent_assignments
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE transporters ENABLE ROW LEVEL SECURITY;
CREATE POLICY transporters_tenant ON transporters
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE transporter_assignments ENABLE ROW LEVEL SECURITY;
CREATE POLICY transporter_assignments_tenant ON transporter_assignments
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, UPDATE ON code_counters TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON field_agents TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON agent_assignments TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON transporters TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON transporter_assignments TO kawaa_app;

-- New permissions. System roles were filled when they were seeded, so new
-- permissions must be granted to them explicitly here.
INSERT INTO permissions (code, module, description) VALUES
  ('transporter.read',   'transport', 'View transporters'),
  ('transporter.manage', 'transport', 'Register transporters and assign them to sites');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('organization_admin',      ARRAY['transporter.read', 'transporter.manage']),
  ('cooperative_admin',       ARRAY['transporter.read', 'transporter.manage']),
  ('collection_site_manager', ARRAY['transporter.read']),
  ('field_agent',             ARRAY['transporter.read']),
  ('finance_officer',         ARRAY['transporter.read']),
  ('auditor',                 ARRAY['transporter.read'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);
