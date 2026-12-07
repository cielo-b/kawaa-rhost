DELETE FROM member_permission_overrides WHERE permission_code = 'oversight.traceability.view';
DELETE FROM role_permissions WHERE permission_code = 'oversight.traceability.view';
DELETE FROM permissions WHERE code = 'oversight.traceability.view';
