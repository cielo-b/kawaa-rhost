-- The value of a kilo weighed at the washing station is set for each site of a
-- season, not once for the season: sites buy at different prices. A load is
-- valued at the rate of the site that sent it. NULL: not set for that site.
--
-- Like the season value it replaces (000024), it is worked out when read, so
-- changing it restates the season, and every change is in the audit log.
ALTER TABLE session_sites ADD COLUMN station_value_per_kg numeric(12, 2) CHECK (station_value_per_kg > 0);
UPDATE session_sites ss SET station_value_per_kg = s.station_value_per_kg
  FROM coffee_sessions s WHERE s.id = ss.session_id AND s.station_value_per_kg IS NOT NULL;
ALTER TABLE coffee_sessions DROP COLUMN station_value_per_kg;
