DELETE FROM member_permission_overrides WHERE permission_code IN (SELECT code FROM permissions WHERE module = 'report cards');
DELETE FROM role_permissions WHERE permission_code IN (SELECT code FROM permissions WHERE module = 'report cards');
DELETE FROM permissions WHERE module = 'report cards';
