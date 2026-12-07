UPDATE member_roles mr
   SET role_id = (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'organization_admin')
 WHERE mr.role_id = (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'regulator_admin');
DELETE FROM role_permissions WHERE role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'regulator_admin');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'regulator_admin';
