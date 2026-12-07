-- The storekeeper records what leaves the station; somebody else sets what it sold for.
--
-- A storekeeper does not need to know the selling price, so a sale is asked for and approved
-- without one. Afterwards a sales manager sets the price per kg for each line. Until then the
-- sale has no price, and it is not counted in the sales figures.
--
--   stock.price.view  see selling prices and the sales figures
--   stock.price.set   set (and correct) the price of coffee that was sold
--
-- The storekeeper holds neither, so no price is ever sent to them.
INSERT INTO permissions (code, module, description) VALUES
  ('stock.price.view', 'stock', 'See what coffee sold for, and the sales figures'),
  ('stock.price.set',  'stock', 'Set the price per kg of coffee a storekeeper sent out as a sale');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'sales_manager', 'Sales Manager',
   'Sets the price of the coffee a washing station sold, after the storekeeper sent it out');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('sales_manager',           ARRAY['facility.read', 'stock.read', 'stock.price.view', 'stock.price.set']),
  ('organization_admin',      ARRAY['stock.price.view', 'stock.price.set']),
  ('washing_station_manager', ARRAY['stock.price.view']),
  ('stock_approver',          ARRAY['stock.price.view']),
  ('auditor',                 ARRAY['stock.price.view'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);

-- A sale no longer has a price when it leaves: it is set afterwards.
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_out_ck;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_out_ck CHECK (
  (kind = 'out' AND purpose = 'transfer' AND unit_price IS NULL AND currency IS NULL
     AND ((destination_facility_id IS NOT NULL) <> (destination_other IS NOT NULL)))
  OR (kind = 'out' AND purpose = 'sale' AND currency IS NOT NULL
     AND destination_other IS NOT NULL AND destination_facility_id IS NULL)
  OR (kind <> 'out' AND purpose IS NULL AND unit_price IS NULL AND currency IS NULL));

-- The price is the one thing about a movement that is filled in later.
GRANT UPDATE (unit_price) ON stock_movements TO kawaa_app;
GRANT UPDATE (unit_price) ON stock_out_request_lines TO kawaa_app;
