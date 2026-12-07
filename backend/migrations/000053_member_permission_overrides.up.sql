-- Per-person exceptions to what their roles give. A role is a bundle; sometimes one person needs one thing
-- more, or one thing less, without a role of their own.
--
--   allow   the permission is held across the whole organization, whether or not a role gives it
--   deny    the permission is not held, even though a role gives it (deny wins over every role)
--
-- Inherit is the absence of a row. Applied in authz.LoadGrants, so every check sees the result.
CREATE TABLE member_permission_overrides (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  member_id       uuid NOT NULL,
  permission_code text NOT NULL REFERENCES permissions (code),
  effect          text NOT NULL CHECK (effect IN ('allow', 'deny')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (member_id, organization_id) REFERENCES organization_members (id, organization_id) ON DELETE CASCADE,
  UNIQUE (member_id, permission_code)
);
CREATE INDEX member_permission_overrides_member_idx ON member_permission_overrides (member_id);

ALTER TABLE member_permission_overrides ENABLE ROW LEVEL SECURITY;
CREATE POLICY member_permission_overrides_tenant ON member_permission_overrides
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, DELETE ON member_permission_overrides TO kawaa_app;
