DROP TABLE IF EXISTS delivery_lines;
DROP TABLE IF EXISTS deliveries;
DROP TABLE IF EXISTS devices;
DROP TRIGGER IF EXISTS farmers_home_change ON farmers;
DROP FUNCTION IF EXISTS farmers_track_home();
ALTER TABLE farmers DROP COLUMN IF EXISTS prev_home_facility_id;
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['facilities', 'farmers', 'coffee_grades', 'coffee_sessions', 'session_sites',
                           'coffee_prices', 'transport_rates', 'transporters', 'transporter_assignments']
  LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', t || '_change', t);
    EXECUTE format('ALTER TABLE %I DROP COLUMN IF EXISTS change_xid', t);
  END LOOP;
END
$$;
DROP FUNCTION IF EXISTS touch_change_xid();
