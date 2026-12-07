REVOKE DELETE ON dispatch_lines FROM kawaa_app;
DROP TABLE dispatch_corrections;
DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'weight_corrector');
DELETE FROM role_permissions WHERE permission_code = 'dispatch.correct';
DELETE FROM roles WHERE organization_id IS NULL AND code = 'weight_corrector';
DELETE FROM permissions WHERE code = 'dispatch.correct';
