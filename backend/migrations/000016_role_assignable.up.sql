-- Which roles can be granted by hand.
--
-- GET /roles returns every seeded role, and three of them should never appear
-- in a "choose a role" list, for two different reasons:
--
--   field_agent, transporter  granted automatically when the agent or
--                             transporter profile is created (see server.go's
--                             provision callback). Granting one by hand makes
--                             a role with no profile behind it: the person
--                             would hold an agent's permissions with no agent
--                             code, no site assignments and nothing for the
--                             phone to sync.
--
--   cooperative_admin         every one of its 22 permissions is also in
--                             organization_admin (Director), and it has no job
--                             of its own in the vocabulary the cooperatives
--                             use. Nobody holds it.
--
-- Hidden rather than deleted: the roles still exist, still work where already
-- granted, and §5 of the plan lists two of them. Flipping the flag back is one
-- UPDATE, where restoring a deleted role and its permissions is not.

ALTER TABLE roles ADD COLUMN assignable boolean NOT NULL DEFAULT true;

UPDATE roles SET assignable = false
 WHERE organization_id IS NULL
   AND code IN ('field_agent', 'transporter', 'cooperative_admin');

COMMENT ON COLUMN roles.assignable IS
  'Whether this role can be granted by hand. False for roles a profile grants automatically, and for roles fully superseded by another.';
