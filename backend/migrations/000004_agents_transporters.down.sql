DELETE FROM role_permissions WHERE permission_code IN ('transporter.read', 'transporter.manage');
DELETE FROM permissions WHERE code IN ('transporter.read', 'transporter.manage');
DROP TABLE IF EXISTS transporter_assignments;
DROP TABLE IF EXISTS transporters;
DROP TABLE IF EXISTS agent_assignments;
DROP TABLE IF EXISTS field_agents;
DROP TABLE IF EXISTS code_counters;
