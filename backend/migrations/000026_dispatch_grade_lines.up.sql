-- A load is weighed by grade at both ends, as a farmer's coffee is: the agent
-- records e.g. Gold 50 kg and Frota 30 kg, and the washing station weighs each.
-- The difference then shows per grade, so Gold arriving as Frota is noticed
-- even when the total agrees.
--
-- dispatches.dispatched_kg and received_kg stay the totals. Loads without lines
-- (recorded before this, or by an older app) keep working on the totals.
CREATE TABLE dispatch_lines (
  dispatch_id           uuid NOT NULL,
  organization_id       uuid NOT NULL,
  grade_id              uuid NOT NULL,
  -- NULL: the load was sent as one total. 0: the station found a grade that was
  -- not sent.
  dispatched_kg         numeric(12, 3) CHECK (dispatched_kg >= 0),
  -- NULL: not weighed by grade (yet). 0: sent, but none found.
  received_kg           numeric(12, 3) CHECK (received_kg >= 0),
  allowed_difference_kg numeric(12, 3),
  PRIMARY KEY (dispatch_id, grade_id),
  CHECK (dispatched_kg IS NOT NULL OR received_kg IS NOT NULL),
  FOREIGN KEY (dispatch_id, organization_id) REFERENCES dispatches (id, organization_id),
  FOREIGN KEY (grade_id, organization_id) REFERENCES coffee_grades (id, organization_id)
);

ALTER TABLE dispatch_lines ENABLE ROW LEVEL SECURITY;
CREATE POLICY dispatch_lines_tenant ON dispatch_lines USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT ON dispatch_lines TO kawaa_app;
GRANT UPDATE (received_kg, allowed_difference_kg) ON dispatch_lines TO kawaa_app;

-- The station's kilos are now valued at the sending site's own price for each
-- grade on the day the load left, so no separate value per kilo is set.
ALTER TABLE session_sites DROP COLUMN station_value_per_kg;
