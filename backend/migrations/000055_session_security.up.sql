-- Failed-login lockout state, per account. The rules themselves (idle sign-out, how many wrong passwords,
-- how long a lock lasts) are not in the database: they are KAWAA_IDLE_TIMEOUT_MINUTES,
-- KAWAA_MAX_FAILED_LOGINS and KAWAA_LOCKOUT_MINUTES in the backend's .env, and a system administrator
-- changes them on the Security page, which writes them back there.
ALTER TABLE users
  ADD COLUMN failed_logins integer NOT NULL DEFAULT 0,
  ADD COLUMN locked_until  timestamptz;
