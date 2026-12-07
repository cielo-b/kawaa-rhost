-- A regulator is an organization that oversees cooperatives without belonging to them. What it may see is
-- granted per cooperative and per kind of data, when the regulator is registered.
ALTER TABLE organizations DROP CONSTRAINT IF EXISTS organizations_type_check;
ALTER TABLE organizations ADD CONSTRAINT organizations_type_check
  CHECK (type IN ('cooperative', 'washing_station', 'processor', 'exporter', 'transport_company', 'regulator', 'other'));

CREATE TABLE regulator_access (
  regulator_id   uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  cooperative_id uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  scope          text NOT NULL CHECK (scope IN ('purchases_stock', 'farmers_members', 'prices_finance', 'statistics')),
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (regulator_id, cooperative_id, scope),
  CHECK (regulator_id <> cooperative_id)
);
CREATE INDEX regulator_access_cooperative_idx ON regulator_access (cooperative_id);

ALTER TABLE regulator_access ENABLE ROW LEVEL SECURITY;
CREATE POLICY regulator_access_visible ON regulator_access
  USING (app_is_platform_admin() OR regulator_id = app_org_id() OR cooperative_id = app_org_id())
  WITH CHECK (app_is_platform_admin());

-- A regulator can read the organization row of each cooperative it was granted, and nothing else of it.
CREATE POLICY organizations_regulator_read ON organizations FOR SELECT USING (
  EXISTS (SELECT 1 FROM regulator_access a WHERE a.cooperative_id = organizations.id AND a.regulator_id = app_org_id())
);

GRANT SELECT, INSERT, DELETE ON regulator_access TO kawaa_app;
