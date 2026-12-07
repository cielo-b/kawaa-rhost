DROP TRIGGER IF EXISTS coffee_prices_four_eyes ON coffee_prices;
DROP FUNCTION IF EXISTS coffee_prices_four_eyes();

-- Restore the unconditional rule. Any price approved by its own proposer while
-- the setting was off would violate it, so those are put back to pending first
-- rather than letting the migration fail.
UPDATE coffee_prices SET status = 'pending_approval', decided_by = NULL, decided_at = NULL
 WHERE decided_by IS NOT NULL AND status <> 'withdrawn' AND decided_by = created_by;

ALTER TABLE coffee_prices
  ADD CHECK (decided_by IS NULL OR status = 'withdrawn' OR decided_by IS DISTINCT FROM created_by);

ALTER TABLE organizations
  DROP COLUMN IF EXISTS prices_need_approval;
