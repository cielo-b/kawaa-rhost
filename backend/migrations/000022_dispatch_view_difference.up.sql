-- Who at a washing station may see the sent weight and the difference.
--
-- Weighing there is blind before the load is weighed. This makes it stay that
-- way afterwards for whoever only weighs: seeing what was sent, and so the
-- difference, is its own permission. Washing Station Staff (Receptionist) does
-- not get it by default. To allow one person, give them the extra role below as
-- well; to allow a kind of job, put the permission in a custom role.
--
-- The sending site is unaffected: it is their own weight.
INSERT INTO permissions (code, module, description) VALUES
  ('dispatch.view_difference', 'transport', 'See the sent weight and the difference for loads weighed at a washing station');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'weight_difference_viewer', 'Weight Difference Viewer',
   'Extra role: see the sent weight and the difference at a washing station');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'dispatch.view_difference'
  FROM roles r
 WHERE r.organization_id IS NULL
   AND r.code IN ('organization_admin', 'cooperative_admin', 'washing_station_manager', 'weight_difference_viewer');
