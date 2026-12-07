-- One permission per card of the regulator's report, so its administrator can give or take each from a
-- person. What the regulator itself was granted over a cooperative still limits all of them.
INSERT INTO permissions (code, module, description, audience) VALUES
  ('oversight.farmer_payments.view', 'report cards', 'Report card: farmer payments',     'regulator'),
  ('oversight.workers.view',         'report cards', 'Report card: daily workers',       'regulator'),
  ('oversight.coffee.view',          'report cards', 'Report card: coffee by grade',     'regulator'),
  ('oversight.finance.view',         'report cards', 'Report card: finance',             'regulator'),
  ('oversight.buyers.view',          'report cards', 'Report card: buyers',              'regulator'),
  ('oversight.members.view',         'report cards', 'Report card: members and farmers', 'regulator'),
  ('oversight.structure.view',       'report cards', 'Report card: structure',           'regulator');

-- Whoever could view the report saw every card: every role that gave that keeps them all.
INSERT INTO role_permissions (role_id, permission_code)
SELECT rp.role_id, p.code
  FROM role_permissions rp, permissions p
 WHERE rp.permission_code = 'oversight.view' AND p.module = 'report cards'
ON CONFLICT DO NOTHING;
