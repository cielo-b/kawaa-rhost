-- M4b: transporter trips, farmer pickups, handover weight checks and
-- estimated transport fees.

-- Allowed difference between pickup weight and site weight before a handover
-- is flagged (coffee cherry loses some moisture in transit).
ALTER TABLE organizations ADD COLUMN weight_variance_tolerance_percent numeric(5, 2) NOT NULL DEFAULT 1.00
  CHECK (weight_variance_tolerance_percent >= 0 AND weight_variance_tolerance_percent <= 50);

-- One trip = one transporter carrying coffee from one or more farmers to one site.
CREATE TABLE transport_trips (
  id                    uuid PRIMARY KEY, -- may be generated offline
  organization_id       uuid NOT NULL,
  session_id            uuid NOT NULL,
  facility_id           uuid NOT NULL,    -- destination collection site
  transporter_id        uuid NOT NULL,
  coffee_form           text NOT NULL CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  vehicle_type          text CHECK (vehicle_type IN ('foot', 'bicycle', 'motorcycle', 'car', 'pickup', 'truck')),
  zone                  text,
  recorded_by_member_id uuid NOT NULL,
  device_id             uuid,
  status                text NOT NULL DEFAULT 'in_transit' CHECK (status IN ('in_transit', 'handed_over')),
  started_at            timestamptz NOT NULL,
  handed_over_at        timestamptz,
  fee_status            text NOT NULL DEFAULT 'pending' CHECK (fee_status IN ('pending', 'calculated', 'no_rate')),
  fee_total             numeric(14, 2),
  rate_id               uuid REFERENCES transport_rates (id),
  created_at            timestamptz NOT NULL DEFAULT now(),
  change_xid            xid8 NOT NULL DEFAULT pg_current_xact_id(),
  UNIQUE (id, organization_id),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id),
  FOREIGN KEY (recorded_by_member_id, organization_id) REFERENCES organization_members (id, organization_id),
  FOREIGN KEY (device_id, organization_id) REFERENCES devices (id, organization_id)
);
CREATE INDEX transport_trips_site_idx ON transport_trips (organization_id, facility_id, status);

-- One pickup = one farmer's coffee on a trip, with a slip given to the farmer.
CREATE TABLE pickups (
  id                    uuid PRIMARY KEY, -- client transaction id
  organization_id       uuid NOT NULL,
  trip_id               uuid NOT NULL,
  farmer_id             uuid NOT NULL,
  slip_number           text NOT NULL,
  sacks                 int NOT NULL CHECK (sacks >= 0),
  pickup_weight_kg      numeric(12, 3) NOT NULL CHECK (pickup_weight_kg > 0),
  recorded_at           timestamptz NOT NULL,
  recorded_by_member_id uuid NOT NULL,
  latitude              double precision CHECK (latitude BETWEEN -90 AND 90),
  longitude             double precision CHECK (longitude BETWEEN -180 AND 180),
  status                text NOT NULL DEFAULT 'in_transit' CHECK (status IN ('in_transit', 'delivered', 'cancelled')),
  delivery_id           uuid UNIQUE,
  cancel_reason         text,
  created_at            timestamptz NOT NULL DEFAULT now(),
  change_xid            xid8 NOT NULL DEFAULT pg_current_xact_id(),
  UNIQUE (organization_id, slip_number),
  FOREIGN KEY (trip_id, organization_id) REFERENCES transport_trips (id, organization_id),
  FOREIGN KEY (farmer_id, organization_id) REFERENCES farmers (id, organization_id),
  FOREIGN KEY (recorded_by_member_id, organization_id) REFERENCES organization_members (id, organization_id),
  FOREIGN KEY (delivery_id, organization_id) REFERENCES deliveries (id, organization_id),
  CHECK ((status = 'delivered') = (delivery_id IS NOT NULL)),
  CHECK ((latitude IS NULL) = (longitude IS NULL))
);
CREATE INDEX pickups_trip_idx ON pickups (trip_id);

-- Weight difference between pickup and handover, and the manager's decision.
CREATE TABLE weight_variances (
  delivery_id       uuid PRIMARY KEY,
  organization_id   uuid NOT NULL,
  pickup_id         uuid NOT NULL REFERENCES pickups (id),
  pickup_kg         numeric(12, 3) NOT NULL,
  delivered_kg      numeric(12, 3) NOT NULL,
  variance_kg       numeric(12, 3) NOT NULL,   -- pickup - delivered (positive = loss)
  variance_percent  numeric(7, 2) NOT NULL,
  tolerance_percent numeric(5, 2) NOT NULL,
  status            text NOT NULL CHECK (status IN ('within_tolerance', 'flagged', 'normal_loss', 'transporter_liable')),
  decided_by        uuid REFERENCES users (id),
  decided_at        timestamptz,
  decision_reason   text,
  FOREIGN KEY (delivery_id, organization_id) REFERENCES deliveries (id, organization_id)
);

-- A trip's fee shared across its deliveries by weight. Estimated at handover;
-- finance confirms it once deliveries are verified.
CREATE TABLE transport_fees (
  id                 uuid PRIMARY KEY,
  organization_id    uuid NOT NULL,
  trip_id            uuid NOT NULL,
  delivery_id        uuid NOT NULL UNIQUE,
  transporter_id     uuid NOT NULL,
  rate_id            uuid NOT NULL REFERENCES transport_rates (id),
  rate_version       int NOT NULL,
  currency           char(3) NOT NULL,
  amount             numeric(14, 2) NOT NULL CHECK (amount >= 0),  -- this delivery's share of the trip fee
  farmer_amount      numeric(14, 2) NOT NULL CHECK (farmer_amount >= 0),
  cooperative_amount numeric(14, 2) NOT NULL CHECK (cooperative_amount >= 0),
  status             text NOT NULL DEFAULT 'estimated' CHECK (status IN ('estimated', 'final', 'reversed')),
  calculated_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (trip_id, organization_id) REFERENCES transport_trips (id, organization_id),
  FOREIGN KEY (delivery_id, organization_id) REFERENCES deliveries (id, organization_id),
  FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id),
  CHECK (amount = farmer_amount + cooperative_amount)
);

-- Deliveries can come from a pickup (a handover).
ALTER TABLE deliveries ADD COLUMN pickup_id uuid UNIQUE REFERENCES pickups (id);

CREATE TRIGGER transport_trips_change BEFORE UPDATE ON transport_trips FOR EACH ROW EXECUTE FUNCTION touch_change_xid();
CREATE TRIGGER pickups_change BEFORE UPDATE ON pickups FOR EACH ROW EXECUTE FUNCTION touch_change_xid();
CREATE INDEX transport_trips_change_idx ON transport_trips (organization_id, change_xid);
CREATE INDEX pickups_change_idx ON pickups (organization_id, change_xid);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['transport_trips', 'pickups', 'weight_variances', 'transport_fees']
  LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform_admin() OR organization_id = app_org_id())
                    WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id())', t || '_tenant', t);
  END LOOP;
END
$$;

GRANT SELECT, INSERT ON transport_trips, pickups, weight_variances, transport_fees TO kawaa_app;
GRANT UPDATE (status, handed_over_at, fee_status, fee_total, rate_id) ON transport_trips TO kawaa_app;
GRANT UPDATE (status, delivery_id, cancel_reason) ON pickups TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason) ON weight_variances TO kawaa_app;
GRANT UPDATE (status) ON transport_fees TO kawaa_app;
