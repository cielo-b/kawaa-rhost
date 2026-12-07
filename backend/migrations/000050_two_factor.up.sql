-- Two-factor sign-in (TOTP, e.g. Google Authenticator). Opt-in per user: a user
-- who has not enabled it signs in exactly as before, which keeps the field app
-- working until it gets a code screen of its own.

-- The secret is encrypted with the data key (pii.Protector, bound to the user
-- id), never stored in the clear. Backup codes are stored only as hashes.
--
-- Only a confirmed secret is kept here. The short-lived state around signing in,
-- the challenge between a password and its code and a secret still waiting for
-- its first code, lives in Redis and expires on its own.
ALTER TABLE users
  ADD COLUMN totp_secret       text,
  ADD COLUMN totp_enabled      boolean NOT NULL DEFAULT false,
  ADD COLUMN totp_backup_codes text[]  NOT NULL DEFAULT '{}',
  ADD CONSTRAINT users_totp_secret_when_enabled CHECK (NOT totp_enabled OR totp_secret IS NOT NULL);
