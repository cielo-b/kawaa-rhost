DELETE FROM role_permissions
 WHERE permission_code = 'transporter.manage'
   AND role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'field_agent');
