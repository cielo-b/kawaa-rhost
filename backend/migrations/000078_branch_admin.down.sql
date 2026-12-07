DELETE FROM member_roles WHERE role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'branch_admin');
DELETE FROM role_permissions WHERE role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'branch_admin');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'branch_admin';
ALTER TABLE roles DROP COLUMN station_delegable;
