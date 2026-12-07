ALTER TABLE deliveries DROP COLUMN IF EXISTS pickup_id;
DROP TABLE IF EXISTS transport_fees;
DROP TABLE IF EXISTS weight_variances;
DROP TABLE IF EXISTS pickups;
DROP TABLE IF EXISTS transport_trips;
ALTER TABLE organizations DROP COLUMN IF EXISTS weight_variance_tolerance_percent;
