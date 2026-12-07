-- A cooperative that mills its own parchment into green coffee. The platform administrator says so
-- when registering it; only such a cooperative is offered the dry mill's roles.
ALTER TABLE organizations ADD COLUMN has_dry_mill boolean NOT NULL DEFAULT false;
UPDATE organizations o SET has_dry_mill = true
 WHERE o.type = 'cooperative' AND EXISTS (SELECT 1 FROM facilities f WHERE f.organization_id = o.id AND f.type = 'dry_mill');
ALTER TABLE roles ADD COLUMN needs_dry_mill boolean NOT NULL DEFAULT false;

INSERT INTO permissions (code, module, description) VALUES
  ('drymill.read',   'dry mill', 'View the coffee and milling of a dry mill'),
  ('drymill.record', 'dry mill', 'Receive parchment at a dry mill and record the green coffee milled from it');

INSERT INTO roles (id, organization_id, code, name, description, needs_dry_mill) VALUES
  (gen_random_uuid(), NULL, 'dry_mill_storekeeper', 'Dry Mill Storekeeper',
   'Keeps the dry mill: receives parchment and records the green coffee milled, by grade', true);

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, g.code
  FROM (VALUES ('dry_mill_storekeeper', 'facility.read'), ('dry_mill_storekeeper', 'drymill.read'),
               ('dry_mill_storekeeper', 'drymill.record'),
               ('organization_admin', 'drymill.read'), ('organization_admin', 'drymill.record'),
               ('auditor', 'drymill.read')) AS g (role_code, code)
  JOIN roles r ON r.organization_id IS NULL AND r.code = g.role_code;

-- One receipt of a transfer, or one milling. Its coffee is in stock_movements under the same id.
CREATE TABLE dry_mill_documents (
  id              uuid PRIMARY KEY, -- made on the page: a retry never records it twice
  organization_id uuid NOT NULL,
  facility_id     uuid NOT NULL,
  kind            text NOT NULL CHECK (kind IN ('receipt', 'milling')),
  request_id      uuid UNIQUE REFERENCES stock_out_requests (id), -- the transfer received
  input_kg        numeric(12, 3) NOT NULL CHECK (input_kg > 0),  -- sent, or put into the mill
  output_kg       numeric(12, 3) NOT NULL CHECK (output_kg >= 0), -- arrived, or came out green
  note            text,
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'receipt') = (request_id IS NOT NULL)),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);
CREATE INDEX dry_mill_documents_org_idx ON dry_mill_documents (organization_id, facility_id, recorded_at DESC);
ALTER TABLE dry_mill_documents ENABLE ROW LEVEL SECURITY;
CREATE POLICY dry_mill_documents_tenant ON dry_mill_documents
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
GRANT SELECT, INSERT ON dry_mill_documents TO kawaa_app; -- append-only history
