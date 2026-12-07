-- Permission catalogue (see readme §5) and the default system roles.
-- Organizations may define their own roles later; system roles have organization_id NULL.

INSERT INTO permissions (code, module, description) VALUES
  ('organization.manage',       'organizations', 'Update organization settings'),
  ('facility.read',             'organizations', 'View facilities and collection sites'),
  ('facility.manage',           'organizations', 'Create and update facilities and collection sites'),
  ('member.read',               'identity',      'View organization members'),
  ('member.manage',             'identity',      'Add members and assign roles'),
  ('role.read',                 'identity',      'View roles and their permissions'),
  ('role.manage',               'identity',      'Create and edit organization roles'),
  ('audit.read',                'audit',         'View the audit log'),
  ('farmer.read',               'farmers',       'View farmers and farms'),
  ('farmer.create',             'farmers',       'Register farmers'),
  ('farmer.update',             'farmers',       'Update farmer records'),
  ('farmer.merge',              'farmers',       'Merge duplicate farmer records'),
  ('agent.read',                'agents',        'View field agents'),
  ('agent.manage',              'agents',        'Manage field agents and site assignments'),
  ('session.create',            'sessions',      'Create buying sessions'),
  ('session.open',              'sessions',      'Open sessions and sites'),
  ('session.close',             'sessions',      'Close sites and sessions'),
  ('session.reopen',            'sessions',      'Reopen a closed session'),
  ('pricing.view',              'pricing',       'View coffee prices'),
  ('pricing.create',            'pricing',       'Create price rules'),
  ('pricing.approve',           'pricing',       'Approve price rules'),
  ('collection.create',         'collection',    'Record coffee deliveries'),
  ('collection.verify',         'collection',    'Verify deliveries'),
  ('collection.reverse',        'collection',    'Reverse deliveries'),
  ('transport.pickup',          'transport',     'Record pickups from farmers'),
  ('transport.handover',        'transport',     'Receive transporter handovers at a site'),
  ('transport.rates.manage',    'transport',     'Manage site-based transport rates'),
  ('transport.pay',             'transport',     'Prepare transporter fee payments'),
  ('cash.float.issue',          'finance',       'Issue cash floats to field agents'),
  ('cash.count',                'finance',       'Record agent cash counts'),
  ('cash.reimburse.approve',    'finance',       'Approve agent pre-financing reimbursements'),
  ('quality.inspect',           'quality',       'Record quality inspections'),
  ('quality.approve',           'quality',       'Approve grades and quality results'),
  ('payment.create',            'finance',       'Create farmer payment batches'),
  ('payment.approve',           'finance',       'Approve farmer payment batches'),
  ('payment.execute',           'finance',       'Execute approved payments'),
  ('second_payment.manage',     'finance',       'Prepare end-of-season second payments'),
  ('second_payment.approve',    'finance',       'Approve end-of-season second payments'),
  ('inventory.transfer',        'warehouse',     'Create stock transfers'),
  ('inventory.adjust',          'warehouse',     'Adjust stock'),
  ('export.create',             'export',        'Create shipments and export documents'),
  ('export.approve',            'export',        'Approve shipments');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'organization_admin',      'Organization Administrator', 'Full access within the organization'),
  (gen_random_uuid(), NULL, 'cooperative_admin',       'Cooperative Administrator',  'Cooperative operations, farmers, sessions and prices'),
  (gen_random_uuid(), NULL, 'collection_site_manager', 'Collection Site Manager',    'Site operations, handovers, cash counts and reconciliation'),
  (gen_random_uuid(), NULL, 'field_agent',             'Field Agent',                'Register farmers and collect coffee'),
  (gen_random_uuid(), NULL, 'transporter',             'Transporter',                'Carry coffee from farmers to collection sites'),
  (gen_random_uuid(), NULL, 'quality_inspector',       'Quality Inspector',          'Inspect and grade coffee'),
  (gen_random_uuid(), NULL, 'finance_officer',         'Finance Officer',            'Prepare and execute payments'),
  (gen_random_uuid(), NULL, 'finance_manager',         'Finance Manager',            'Approve payments, prices and reimbursements'),
  (gen_random_uuid(), NULL, 'warehouse_manager',       'Warehouse Manager',          'Inventory and stock movements'),
  (gen_random_uuid(), NULL, 'export_manager',          'Export Manager',             'Shipments and export documents'),
  (gen_random_uuid(), NULL, 'auditor',                 'Auditor',                    'Read-only access including the audit log');

-- organization_admin: every permission.
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r CROSS JOIN permissions p
WHERE r.organization_id IS NULL AND r.code = 'organization_admin';

-- auditor: every read/view permission plus the audit log.
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p
  ON p.code LIKE '%.read' OR p.code LIKE '%.view'
WHERE r.organization_id IS NULL AND r.code = 'auditor';

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('cooperative_admin', ARRAY['facility.read', 'member.read', 'role.read', 'farmer.read', 'farmer.create', 'farmer.update', 'farmer.merge',
                              'agent.read', 'agent.manage', 'session.create', 'session.open', 'session.close', 'pricing.view', 'pricing.create',
                              'collection.verify', 'transport.rates.manage', 'second_payment.manage']),
  ('collection_site_manager', ARRAY['facility.read', 'farmer.read', 'farmer.create', 'farmer.update', 'agent.read', 'pricing.view',
                              'collection.create', 'collection.verify', 'transport.handover', 'cash.count', 'session.close']),
  ('field_agent',         ARRAY['facility.read', 'farmer.read', 'farmer.create', 'pricing.view', 'collection.create', 'transport.handover']),
  ('transporter',         ARRAY['facility.read', 'transport.pickup']),
  ('quality_inspector',   ARRAY['facility.read', 'farmer.read', 'quality.inspect', 'quality.approve']),
  ('finance_officer',     ARRAY['facility.read', 'farmer.read', 'pricing.view', 'payment.create', 'payment.execute', 'cash.float.issue',
                              'cash.count', 'transport.pay', 'second_payment.manage']),
  ('finance_manager',     ARRAY['facility.read', 'farmer.read', 'pricing.view', 'pricing.approve', 'payment.approve', 'cash.reimburse.approve',
                              'second_payment.approve', 'audit.read']),
  ('warehouse_manager',   ARRAY['facility.read', 'inventory.transfer', 'inventory.adjust']),
  ('export_manager',      ARRAY['facility.read', 'inventory.transfer', 'export.create', 'export.approve'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes);
