DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS member_roles;
DROP TABLE IF EXISTS organization_members;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS facilities;
DROP TABLE IF EXISTS organizations;
DROP FUNCTION IF EXISTS app_is_platform_admin();
DROP FUNCTION IF EXISTS app_org_id();
DROP FUNCTION IF EXISTS app_user_id();
-- The kawaa_app role is cluster-wide and intentionally not dropped.
