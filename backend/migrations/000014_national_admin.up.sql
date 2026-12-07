-- A national administrator: the tier between the platform and a cooperative.
--
-- Rwanda is the only country the platform operates in, so this tier is a split
-- of capability rather than of geography. A national administrator onboards and
-- supports cooperatives — registering an organization, suspending one, reading
-- who belongs to it — and may not run the platform itself or appoint
-- administrators. A system administrator (is_platform_admin) can do both.
--
-- Row-level security needs no new policy: app_is_platform_admin() reads the
-- app.platform_admin session variable that the application sets, and both tiers
-- are granted it when acting outside an organization. "Every organization in
-- the country" and "every organization" are the same set while there is one
-- country, which is what makes this cheap. A second country would make this
-- tier geographic again and need a real scope in these policies.

ALTER TABLE users ADD COLUMN is_national_admin boolean NOT NULL DEFAULT false;

-- A system administrator already holds everything a national one does, so
-- holding both would be meaningless rather than additive.
ALTER TABLE users ADD CONSTRAINT users_one_admin_tier
  CHECK (NOT (is_platform_admin AND is_national_admin));

COMMENT ON COLUMN users.is_national_admin IS
  'National administrator: onboards and supports cooperatives, but cannot run the platform or appoint administrators.';
