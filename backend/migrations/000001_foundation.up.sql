-- M1 foundation: organizations, facilities, identity, RBAC, refresh tokens, audit log.
-- Tenant isolation is enforced twice: by the API (every query is scoped) and by
-- PostgreSQL row-level security (RLS) on every organization-owned table.

-- The restricted application role. Normally created by deploy/postgres/init with a
-- password; created here without one as a fallback so migrations never fail.
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kawaa_app') THEN
    CREATE ROLE kawaa_app LOGIN NOBYPASSRLS;
  END IF;
END
$$;

GRANT USAGE ON SCHEMA public TO kawaa_app;

-- ---------------------------------------------------------------------------
-- Request context. The API sets these with set_config(..., is_local => true)
-- at the start of every transaction, so they never leak between requests.
-- ---------------------------------------------------------------------------
CREATE FUNCTION app_user_id() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('app.user_id', true), '')::uuid $$;

CREATE FUNCTION app_org_id() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('app.org_id', true), '')::uuid $$;

CREATE FUNCTION app_is_platform_admin() RETURNS boolean LANGUAGE sql STABLE AS
$$ SELECT COALESCE(current_setting('app.platform_admin', true), '') = 'on' $$;

-- ---------------------------------------------------------------------------
-- Organizations and facilities
-- ---------------------------------------------------------------------------
CREATE TABLE organizations (
  id               uuid PRIMARY KEY,
  code             text NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{1,31}$'),
  name             text NOT NULL CHECK (length(trim(name)) > 0),
  type             text NOT NULL CHECK (type IN ('cooperative', 'washing_station', 'processor', 'exporter', 'transport_company', 'other')),
  status           text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'closed')),
  country_code     char(2) NOT NULL DEFAULT 'RW',
  timezone         text NOT NULL DEFAULT 'Africa/Kigali',
  default_currency char(3) NOT NULL DEFAULT 'RWF',
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE facilities (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  code            text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,31}$'),
  name            text NOT NULL CHECK (length(trim(name)) > 0),
  type            text NOT NULL CHECK (type IN ('collection_site', 'washing_station', 'dry_mill', 'warehouse', 'office')),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  -- WGS84 coordinates. Plain columns (no PostGIS); both set or both NULL.
  latitude        double precision CHECK (latitude BETWEEN -90 AND 90),
  longitude       double precision CHECK (longitude BETWEEN -180 AND 180),
  admin_area      text,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK ((latitude IS NULL) = (longitude IS NULL)),
  UNIQUE (organization_id, code),
  -- Lets child tables use a composite FK that guarantees same-organization references.
  UNIQUE (id, organization_id)
);

-- ---------------------------------------------------------------------------
-- Identity. Users are global (one person can work for several organizations);
-- everything they can do is granted through organization memberships.
-- ---------------------------------------------------------------------------
CREATE TABLE users (
  id                uuid PRIMARY KEY,
  email             text UNIQUE CHECK (email = lower(email)),
  phone             text UNIQUE CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
  full_name         text NOT NULL CHECK (length(trim(full_name)) > 0),
  password_hash     text NOT NULL,
  is_platform_admin boolean NOT NULL DEFAULT false,
  status            text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CHECK (email IS NOT NULL OR phone IS NOT NULL)
);

CREATE TABLE permissions (
  code        text PRIMARY KEY,
  module      text NOT NULL,
  description text NOT NULL
);

-- organization_id NULL = system role, available to every organization.
CREATE TABLE roles (
  id              uuid PRIMARY KEY,
  organization_id uuid REFERENCES organizations (id),
  code            text NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,63}$'),
  name            text NOT NULL,
  description     text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (organization_id, code)
);

CREATE TABLE role_permissions (
  role_id         uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
  permission_code text NOT NULL REFERENCES permissions (code),
  PRIMARY KEY (role_id, permission_code)
);

CREATE TABLE organization_members (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  user_id         uuid NOT NULL REFERENCES users (id),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'removed')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, user_id),
  UNIQUE (id, organization_id)
);
CREATE INDEX organization_members_user_idx ON organization_members (user_id);

-- facility_id NULL = the role applies to every facility in the organization.
CREATE TABLE member_roles (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  member_id       uuid NOT NULL,
  role_id         uuid NOT NULL REFERENCES roles (id),
  facility_id     uuid,
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (member_id, organization_id) REFERENCES organization_members (id, organization_id) ON DELETE CASCADE,
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  UNIQUE NULLS NOT DISTINCT (member_id, role_id, facility_id)
);
CREATE INDEX member_roles_member_idx ON member_roles (member_id);

