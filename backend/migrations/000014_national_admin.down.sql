ALTER TABLE users DROP CONSTRAINT IF EXISTS users_one_admin_tier;
ALTER TABLE users DROP COLUMN IF EXISTS is_national_admin;
