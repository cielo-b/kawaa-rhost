-- A client's parchment is weighed by category, as a washing station weighs what it sends: so many
-- kilos of A, so many of B. The lot's weight is their total.
CREATE TABLE milling_lot_lines (
  lot_id          uuid NOT NULL,
  organization_id uuid NOT NULL,
  line_no         int NOT NULL,
  grade_id        uuid, -- NULL: the cooperative keeps no categories of dried parchment
  kg              numeric(12, 3) NOT NULL CHECK (kg > 0),
  sacks           int NOT NULL CHECK (sacks >= 0),
  PRIMARY KEY (lot_id, line_no),
  UNIQUE NULLS NOT DISTINCT (lot_id, grade_id),
  FOREIGN KEY (lot_id, organization_id) REFERENCES milling_lots (id, organization_id),
  FOREIGN KEY (grade_id, organization_id) REFERENCES coffee_grades (id, organization_id)
);
ALTER TABLE milling_lot_lines ENABLE ROW LEVEL SECURITY;
CREATE POLICY milling_lot_lines_tenant ON milling_lot_lines
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
GRANT SELECT, INSERT ON milling_lot_lines TO kawaa_app;

-- Lots received before this were weighed as one.
INSERT INTO milling_lot_lines (lot_id, organization_id, line_no, kg, sacks)
SELECT id, organization_id, 1, received_kg, received_sacks FROM milling_lots;
