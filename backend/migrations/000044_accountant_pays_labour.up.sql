-- The accountant records the cash that goes out, so they may pay the daily workers
-- from the web as well as the station clerk on the phone. Payment posts to the books
-- the same way whoever makes it.
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM roles r JOIN permissions p ON p.code IN ('labour.read', 'labour.pay')
WHERE r.organization_id IS NULL AND r.code = 'finance_officer'
ON CONFLICT DO NOTHING;
