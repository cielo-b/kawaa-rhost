-- The buyers coffee is sold to, kept as their own list.
--
-- A buyer used to exist only as the name written on a sale, so one with no sale yet could not be
-- chosen, and one whose sale was refused was forgotten. Now a buyer is saved the moment somebody types
-- them (on a sale, or on their own), with how to reach them, and is offered from then on. A buyer is
-- everyone whose name is the same once capitals and the spaces round it are ignored; the name is kept
-- as it was first written. Sales still carry the name as written, so what buyers owe is worked out
-- exactly as before.
CREATE TABLE buyers (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  name            text NOT NULL CHECK (length(btrim(name)) > 0),
  name_key        text NOT NULL CHECK (length(name_key) > 0),
  contact         text,
  created_by      uuid REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, name_key)
);

-- Buyers already sold to, with the latest contact given.
INSERT INTO buyers (id, organization_id, name, name_key, contact, created_by, created_at)
SELECT DISTINCT ON (organization_id, lower(btrim(destination_other)))
       gen_random_uuid(), organization_id, btrim(destination_other), lower(btrim(destination_other)), buyer_contact, requested_by, requested_at
  FROM stock_out_requests
 WHERE purpose = 'sale' AND btrim(COALESCE(destination_other, '')) <> ''
 ORDER BY organization_id, lower(btrim(destination_other)), requested_at DESC;

ALTER TABLE buyers ENABLE ROW LEVEL SECURITY;
CREATE POLICY buyers_tenant ON buyers
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
GRANT SELECT, INSERT ON buyers TO kawaa_app;
GRANT UPDATE (contact) ON buyers TO kawaa_app;
