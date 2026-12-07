-- A load that reaches the washing station before the site's slip has reached the server.
--
-- The transporter arrives, the agent's phone has not synced, so the server knows nothing of the load and
-- the receptionist could not weigh it. The station now records the arrival itself (arrival_only): a load
-- weighed at the station with no slip yet. When the site's dispatch arrives it is attached to that load
-- (same site, station and transporter, close in time) instead of becoming a second load, and the
-- difference and the transporter's fee are worked out then.
--
-- While arrival_only, the sent weight, the slip number and the sacks are placeholders: they must not be
-- shown or counted as sent.
ALTER TABLE dispatches
  ADD COLUMN arrival_only      boolean NOT NULL DEFAULT false,
  ADD COLUMN slip_attached_at  timestamptz,
  -- The site phone's own id for the dispatch that was attached (so sending it again is a duplicate).
  ADD COLUMN slip_client_id    uuid UNIQUE,
  ADD CONSTRAINT dispatches_arrival_received_check CHECK (NOT arrival_only OR status = 'received');

CREATE INDEX dispatches_arrival_idx ON dispatches (organization_id, from_facility_id, to_facility_id, transporter_id)
  WHERE arrival_only;

-- Attaching the slip changes what the site sent.
GRANT UPDATE (slip_number, sacks, dispatched_kg, dispatched_by_member_id, device_id, dispatched_at, notes, vehicle_type,
              arrival_only, slip_attached_at, slip_client_id) ON dispatches TO kawaa_app;
