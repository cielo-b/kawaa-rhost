-- Correcting a weighing the receptionist got wrong.
--
-- A receipt used to be written once. A slip of the finger (632 for 623) then
-- stayed for good, and so did the transporter's fee worked out from it. Now
-- somebody other than the person who weighed may correct it, with a reason, and
-- every earlier weighing is kept.
--
-- The permission is held by Director and Production, and by the extra role below
-- for anybody else the cooperative trusts with it.
INSERT INTO permissions (code, module, description) VALUES
  ('dispatch.correct', 'transport', 'Correct the weight recorded for a load at a washing station');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'weight_corrector', 'Weight Corrector',
   'Extra role: correct a wrong weighing at a washing station');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'dispatch.correct'
  FROM roles r
 WHERE r.organization_id IS NULL
   AND r.code IN ('organization_admin', 'washing_station_manager', 'weight_corrector');

-- What each weighing said before it was corrected.
CREATE TABLE dispatch_corrections (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  dispatch_id     uuid NOT NULL,
  corrected_by    uuid NOT NULL REFERENCES users (id),
  corrected_at    timestamptz NOT NULL DEFAULT now(),
  reason          text NOT NULL CHECK (length(reason) > 0),
  before          jsonb NOT NULL, -- received_kg, received_sacks, lines, variance_status, fee_amount
  after           jsonb NOT NULL,
  FOREIGN KEY (dispatch_id, organization_id) REFERENCES dispatches (id, organization_id)
);
CREATE INDEX dispatch_corrections_dispatch_idx ON dispatch_corrections (dispatch_id);
ALTER TABLE dispatch_corrections ENABLE ROW LEVEL SECURITY;
CREATE POLICY dispatch_corrections_tenant ON dispatch_corrections
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
GRANT SELECT, INSERT ON dispatch_corrections TO kawaa_app;

-- The grade lines are replaced by a correction, which is the only time they change.
GRANT DELETE ON dispatch_lines TO kawaa_app;
-- A corrected weighing is judged afresh, so a decision on the old difference goes.
GRANT UPDATE (allowed_difference_kg) ON dispatches TO kawaa_app;
