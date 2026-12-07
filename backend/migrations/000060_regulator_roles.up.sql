-- Roles and permissions belong to one kind of organization. A regulator runs no cooperative, so its
-- people are offered only the regulator's roles, and a cooperative is never offered those.
ALTER TABLE roles ADD COLUMN audience text NOT NULL DEFAULT 'cooperative'
  CHECK (audience IN ('cooperative', 'regulator'));
ALTER TABLE permissions ADD COLUMN audience text NOT NULL DEFAULT 'cooperative'
  CHECK (audience IN ('cooperative', 'regulator', 'both'));

UPDATE permissions SET audience = 'both'
 WHERE code IN ('member.read', 'member.manage', 'role.read', 'role.manage', 'audit.read');

INSERT INTO permissions (code, module, description, audience) VALUES
  ('oversight.view',    'oversight', 'View the totals of the cooperatives the regulator oversees',  'regulator'),
  ('oversight.records', 'oversight', 'View farmer and buyer names in the cooperatives overseen', 'regulator');

UPDATE roles SET audience = 'regulator' WHERE organization_id IS NULL AND code = 'regulator_admin';
-- Roles a regulator defined for itself are its own too.
UPDATE roles r SET audience = 'regulator'
  FROM organizations o WHERE o.id = r.organization_id AND o.type = 'regulator';

INSERT INTO roles (id, organization_id, code, name, description, audience) VALUES
  (gen_random_uuid(), NULL, 'regulator_inspector', 'Regulator Inspector',
   'Views everything the regulator was granted, including farmer and buyer names', 'regulator'),
  (gen_random_uuid(), NULL, 'regulator_analyst', 'Regulator Analyst',
   'Views totals and warnings of the cooperatives overseen, without farmer or buyer names', 'regulator');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, g.code
  FROM (VALUES ('regulator_admin', 'oversight.view'), ('regulator_admin', 'oversight.records'),
               ('regulator_inspector', 'oversight.view'), ('regulator_inspector', 'oversight.records'),
               ('regulator_analyst', 'oversight.view')) AS g (role_code, code)
  JOIN roles r ON r.organization_id IS NULL AND r.code = g.role_code;

-- Viewing used to need only membership of a regulator. Whoever is not its administrator becomes an
-- inspector, which sees what they saw before.
INSERT INTO member_roles (id, organization_id, member_id, role_id)
SELECT gen_random_uuid(), m.organization_id, m.id, i.id
  FROM organization_members m
  JOIN organizations o ON o.id = m.organization_id AND o.type = 'regulator'
  JOIN roles i ON i.organization_id IS NULL AND i.code = 'regulator_inspector'
 WHERE NOT EXISTS (SELECT 1 FROM member_roles mr JOIN roles r ON r.id = mr.role_id
                    WHERE mr.member_id = m.id AND r.organization_id IS NULL AND r.code = 'regulator_admin');

-- Cooperative roles mean nothing in a regulator.
DELETE FROM member_roles mr
 USING roles r, organizations o
 WHERE r.id = mr.role_id AND r.organization_id IS NULL AND r.audience = 'cooperative'
   AND o.id = mr.organization_id AND o.type = 'regulator';
