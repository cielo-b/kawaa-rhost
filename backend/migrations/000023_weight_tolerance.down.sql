DELETE FROM member_roles WHERE role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'weight_limit_manager');
DELETE FROM role_permissions WHERE permission_code = 'weight.tolerance.manage';
DELETE FROM roles WHERE organization_id IS NULL AND code = 'weight_limit_manager';
DELETE FROM permissions WHERE code = 'weight.tolerance.manage';
ALTER TABLE weight_variances DROP COLUMN allowed_difference_kg;
ALTER TABLE dispatches DROP COLUMN allowed_difference_kg;
ALTER TABLE organizations
  DROP CONSTRAINT organizations_weight_variance_limits_check,
  DROP COLUMN weight_variance_min_kg,
  DROP COLUMN weight_variance_max_kg;
