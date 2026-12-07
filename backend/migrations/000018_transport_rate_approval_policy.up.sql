-- The price approval setting covers transport rates too.
--
-- 000017 made the four-eyes rule optional for coffee prices, because a
-- cooperative run by one person has nobody to be the second pair of eyes. It
-- left transport rates alone, which turned out to be half a feature: the
-- dashboard sets a site's transport rate in the same grid as its coffee
-- prices, so one taking effect while the other waited was a distinction
-- without a reason.
--
-- The trigger body added in 000017 never mentioned coffee prices -- it reads
-- NEW.organization_id, NEW.created_by, NEW.decided_by and NEW.status, which
-- both tables have -- so the function is renamed to say what it does and
-- attached to both rather than copied.

CREATE OR REPLACE FUNCTION four_eyes_unless_waived() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  -- Nobody has decided yet, the proposer only withdrew it, or two different
  -- people were involved: all fine, and the common case.
  IF NEW.decided_by IS NULL
     OR NEW.status = 'withdrawn'
     OR NEW.decided_by IS DISTINCT FROM NEW.created_by THEN
    RETURN NEW;
  END IF;

  -- One person on both sides. Allowed only where the organization has had the
  -- rule turned off. COALESCE defaults to true so that a row-level security
  -- policy hiding the organization fails closed: unknown means required.
  IF COALESCE((SELECT prices_need_approval FROM organizations WHERE id = NEW.organization_id), true) THEN
    RAISE EXCEPTION 'four eyes required: a price or rate cannot be approved by the person who proposed it'
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS coffee_prices_four_eyes ON coffee_prices;
CREATE TRIGGER coffee_prices_four_eyes
  BEFORE INSERT OR UPDATE ON coffee_prices
  FOR EACH ROW EXECUTE FUNCTION four_eyes_unless_waived();

DROP FUNCTION IF EXISTS coffee_prices_four_eyes();

-- transport_rates still carries the unconditional CHECK from 000005. It was
-- created unnamed, so it is found by what it says.
DO $$
DECLARE name text;
BEGIN
  SELECT conname INTO name
    FROM pg_constraint
   WHERE conrelid = 'transport_rates'::regclass
     AND contype = 'c'
     AND pg_get_constraintdef(oid) LIKE '%decided_by%created_by%';
  IF name IS NOT NULL THEN
    EXECUTE format('ALTER TABLE transport_rates DROP CONSTRAINT %I', name);
  END IF;
END $$;

CREATE TRIGGER transport_rates_four_eyes
  BEFORE INSERT OR UPDATE ON transport_rates
  FOR EACH ROW EXECUTE FUNCTION four_eyes_unless_waived();
