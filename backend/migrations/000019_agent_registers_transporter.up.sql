-- Field agents register the transporters who carry farmers' coffee to their
-- site. The right is granted, not assumed: an agent's grants are facility-
-- scoped (assigning the agent to a site grants field_agent there), and
-- POST /transporters checks transporter.manage at each facility_id in the
-- request, so an agent registers for their own site(s) only while an
-- administrator, whose grant is organization-wide, registers anywhere.
--
-- Creating a login for the transporter stays organization-wide: an agent
-- records the transporter's pickups instead.
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'transporter.manage'
  FROM roles r
 WHERE r.organization_id IS NULL AND r.code = 'field_agent'
ON CONFLICT (role_id, permission_code) DO NOTHING;
