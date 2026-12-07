ALTER TABLE dispatch_lines DROP CONSTRAINT dispatch_lines_received_kg_check;
ALTER TABLE dispatch_lines ALTER COLUMN received_kg DROP NOT NULL;
ALTER TABLE dispatch_lines ADD CONSTRAINT dispatch_lines_received_kg_check CHECK (received_kg >= 0);
ALTER TABLE dispatch_lines ADD COLUMN dispatched_kg numeric(12, 3) CHECK (dispatched_kg >= 0),
  ADD COLUMN allowed_difference_kg numeric(12, 3);
ALTER TABLE dispatch_lines ADD CHECK (dispatched_kg IS NOT NULL OR received_kg IS NOT NULL);
GRANT UPDATE (received_kg, allowed_difference_kg) ON dispatch_lines TO kawaa_app;
