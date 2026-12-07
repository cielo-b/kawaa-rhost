-- The Org Admin: the account the platform makes for an organization. Looks after its users and their
-- roles, the Director's included, and takes no part in its coffee or money. Existing Directors are
-- left as they are.
INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'user_admin', 'Org Admin',
   'Manages the organization''s users and their roles, the Director included; no coffee or money work');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN (
  'facility.read', 'member.read', 'member.manage', 'member.grant_any_role',
  'role.read', 'role.manage', 'agent.read', 'transporter.read'
)
 WHERE r.organization_id IS NULL AND r.code = 'user_admin';
