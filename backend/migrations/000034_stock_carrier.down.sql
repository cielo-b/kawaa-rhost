ALTER TABLE stock_movements
  DROP CONSTRAINT stock_movements_carrier_ck,
  DROP CONSTRAINT stock_movements_transporter_fkey,
  DROP COLUMN carrier_plate, DROP COLUMN carrier_phone, DROP COLUMN carrier_name, DROP COLUMN transporter_id;
