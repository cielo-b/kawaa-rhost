INSERT INTO permissions (code, module, description, audience) VALUES
  ('oversight.traceability.view', 'report cards', 'Traceability: where the coffee went and what was changed', 'regulator');

-- Whoever views oversight gets it, as with the other cards.
INSERT INTO role_permissions (role_id, permission_code)
SELECT rp.role_id, 'oversight.traceability.view' FROM role_permissions rp WHERE rp.permission_code = 'oversight.view'
ON CONFLICT DO NOTHING;
