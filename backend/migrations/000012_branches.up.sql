-- Branches: the level between an organization and its facilities.
--
-- An organization is the tenant (ADR 0001) and a facility is one place. There
-- was nothing in between, so a cooperative running several branches could not
-- say which sites feed which washing station, and every report was either the
-- whole organization or a single place.
--
-- A branch is a washing station together with everything that feeds and serves
-- it. KOPAKAMA, for example:
--
--   KOPAKAMA (organization)
--   ├── Mushubati (branch) → its washing station, its warehouse, its sites
--   ├── Kabutare  (branch) → its washing station, its warehouse, its sites
--   └── a dry mill and the warehouse for processed coffee, at organization level
--
-- So the link goes on facilities and is allowed for every facility type, not
-- only collection sites. NULL is a real answer rather than a gap: it means the
-- facility serves the whole organization, which is where the dry mill belongs
-- because every branch sends its parchment to the same mill. It is also what
-- every facility created before this becomes.
--
-- This changes no tenant boundary. Everything stays scoped by organization_id
-- under the same row-level security, so ADR 0001 still holds. See ADR 0002.

CREATE TABLE branches (
  id                  uuid PRIMARY KEY,
  organization_id     uuid NOT NULL REFERENCES organizations (id),
  code                text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,31}$'),
  name                text NOT NULL CHECK (length(trim(name)) > 0),
  -- Registration with the cooperatives agency or NAEB, when the branch has one.
  registration_number text CHECK (registration_number IS NULL OR length(trim(registration_number)) > 0),
  -- Where it is, in the same administrative units as organizations and farmers.
  district            text,
  sector              text,
  cell                text,
  contact_name        text,
  contact_phone       text CHECK (contact_phone ~ '^\+[1-9][0-9]{7,14}$'),
  contact_email       text,
  status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  notes               text,
  created_by          uuid REFERENCES users (id),
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, code),
  -- Lets facilities reference a branch with a composite key, so a row can never
  -- point at another tenant's branch (ADR 0001, item 5).
  UNIQUE (id, organization_id)
);

ALTER TABLE branches ENABLE ROW LEVEL SECURITY;
CREATE POLICY branches_tenant ON branches
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, UPDATE ON branches TO kawaa_app;

ALTER TABLE facilities ADD COLUMN branch_id uuid;
ALTER TABLE facilities ADD CONSTRAINT facilities_branch_fkey
  FOREIGN KEY (branch_id, organization_id) REFERENCES branches (id, organization_id);
CREATE INDEX facilities_branch_idx ON facilities (organization_id, branch_id);
