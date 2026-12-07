UPDATE roles SET name = 'Field Agent'                WHERE code = 'field_agent'             AND organization_id IS NULL;
UPDATE roles SET name = 'Finance Officer'            WHERE code = 'finance_officer'         AND organization_id IS NULL;
UPDATE roles SET name = 'Washing Station Staff'      WHERE code = 'washing_station_staff'   AND organization_id IS NULL;
UPDATE roles SET name = 'Washing Station Manager'    WHERE code = 'washing_station_manager' AND organization_id IS NULL;
UPDATE roles SET name = 'Warehouse Manager'          WHERE code = 'warehouse_manager'       AND organization_id IS NULL;
UPDATE roles SET name = 'Organization Administrator' WHERE code = 'organization_admin'      AND organization_id IS NULL;
