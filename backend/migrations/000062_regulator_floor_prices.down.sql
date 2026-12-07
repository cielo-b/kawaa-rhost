DELETE FROM member_permission_overrides WHERE permission_code = 'oversight.minimum_price.manage';
DELETE FROM role_permissions WHERE permission_code = 'oversight.minimum_price.manage';
DELETE FROM permissions WHERE code = 'oversight.minimum_price.manage';
DROP TABLE regulator_prices;
ALTER TABLE organizations DROP COLUMN can_set_prices;
