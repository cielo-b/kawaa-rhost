-- Where a milling client works from.
ALTER TABLE milling_clients ADD COLUMN work_address text;

-- A client already known has it filled in, or corrected, when their coffee is next received.
GRANT UPDATE (work_address) ON milling_clients TO kawaa_app;
