DROP TABLE labour_day_closures;
DROP TABLE labour_attendance;
DROP TABLE labour_payments;
DROP TABLE labour_workers;
DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'station_labour_clerk');
DELETE FROM role_permissions WHERE permission_code LIKE 'labour.%';
DELETE FROM roles WHERE organization_id IS NULL AND code = 'station_labour_clerk';
DELETE FROM permissions WHERE code LIKE 'labour.%';
