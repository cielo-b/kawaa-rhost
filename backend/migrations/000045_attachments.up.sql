-- Files attached to a record: the payment slip, the receipt, the signed acknowledgement.
--
-- The file itself is in the object store (MinIO); this row says whose it is and where it is kept. It
-- belongs to one record by type and id, rather than one table per kind of record, so every screen that
-- takes a slip shares one upload and one way of showing it. Rows are added and removed, never edited:
-- a wrong slip is removed (the removal is audited) and the right one attached.
CREATE TABLE attachments (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  owner_type      text NOT NULL CHECK (owner_type IN ('expense', 'cash_book_entry', 'sale_payment', 'buyer_advance', 'farmer_run')),
  owner_id        uuid NOT NULL,
  file_name       text NOT NULL CHECK (length(btrim(file_name)) > 0),
  content_type    text NOT NULL,
  size_bytes      integer NOT NULL CHECK (size_bytes > 0),
  storage_key     text NOT NULL UNIQUE,
  uploaded_by     uuid NOT NULL REFERENCES users (id),
  uploaded_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX attachments_owner_idx ON attachments (organization_id, owner_type, owner_id);

ALTER TABLE attachments ENABLE ROW LEVEL SECURITY;
CREATE POLICY attachments_tenant ON attachments
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, DELETE ON attachments TO kawaa_app;
