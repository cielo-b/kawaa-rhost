ALTER TABLE session_sites ADD COLUMN station_value_per_kg numeric(12, 2) CHECK (station_value_per_kg > 0);
DROP TABLE dispatch_lines;