-- Rotating refresh tokens. Only a SHA-256 hash is stored. Tokens in one login
-- chain share a family_id so a whole chain can be revoked on reuse/logout.
CREATE TABLE refresh_tokens (
  id              uuid PRIMARY KEY,
  user_id         uuid NOT NULL REFERENCES users (id),
  family_id       uuid NOT NULL,
  token_hash      bytea NOT NULL UNIQUE,
  organization_id uuid REFERENCES organizations (id),
  device_id       text,
  expires_at      timestamptz NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  used_at         timestamptz,
  replaced_by     uuid,
  revoked_at      timestamptz
);
CREATE INDEX refresh_tokens_family_idx ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_user_idx ON refresh_tokens (user_id);

-- Append-only: the application role gets SELECT and INSERT only.
CREATE TABLE audit_logs (
  id              uuid PRIMARY KEY,
  organization_id uuid REFERENCES organizations (id),
  actor_user_id   uuid REFERENCES users (id),
  action          text NOT NULL,
  entity_type     text NOT NULL,
  entity_id       uuid,
  data            jsonb NOT NULL DEFAULT '{}',
  request_id      text,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_logs_org_created_idx ON audit_logs (organization_id, created_at DESC);
CREATE INDEX audit_logs_entity_idx ON audit_logs (entity_type, entity_id);

-- ---------------------------------------------------------------------------
-- Row-level security
-- ---------------------------------------------------------------------------
ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
CREATE POLICY organizations_read ON organizations FOR SELECT USING (
  app_is_platform_admin()
  OR id = app_org_id()
  OR EXISTS (
    SELECT 1 FROM organization_members m
    WHERE m.organization_id = organizations.id
      AND m.user_id = app_user_id()
      AND m.status = 'active'
  )
);
CREATE POLICY organizations_insert ON organizations FOR INSERT
  WITH CHECK (app_is_platform_admin());
CREATE POLICY organizations_update ON organizations FOR UPDATE
  USING (app_is_platform_admin() OR id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR id = app_org_id());

ALTER TABLE facilities ENABLE ROW LEVEL SECURITY;
CREATE POLICY facilities_tenant ON facilities
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE organization_members ENABLE ROW LEVEL SECURITY;
CREATE POLICY organization_members_tenant ON organization_members
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
-- A user can always see their own memberships (needed to list "my organizations").
CREATE POLICY organization_members_self ON organization_members FOR SELECT
  USING (user_id = app_user_id());

ALTER TABLE member_roles ENABLE ROW LEVEL SECURITY;
CREATE POLICY member_roles_tenant ON member_roles
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE roles ENABLE ROW LEVEL SECURITY;
CREATE POLICY roles_read ON roles FOR SELECT
  USING (organization_id IS NULL OR app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY roles_write ON roles FOR ALL
  USING (app_is_platform_admin() OR (organization_id IS NOT NULL AND organization_id = app_org_id()))
  WITH CHECK (app_is_platform_admin() OR (organization_id IS NOT NULL AND organization_id = app_org_id()));

ALTER TABLE role_permissions ENABLE ROW LEVEL SECURITY;
CREATE POLICY role_permissions_read ON role_permissions FOR SELECT
  USING (EXISTS (SELECT 1 FROM roles r WHERE r.id = role_id));
CREATE POLICY role_permissions_write ON role_permissions FOR ALL
  USING (EXISTS (SELECT 1 FROM roles r WHERE r.id = role_id AND (app_is_platform_admin() OR r.organization_id = app_org_id())))
  WITH CHECK (EXISTS (SELECT 1 FROM roles r WHERE r.id = role_id AND (app_is_platform_admin() OR r.organization_id = app_org_id())));

ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
CREATE POLICY audit_logs_read ON audit_logs FOR SELECT
  USING (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY audit_logs_insert ON audit_logs FOR INSERT
  WITH CHECK (organization_id IS NULL OR app_is_platform_admin() OR organization_id = app_org_id());

-- users, permissions and refresh_tokens are global and have no RLS; the API only
-- reaches them through authentication and membership-scoped queries.

-- ---------------------------------------------------------------------------
-- Privileges for the application role (least privilege; no DELETE on history).
-- ---------------------------------------------------------------------------
GRANT SELECT, INSERT, UPDATE ON organizations TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON facilities TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON users TO kawaa_app;
GRANT SELECT ON permissions TO kawaa_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON roles TO kawaa_app;
GRANT SELECT, INSERT, DELETE ON role_permissions TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON organization_members TO kawaa_app;
GRANT SELECT, INSERT, DELETE ON member_roles TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON refresh_tokens TO kawaa_app;
GRANT SELECT, INSERT ON audit_logs TO kawaa_app;
