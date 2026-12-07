DROP TABLE dry_mill_documents;
DELETE FROM member_roles WHERE role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'dry_mill_storekeeper');
DELETE FROM member_permission_overrides WHERE permission_code IN ('drymill.read', 'drymill.record');
DELETE FROM role_permissions WHERE permission_code IN ('drymill.read', 'drymill.record');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'dry_mill_storekeeper';
DELETE FROM permissions WHERE code IN ('drymill.read', 'drymill.record');
ALTER TABLE roles DROP COLUMN needs_dry_mill;
ALTER TABLE organizations DROP COLUMN has_dry_mill;
