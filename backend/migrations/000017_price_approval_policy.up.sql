-- Whether a cooperative's prices need a second person to approve them.
--
-- Prices are approved four-eyes by default (see internal/platform/approval):
-- a proposal is pending until somebody other than its proposer approves it,
-- because a price decides what every farmer is paid and one person should not
-- move it alone.
--
-- That assumes two people. A small cooperative where the administrator is also
-- the finance officer has nobody to be the second pair of eyes, so every price
-- sits pending until the same person gives up and nothing is ever approved.
-- For them this column turns the control off: a proposer who already holds
-- pricing.approve gets their prices saved approved, in one step.
--
-- It defaults to true, so no existing cooperative loses the control by this
-- migration running, and only a platform or national administrator can change
-- it -- a cooperative cannot quietly switch off its own financial control.
--
-- The regulator's floor price is deliberately NOT covered by this. A price
-- below the NAEB floor still goes to pending however this is set, because that
-- is a legal limit rather than an internal control, and somebody has to
-- confirm it on purpose.

ALTER TABLE organizations
  ADD COLUMN prices_need_approval boolean NOT NULL DEFAULT true;

-- kawaa_app already holds table-level UPDATE on organizations, which covers
-- columns added later.

-- The four-eyes rule is also a CHECK on coffee_prices, so turning it off in
-- the API alone would only produce a constraint violation. The rule becomes
-- conditional, which a CHECK cannot express because it has to read another
-- table -- hence a trigger.
--
-- It is kept in the database rather than left to Go on purpose: this is the
-- guarantee that no path, including a hand-written UPDATE, can approve a price
-- on behalf of its own proposer where the organization still requires two
-- people.
--
-- transport_rates keeps its unconditional CHECK. This setting is about prices,
-- which is what a cooperative sets daily; a transport rate is agreed once a
-- season and nobody asked to shortcut it.

-- The constraint was created unnamed, so it is found by what it says rather
-- than by a generated name that may differ between databases.
DO $$
DECLARE name text;
BEGIN
  SELECT conname INTO name
    FROM pg_constraint
   WHERE conrelid = 'coffee_prices'::regclass
     AND contype = 'c'
     AND pg_get_constraintdef(oid) LIKE '%decided_by%created_by%';
  IF name IS NOT NULL THEN
    EXECUTE format('ALTER TABLE coffee_prices DROP CONSTRAINT %I', name);
  END IF;
END $$;

CREATE OR REPLACE FUNCTION coffee_prices_four_eyes() RETURNS trigger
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
    RAISE EXCEPTION 'four eyes required: a price cannot be approved by the person who proposed it'
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER coffee_prices_four_eyes
  BEFORE INSERT OR UPDATE ON coffee_prices
  FOR EACH ROW EXECUTE FUNCTION coffee_prices_four_eyes();
