ALTER TABLE organizations
  DROP COLUMN IF EXISTS contact_email,
  DROP COLUMN IF EXISTS contact_phone,
  DROP COLUMN IF EXISTS contact_name,
  DROP COLUMN IF EXISTS cell,
  DROP COLUMN IF EXISTS sector,
  DROP COLUMN IF EXISTS district;
