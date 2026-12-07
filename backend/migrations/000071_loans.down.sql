DROP TABLE loan_repayments, loans;
DELETE FROM member_permission_overrides WHERE permission_code IN ('loan.view', 'loan.record');
DELETE FROM role_permissions WHERE permission_code IN ('loan.view', 'loan.record');
DELETE FROM permissions WHERE code IN ('loan.view', 'loan.record');
