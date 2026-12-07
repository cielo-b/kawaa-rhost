DROP TABLE IF EXISTS dispatches;

-- Fails if site-to-station rates exist; remove them first.
ALTER TABLE transport_rates DROP CONSTRAINT transport_rates_version_key;
ALTER TABLE transport_rates ADD CONSTRAINT transport_rates_session_id_facility_id_zone_vehicle_type_co_key
  UNIQUE NULLS NOT DISTINCT (session_id, facility_id, zone, vehicle_type, coffee_form, version);
ALTER TABLE transport_rates
  DROP CONSTRAINT transport_rates_station_leg_check,
  DROP CONSTRAINT transport_rates_destination_check,
  DROP CONSTRAINT transport_rates_destination_fkey,
  DROP COLUMN destination_facility_id,
  DROP COLUMN leg;

DELETE FROM role_permissions WHERE permission_code IN ('dispatch.create', 'dispatch.receive');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'washing_station_staff';
DELETE FROM permissions WHERE code IN ('dispatch.create', 'dispatch.receive');
