-- A wrong dry mill record is cancelled, never edited or deleted: it stays, with who cancelled it
-- and why, and what it did to stock and to the books is undone beside it.
ALTER TABLE dry_mill_documents
  ADD COLUMN cancelled_at timestamptz, ADD COLUMN cancelled_by uuid REFERENCES users (id), ADD COLUMN cancel_reason text;
-- A transfer whose receipt was cancelled can be received again.
ALTER TABLE dry_mill_documents DROP CONSTRAINT dry_mill_documents_request_id_key;
CREATE UNIQUE INDEX dry_mill_documents_request_uq ON dry_mill_documents (request_id) WHERE cancelled_at IS NULL;
GRANT UPDATE (cancelled_at, cancelled_by, cancel_reason) ON dry_mill_documents TO kawaa_app;

ALTER TABLE milling_lots
  ADD COLUMN cancelled_at timestamptz, ADD COLUMN cancelled_by uuid REFERENCES users (id), ADD COLUMN cancel_reason text;
GRANT UPDATE (cancelled_at, cancelled_by, cancel_reason) ON milling_lots TO kawaa_app;

ALTER TABLE milling_payments
  ADD COLUMN voided_at timestamptz, ADD COLUMN voided_by uuid REFERENCES users (id), ADD COLUMN void_reason text;
GRANT UPDATE (voided_at, voided_by, void_reason) ON milling_payments TO kawaa_app;

INSERT INTO permissions (code, module, description) VALUES
  ('drymill.correct', 'dry mill', 'Cancel a wrong receipt, weighing or client lot of the dry mill');
INSERT INTO role_permissions (role_id, permission_code)
SELECT id, 'drymill.correct' FROM roles WHERE organization_id IS NULL AND code IN ('organization_admin', 'stock_approver');
