DELETE FROM approval_votes WHERE owner_type = 'coffee_price';
ALTER TABLE approval_votes DROP CONSTRAINT approval_votes_owner_type_check;
ALTER TABLE approval_votes ADD CONSTRAINT approval_votes_owner_type_check
  CHECK (owner_type IN ('expense', 'cash_book_entry', 'farmer_run'));
ALTER TABLE organizations DROP COLUMN prices_need_approval;
ALTER TABLE organizations ADD COLUMN prices_need_approval boolean NOT NULL DEFAULT true;
UPDATE organizations SET prices_need_approval = price_approvals_required > 0;
ALTER TABLE organizations DROP COLUMN price_approvals_required;
