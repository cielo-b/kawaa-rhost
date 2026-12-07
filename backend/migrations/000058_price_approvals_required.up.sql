-- How many other people must approve a price before it takes effect, set by the cooperative's own
-- administrator (approval.manage). It replaces the on/off rule that only a platform administrator could change.
--   0  the proposer may approve their own price (a cooperative with one person in both jobs)
--   1  one other person, as it has always been by default
--   2+ that many different people
-- A price below the regulator's floor still waits for a deliberate confirmation whatever this says.
ALTER TABLE organizations ADD COLUMN price_approvals_required int NOT NULL DEFAULT 1
  CHECK (price_approvals_required BETWEEN 0 AND 10);
UPDATE organizations SET price_approvals_required = CASE WHEN prices_need_approval THEN 1 ELSE 0 END;

-- The old column stays readable (the four-eyes trigger and the apps read it) but is now derived.
ALTER TABLE organizations DROP COLUMN prices_need_approval;
ALTER TABLE organizations ADD COLUMN prices_need_approval boolean GENERATED ALWAYS AS (price_approvals_required > 0) STORED;

ALTER TABLE approval_votes DROP CONSTRAINT approval_votes_owner_type_check;
ALTER TABLE approval_votes ADD CONSTRAINT approval_votes_owner_type_check
  CHECK (owner_type IN ('expense', 'cash_book_entry', 'farmer_run', 'coffee_price'));
