DROP TABLE stock_counts;
DROP TABLE stock_movements;
ALTER TABLE organizations DROP COLUMN stock_free_adjust_kg;
DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'station_storekeeper');
DELETE FROM role_permissions WHERE permission_code LIKE 'stock.%';
DELETE FROM roles WHERE organization_id IS NULL AND code = 'station_storekeeper';
DELETE FROM permissions WHERE code LIKE 'stock.%';
