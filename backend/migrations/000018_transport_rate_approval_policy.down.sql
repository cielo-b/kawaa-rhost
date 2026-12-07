DROP TRIGGER IF EXISTS transport_rates_four_eyes ON transport_rates;

-- Restore the unconditional rule on transport_rates. Any rate approved by its
-- own proposer while the setting was off would violate it, so those go back to
-- pending rather than letting the migration fail.
UPDATE transport_rates SET status = 'pending_approval', decided_by = NULL, decided_at = NULL
 WHERE decided_by IS NOT NULL AND status <> 'withdrawn' AND decided_by = created_by;

ALTER TABLE transport_rates
  ADD CHECK (decided_by IS NULL OR status = 'withdrawn' OR decided_by IS DISTINCT FROM created_by);

-- Put coffee_prices back on its own named function, as 000017 left it.
CREATE OR REPLACE FUNCTION coffee_prices_four_eyes() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.decided_by IS NULL
     OR NEW.status = 'withdrawn'
     OR NEW.decided_by IS DISTINCT FROM NEW.created_by THEN
    RETURN NEW;
  END IF;
  IF COALESCE((SELECT prices_need_approval FROM organizations WHERE id = NEW.organization_id), true) THEN
    RAISE EXCEPTION 'four eyes required: a price cannot be approved by the person who proposed it'
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS coffee_prices_four_eyes ON coffee_prices;
CREATE TRIGGER coffee_prices_four_eyes
  BEFORE INSERT OR UPDATE ON coffee_prices
  FOR EACH ROW EXECUTE FUNCTION coffee_prices_four_eyes();

DROP FUNCTION IF EXISTS four_eyes_unless_waived();
