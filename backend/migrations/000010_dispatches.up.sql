-- Dispatches: coffee sent from a collection site to a washing station.
--
--   Collection site ──dispatch (sacks, one total weight, slip)──▶ Transporter
--                   ──receipt (weighed again)──▶ Washing station
--
-- The station weighs without seeing the dispatched weight. A loss above the
-- organization's tolerance is flagged for a manager's decision (like pickup
-- handovers). The transporter's fee uses an approved site-to-station rate on
-- the station weight; the cooperative pays it (no farmer is involved).

-- ---------------------------------------------------------------------------
-- Permissions and the washing station role
-- ---------------------------------------------------------------------------
INSERT INTO permissions (code, module, description) VALUES
  ('dispatch.create',  'transport', 'Send coffee from a collection site to a washing station'),
  ('dispatch.receive', 'transport', 'Receive and weigh coffee arriving at a washing station');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'washing_station_staff', 'Washing Station Staff', 'Receive and weigh coffee arriving at a washing station');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('organization_admin',      ARRAY['dispatch.create', 'dispatch.receive']),
  ('cooperative_admin',       ARRAY['dispatch.create', 'dispatch.receive']),
  ('collection_site_manager', ARRAY['dispatch.create']),
  ('field_agent',             ARRAY['dispatch.create']),
  ('washing_station_staff',   ARRAY['facility.read', 'dispatch.receive'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);

-- ---------------------------------------------------------------------------
-- Transport rates for the site-to-station leg
-- ---------------------------------------------------------------------------
-- farm_to_site: farmers' coffee carried to a collection site (pickups).
-- site_to_station: a collection site's coffee carried to one washing station;
-- paid by the cooperative, never zoned.
ALTER TABLE transport_rates
  ADD COLUMN leg text NOT NULL DEFAULT 'farm_to_site' CHECK (leg IN ('farm_to_site', 'site_to_station')),
  ADD COLUMN destination_facility_id uuid,
  ADD CONSTRAINT transport_rates_destination_fkey
    FOREIGN KEY (destination_facility_id, organization_id) REFERENCES facilities (id, organization_id),
  ADD CONSTRAINT transport_rates_destination_check CHECK ((leg = 'site_to_station') = (destination_facility_id IS NOT NULL)),
  ADD CONSTRAINT transport_rates_station_leg_check CHECK (leg = 'farm_to_site' OR (payer = 'cooperative' AND zone IS NULL));
ALTER TABLE transport_rates DROP CONSTRAINT transport_rates_session_id_facility_id_zone_vehicle_type_co_key;
ALTER TABLE transport_rates ADD CONSTRAINT transport_rates_version_key
  UNIQUE NULLS NOT DISTINCT (session_id, facility_id, leg, destination_facility_id, zone, vehicle_type, coffee_form, version);

-- ---------------------------------------------------------------------------
-- Dispatches
-- ---------------------------------------------------------------------------
CREATE TABLE dispatches (
  id                      uuid PRIMARY KEY, -- client_transaction_id from the agent's phone
  organization_id         uuid NOT NULL,
  session_id              uuid NOT NULL,
  from_facility_id        uuid NOT NULL,    -- collection site
  to_facility_id          uuid NOT NULL,    -- washing station
  transporter_id          uuid NOT NULL,
  vehicle_type            text CHECK (vehicle_type IN ('foot', 'bicycle', 'motorcycle', 'car', 'pickup', 'truck')),
  coffee_form             text NOT NULL DEFAULT 'cherry' CHECK (coffee_form IN ('cherry', 'wet_parchment', 'dry_parchment', 'green')),
  slip_number             text NOT NULL,
  sacks                   int CHECK (sacks >= 0),
  dispatched_kg           numeric(12, 3) NOT NULL CHECK (dispatched_kg > 0),
  dispatched_by_member_id uuid NOT NULL,
  device_id               uuid,
  dispatched_at           timestamptz NOT NULL, -- device time
  notes                   text,
  status                  text NOT NULL DEFAULT 'in_transit' CHECK (status IN ('in_transit', 'received')),
  -- Arrival at the washing station
  received_kg             numeric(12, 3) CHECK (received_kg > 0),
  received_sacks          int CHECK (received_sacks >= 0),
  received_by_member_id   uuid,
  received_device_id      uuid,
  received_at             timestamptz,
  receipt_id              uuid UNIQUE,      -- client_transaction_id of the receipt (safe retries)
  variance_kg             numeric(12, 3),   -- dispatched - received (positive = loss)
  variance_percent        numeric(7, 2),
  tolerance_percent       numeric(5, 2),
  variance_status         text CHECK (variance_status IN ('within_tolerance', 'flagged', 'normal_loss', 'transporter_liable')),
  decided_by              uuid REFERENCES users (id),
  decided_at              timestamptz,
  decision_reason         text,
  -- Transporter fee on the station weight (estimated; finance confirms it later)
  fee_rate_id             uuid REFERENCES transport_rates (id),
  fee_rate_version        int,
  fee_currency            char(3),
  fee_amount              numeric(14, 2) CHECK (fee_amount >= 0),
  fee_problem             text,             -- e.g. no_approved_rate: no fee was calculated
  created_at              timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, slip_number),
  UNIQUE (id, organization_id),
  FOREIGN KEY (session_id, organization_id) REFERENCES coffee_sessions (id, organization_id),
  FOREIGN KEY (from_facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (to_facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (transporter_id, organization_id) REFERENCES transporters (id, organization_id),
  FOREIGN KEY (dispatched_by_member_id, organization_id) REFERENCES organization_members (id, organization_id),
  FOREIGN KEY (received_by_member_id, organization_id) REFERENCES organization_members (id, organization_id),
  FOREIGN KEY (device_id, organization_id) REFERENCES devices (id, organization_id),
  FOREIGN KEY (received_device_id, organization_id) REFERENCES devices (id, organization_id),
  CHECK (from_facility_id <> to_facility_id),
  CHECK ((status = 'received') = (received_kg IS NOT NULL AND received_at IS NOT NULL AND variance_status IS NOT NULL))
);
CREATE INDEX dispatches_from_idx ON dispatches (organization_id, from_facility_id, dispatched_at);
CREATE INDEX dispatches_to_idx ON dispatches (organization_id, to_facility_id, status);
CREATE INDEX dispatches_review_idx ON dispatches (organization_id) WHERE variance_status = 'flagged';

-- Synced to phones (agents at the site, staff at the station).
ALTER TABLE dispatches ADD COLUMN change_xid xid8 NOT NULL DEFAULT pg_current_xact_id();
CREATE TRIGGER dispatches_change BEFORE UPDATE ON dispatches FOR EACH ROW EXECUTE FUNCTION touch_change_xid();
CREATE INDEX dispatches_change_idx ON dispatches (organization_id, change_xid);

ALTER TABLE dispatches ENABLE ROW LEVEL SECURITY;
CREATE POLICY dispatches_tenant ON dispatches USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT ON dispatches TO kawaa_app;
-- After dispatch only the arrival, the decision and the fee change.
GRANT UPDATE (status, received_kg, received_sacks, received_by_member_id, received_device_id, received_at, receipt_id,
              variance_kg, variance_percent, tolerance_percent, variance_status, decided_by, decided_at, decision_reason,
              fee_rate_id, fee_rate_version, fee_currency, fee_amount, fee_problem) ON dispatches TO kawaa_app;
