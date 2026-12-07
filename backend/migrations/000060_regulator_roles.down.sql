DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code IN ('regulator_inspector', 'regulator_analyst'));
DELETE FROM role_permissions WHERE permission_code IN ('oversight.view', 'oversight.records');
DELETE FROM member_permission_overrides WHERE permission_code IN ('oversight.view', 'oversight.records');
DELETE FROM roles WHERE organization_id IS NULL AND code IN ('regulator_inspector', 'regulator_analyst');
DELETE FROM permissions WHERE code IN ('oversight.view', 'oversight.records');
ALTER TABLE roles DROP COLUMN audience;
ALTER TABLE permissions DROP COLUMN audience;
