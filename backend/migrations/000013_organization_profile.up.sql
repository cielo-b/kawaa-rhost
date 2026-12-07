-- Where an organization is and who to call.
--
-- An organization carried only a code, name, type and locale settings, so a
-- platform administrator registering a cooperative had nowhere to record where
-- it sits or whose number to ring. Both appear on exporter paperwork and are
-- the first thing anyone needs when a load goes missing.
--
-- Location uses Rwanda's administrative units, the same columns the farmers
-- table already uses (province, district, sector, cell, village), so the two
-- can be compared and reported on together. An office needs no village, and
-- the district implies the province, so three levels are enough here.
-- Coordinates are deliberately not stored: a facility has them, because that
-- is the place coffee is weighed, while an organization is a registration.

ALTER TABLE organizations
  ADD COLUMN district      text,
  ADD COLUMN sector        text,
  ADD COLUMN cell          text,
  ADD COLUMN contact_name  text,
  -- E.164, as everywhere else; the API normalizes local formats first.
  ADD COLUMN contact_phone text CHECK (contact_phone ~ '^\+[1-9][0-9]{7,14}$'),
  ADD COLUMN contact_email text;

-- Only a platform administrator writes these, and kawaa_app already holds
-- table-level UPDATE on organizations, which covers columns added later.
