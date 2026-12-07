DROP INDEX IF EXISTS facilities_branch_idx;
ALTER TABLE facilities DROP CONSTRAINT IF EXISTS facilities_branch_fkey;
ALTER TABLE facilities DROP COLUMN IF EXISTS branch_id;

-- Fails if anything still references a branch; clear those rows first.
DROP TABLE IF EXISTS branches;
