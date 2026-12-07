-- A dry mill sorts green coffee by screen size and registers the screens itself. A screen is held,
-- sent out, sold and counted like any line of green coffee, so it is a green grade marked as one:
-- the cooperative's own grade list and its price lists leave it out.
ALTER TABLE coffee_grades ADD COLUMN is_screen boolean NOT NULL DEFAULT false;
ALTER TABLE coffee_grades ADD CONSTRAINT coffee_grades_screen_green_ck CHECK (NOT is_screen OR coffee_form = 'green');

-- The storekeeper sends coffee out and counts it from the phone, as a station's storekeeper does.
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r, (VALUES ('stock.read'), ('stock.move'), ('stock.count')) AS p (code)
 WHERE r.organization_id IS NULL AND r.code = 'dry_mill_storekeeper'
ON CONFLICT DO NOTHING;
