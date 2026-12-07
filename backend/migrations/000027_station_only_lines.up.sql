-- The agent sends a load as one total; only the washing station weighs it by
-- grade. So a line is just the station's weight of a grade (it is what values
-- the load), and the weight check is on the totals alone.
DELETE FROM dispatch_lines WHERE received_kg IS NULL OR received_kg = 0;
ALTER TABLE dispatch_lines DROP COLUMN dispatched_kg, DROP COLUMN allowed_difference_kg; -- takes their checks and grant
ALTER TABLE dispatch_lines ALTER COLUMN received_kg SET NOT NULL;
ALTER TABLE dispatch_lines DROP CONSTRAINT IF EXISTS dispatch_lines_received_kg_check;
ALTER TABLE dispatch_lines ADD CONSTRAINT dispatch_lines_received_kg_check CHECK (received_kg > 0);
-- A receipt is written once.
REVOKE UPDATE (received_kg) ON dispatch_lines FROM kawaa_app;
