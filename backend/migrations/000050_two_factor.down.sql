ALTER TABLE users
  DROP CONSTRAINT users_totp_secret_when_enabled,
  DROP COLUMN totp_backup_codes,
  DROP COLUMN totp_enabled,
  DROP COLUMN totp_secret;
