DELETE FROM role_permissions WHERE permission_code = 'member.grant_any_role';
DELETE FROM permissions WHERE code = 'member.grant_any_role';
DELETE FROM role_permissions
 WHERE permission_code = 'member.manage'
   AND role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'cooperative_admin');
UPDATE roles
   SET assignable = false, description = 'Cooperative operations, farmers, sessions and prices'
 WHERE organization_id IS NULL AND code = 'cooperative_admin';
