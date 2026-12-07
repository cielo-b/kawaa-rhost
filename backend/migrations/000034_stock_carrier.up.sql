-- Who carried the coffee out.
--
-- When coffee is sent out of the station, transferred or sold, the storekeeper records who
-- took it: a transporter already registered, or somebody typed in (a buyer's driver, a hired
-- truck) who has no account here and is not registered at all. Either way the name, phone and
-- plate are kept as they were that day, so the record stays true if the transporter is later
-- edited. transporter_id is set only when the person was picked from the registered ones.
ALTER TABLE stock_movements
  ADD COLUMN transporter_id uuid,
  ADD COLUMN carrier_name   text,
  ADD COLUMN carrier_phone  text,
  ADD COLUMN carrier_plate  text,
  ADD CONSTRAINT stock_movements_transporter_fkey
    FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id),
  -- Only coffee going out has a carrier, and a registered one always has a name.
  ADD CONSTRAINT stock_movements_carrier_ck CHECK (
    (kind = 'out' OR (transporter_id IS NULL AND carrier_name IS NULL AND carrier_phone IS NULL AND carrier_plate IS NULL))
    AND (transporter_id IS NULL OR carrier_name IS NOT NULL)
    AND (carrier_name IS NOT NULL OR (carrier_phone IS NULL AND carrier_plate IS NULL)));
