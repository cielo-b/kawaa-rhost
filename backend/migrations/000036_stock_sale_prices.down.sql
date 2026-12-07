REVOKE UPDATE (unit_price) ON stock_out_request_lines FROM kawaa_app;
REVOKE UPDATE (unit_price) ON stock_movements FROM kawaa_app;
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_out_ck;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_out_ck CHECK (
  (kind = 'out' AND purpose = 'transfer' AND unit_price IS NULL AND currency IS NULL
     AND ((destination_facility_id IS NOT NULL) <> (destination_other IS NOT NULL)))
  OR (kind = 'out' AND purpose = 'sale' AND unit_price IS NOT NULL AND currency IS NOT NULL
     AND destination_other IS NOT NULL AND destination_facility_id IS NULL)
  OR (kind <> 'out' AND purpose IS NULL AND unit_price IS NULL AND currency IS NULL));
DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'sales_manager');
DELETE FROM role_permissions WHERE permission_code IN ('stock.price.view', 'stock.price.set');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'sales_manager';
DELETE FROM permissions WHERE code IN ('stock.price.view', 'stock.price.set');
