-- Fails if the role is still assigned to anyone; remove those assignments first.
DELETE FROM role_permissions
  WHERE role_id IN (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'washing_station_manager');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'washing_station_manager';
