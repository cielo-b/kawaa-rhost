-- The administrator of a regulator. A regulator runs no cooperative, so it has no use for the Director's
-- buying, stock or payment powers: it manages its own people, their roles, and reads its audit trail.
-- What it may see of cooperatives is granted per cooperative (regulator_access), not by a role.
INSERT INTO roles (id, organization_id, code, name, description)
VALUES (gen_random_uuid(), NULL, 'regulator_admin', 'Regulator Administrator',
        'Manages the regulator''s own people and roles, and reads its audit trail');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
  FROM roles r, (VALUES ('member.read'), ('member.manage'), ('role.read'), ('role.manage'), ('audit.read')) AS p (code)
 WHERE r.organization_id IS NULL AND r.code = 'regulator_admin';

-- Administrators already appointed to a regulator were given the Director role by mistake: move them.
UPDATE member_roles mr
   SET role_id = (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'regulator_admin')
  FROM roles old, organizations o
 WHERE mr.role_id = old.id AND old.organization_id IS NULL AND old.code = 'organization_admin'
   AND o.id = mr.organization_id AND o.type = 'regulator';
