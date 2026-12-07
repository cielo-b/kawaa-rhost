DELETE FROM role_permissions
 WHERE permission_code IN ('labour.read', 'labour.pay')
   AND role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'finance_officer');
