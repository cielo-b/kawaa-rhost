-- The administrator of one washing station: adds and looks after the staff of that station and of the
-- collection sites in its branch, and nobody else's.
--
-- Such a manager holds none of the permissions of the people they add, so which roles they may give is
-- said on the role itself: the everyday station jobs. Roles that manage people, direct a station or
-- belong to the whole cooperative stay with whoever manages the organization's users.
ALTER TABLE roles ADD COLUMN station_delegable boolean NOT NULL DEFAULT false;

UPDATE roles SET station_delegable = true
 WHERE organization_id IS NULL AND code IN (
  'washing_station_manager', 'washing_station_staff', 'station_storekeeper', 'station_labour_clerk',
  'collection_site_manager', 'finance_officer', 'sales_manager', 'stock_approver', 'expense_clerk',
  'quality_inspector', 'auditor', 'weight_corrector', 'weight_difference_viewer'
);

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'branch_admin', 'Branch Admin',
   'Adds and manages the staff of one washing station and its collection sites');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN (
  'facility.read', 'member.read', 'member.manage', 'role.read'
)
 WHERE r.organization_id IS NULL AND r.code = 'branch_admin';
