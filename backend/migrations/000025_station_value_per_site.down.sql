-- The sites' values cannot become one again, so the season starts without.
ALTER TABLE coffee_sessions ADD COLUMN station_value_per_kg numeric(12, 2) CHECK (station_value_per_kg > 0);
ALTER TABLE session_sites DROP COLUMN station_value_per_kg;
