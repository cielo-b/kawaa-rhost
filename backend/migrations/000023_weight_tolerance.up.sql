-- The weight difference a cooperative allows before a weighing is flagged,
-- set by the cooperative itself.
--
-- It was a percentage only (weight_variance_tolerance_percent), changeable by
-- nobody through the API. A percentage alone is harsh on a small load, where
-- two scales differ by more than 1%, and loose on a big one, so there are now
-- an optional floor and ceiling in kg:
--
--   allowed = percent of the sent weight, at least min_kg, at most max_kg
--
-- Changing it needs weight.tolerance.manage across the organization: Directors
-- have it, and "Weight Limit Manager" is an extra role that gives it to somebody
-- else. Every change is in the audit log with its reason. A change applies to
-- weighings made after it.
ALTER TABLE organizations
  ADD COLUMN weight_variance_min_kg numeric(12, 3) CHECK (weight_variance_min_kg >= 0),
  ADD COLUMN weight_variance_max_kg numeric(12, 3) CHECK (weight_variance_max_kg >= 0),
  ADD CONSTRAINT organizations_weight_variance_limits_check
    CHECK (weight_variance_min_kg IS NULL OR weight_variance_max_kg IS NULL OR weight_variance_min_kg <= weight_variance_max_kg);

-- The limit in kg each weighing was held to, so it can be explained later.
ALTER TABLE dispatches ADD COLUMN allowed_difference_kg numeric(12, 3);
GRANT UPDATE (allowed_difference_kg) ON dispatches TO kawaa_app;
ALTER TABLE weight_variances ADD COLUMN allowed_difference_kg numeric(12, 3);

INSERT INTO permissions (code, module, description) VALUES
  ('weight.tolerance.manage', 'transport', 'Set the weight difference allowed before a weighing is flagged');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'weight_limit_manager', 'Weight Limit Manager',
   'Extra role: set the weight difference allowed before a weighing is flagged');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'weight.tolerance.manage'
  FROM roles r
 WHERE r.organization_id IS NULL AND r.code IN ('organization_admin', 'weight_limit_manager');
