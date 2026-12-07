DELETE FROM member_permission_overrides WHERE permission_code = 'drymill.correct';
DELETE FROM role_permissions WHERE permission_code = 'drymill.correct';
DELETE FROM permissions WHERE code = 'drymill.correct';
ALTER TABLE milling_payments DROP COLUMN voided_at, DROP COLUMN voided_by, DROP COLUMN void_reason;
ALTER TABLE milling_lots DROP COLUMN cancelled_at, DROP COLUMN cancelled_by, DROP COLUMN cancel_reason;
DROP INDEX dry_mill_documents_request_uq;
ALTER TABLE dry_mill_documents DROP COLUMN cancelled_at, DROP COLUMN cancelled_by, DROP COLUMN cancel_reason;
ALTER TABLE dry_mill_documents ADD CONSTRAINT dry_mill_documents_request_id_key UNIQUE (request_id);
