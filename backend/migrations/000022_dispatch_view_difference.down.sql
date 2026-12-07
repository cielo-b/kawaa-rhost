DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'weight_difference_viewer');
DELETE FROM role_permissions WHERE permission_code = 'dispatch.view_difference';
DELETE FROM roles WHERE organization_id IS NULL AND code = 'weight_difference_viewer';
DELETE FROM permissions WHERE code = 'dispatch.view_difference';
