-- The cooperative administrator sets up and looks after the cooperative's people.
--
-- Until now only the Director could add a user or disable one (member.manage). The cooperative
-- administrator, who already works with seasons, farmers and prices, now does it too, so the Director
-- does not have to. What it may do is limited in the code, not here:
--
--   - it can add any user and give any role, the Director's included;
--   - it can suspend and reinstate any user, and edit their name and how they sign in;
--   - it can never change a Director once they are one (suspend, edit, or change their roles), and
--     can never change its own roles or status, so it cannot make itself a Director.
--
-- Only a Director can change a Director, so the cooperative's head cannot be locked out, or have the
-- account taken over, by anybody below. Making somebody a Director is on the audit log.
--   member.grant_any_role   give any role to anyone, the Director's included
INSERT INTO permissions (code, module, description) VALUES
  ('member.grant_any_role', 'identity', 'Give any role to anyone, the Director role included');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('cooperative_admin',  ARRAY['member.manage', 'member.grant_any_role']),
  ('organization_admin', ARRAY['member.grant_any_role'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes)
ON CONFLICT DO NOTHING;

-- It was hidden from the role pickers because it had no job of its own (migration 16). It has one now,
-- so the Director can give it from the Users screen like any other role.
UPDATE roles
   SET assignable = true,
       description = 'Sets up and looks after the cooperative''s people (adds and disables users, gives roles, never a Director), and works with farmers, seasons and prices'
 WHERE organization_id IS NULL AND code = 'cooperative_admin';
