DELETE FROM role_permissions WHERE permission_code IN ('stock.read', 'stock.move', 'stock.count')
   AND role_id = (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'dry_mill_storekeeper');
ALTER TABLE coffee_grades DROP CONSTRAINT coffee_grades_screen_green_ck;
ALTER TABLE coffee_grades DROP COLUMN is_screen;
