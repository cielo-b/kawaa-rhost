DROP TABLE stock_out_request_lines;
DROP TABLE stock_out_requests;
DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'stock_approver');
DELETE FROM role_permissions WHERE permission_code = 'stock.out.approve';
DELETE FROM roles WHERE organization_id IS NULL AND code = 'stock_approver';
DELETE FROM permissions WHERE code = 'stock.out.approve';
