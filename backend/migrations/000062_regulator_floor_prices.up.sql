-- A regulator may keep its own minimum price per kilo, and is warned when a cooperative it oversees
-- buys below it. Nothing is enforced on the cooperative, which neither reads these rows nor is held
-- up by them. Whether a regulator may set one is switched on by the platform administrator.
ALTER TABLE organizations ADD COLUMN can_set_prices boolean NOT NULL DEFAULT false;

CREATE TABLE regulator_prices (
  id             uuid PRIMARY KEY,
  regulator_id   uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  coffee_form    text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  price_per_kg   numeric(12, 2) NOT NULL CHECK (price_per_kg > 0),
  currency       char(3) NOT NULL,
  effective_from timestamptz NOT NULL,
  notes          text,
  created_by     uuid REFERENCES users (id),
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX regulator_prices_lookup_idx ON regulator_prices (regulator_id, coffee_form, effective_from DESC);

ALTER TABLE regulator_prices ENABLE ROW LEVEL SECURITY;
CREATE POLICY regulator_prices_own ON regulator_prices
  USING (app_is_platform_admin() OR regulator_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR regulator_id = app_org_id());
GRANT SELECT, INSERT ON regulator_prices TO kawaa_app; -- append-only history

INSERT INTO permissions (code, module, description, audience) VALUES
  ('oversight.minimum_price.manage', 'oversight', 'Set the regulator''s minimum coffee price', 'regulator');
INSERT INTO role_permissions (role_id, permission_code)
SELECT id, 'oversight.minimum_price.manage' FROM roles WHERE organization_id IS NULL AND code = 'regulator_admin';
