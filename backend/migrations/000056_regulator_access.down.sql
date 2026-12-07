DROP POLICY IF EXISTS organizations_regulator_read ON organizations;
DROP TABLE IF EXISTS regulator_access;
ALTER TABLE organizations DROP CONSTRAINT IF EXISTS organizations_type_check;
ALTER TABLE organizations ADD CONSTRAINT organizations_type_check
  CHECK (type IN ('cooperative', 'washing_station', 'processor', 'exporter', 'transport_company', 'other'));
