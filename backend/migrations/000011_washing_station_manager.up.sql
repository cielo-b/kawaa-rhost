-- A washing station needs someone who can run it, not only receive loads.
--
-- washing_station_staff (added in 000010) can weigh an arriving load, but a
-- load that lost more weight than the tolerance is flagged and waits for a
-- decision, and POST /dispatches/{id}/variance-decision needs
-- collection.verify. Nobody at the station held it, so flagged loads could only
-- be settled by a cooperative administrator who was not there when the lorry
-- arrived.
--
-- collection.verify is granted per facility (role_assignments carry a
-- facility_id), and every delivery check is `Grants.HasAt(perm,
-- d.FacilityID)`, so a manager scoped to their station cannot verify or
-- reverse deliveries at a collection site.

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'washing_station_manager', 'Washing Station Manager',
   'Runs a washing station: receives and weighs arriving loads, settles weight differences, and dispatches coffee onward');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('washing_station_manager', ARRAY[
    'facility.read',      -- see their own station
    'member.read',        -- see who works there
    'transporter.read',   -- see who brought a load
    'dispatch.receive',   -- weigh an arriving load (blind: the sent weight stays hidden)
    'dispatch.create',    -- send coffee onward from the station
    'collection.verify'   -- decide a flagged weight difference, scoped to the station
  ])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);
