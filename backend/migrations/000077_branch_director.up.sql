-- The director of one washing station: runs everything done at the station and at the collection sites
-- of its branch. What belongs to the whole cooperative -- its books, its members, its settings -- stays
-- with the Director.
INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'branch_director', 'Branch Director',
   'Directs one washing station and its collection sites: coffee, stock, sales, workers, expenses and prices there');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM roles r JOIN permissions p ON p.code IN (
  'facility.read', 'farmer.read', 'farmer.create', 'farmer.update',
  'agent.read', 'transporter.read', 'role.read', 'pricing.view',
  'pricing.create', 'session.close', 'collection.create', 'collection.verify',
  'collection.reverse', 'transport.handover', 'transport.pickup', 'transport.pay',
  'dispatch.create', 'dispatch.receive', 'dispatch.correct', 'dispatch.view_difference',
  'stock.read', 'stock.move', 'stock.count', 'stock.approve',
  'stock.out.approve', 'stock.price.view', 'stock.price.set', 'stock.payment.record',
  'labour.read', 'labour.attendance.record', 'labour.worker.manage', 'labour.rate.set',
  'labour.close', 'labour.pay', 'expense.view', 'expense.record',
  'expense.approve', 'cash.count', 'cash.float.issue', 'cash.reimburse.approve',
  'payment.create', 'payment.execute', 'quality.inspect', 'quality.approve'
)
 WHERE r.organization_id IS NULL AND r.code = 'branch_director';
