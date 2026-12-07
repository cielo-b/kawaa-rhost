DROP TABLE expenses;
DROP TABLE expense_categories;
DROP TABLE ledger_lines;
DROP FUNCTION ledger_entry_balanced();
DROP TABLE ledger_entries;
DROP TABLE ledger_accounts;
ALTER TABLE organizations DROP COLUMN expense_approval_limit;
DELETE FROM member_roles WHERE role_id IN
  (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'expense_clerk');
DELETE FROM role_permissions WHERE permission_code IN ('expense.record', 'expense.approve', 'expense.view', 'expense.manage', 'ledger.view');
DELETE FROM roles WHERE organization_id IS NULL AND code = 'expense_clerk';
DELETE FROM permissions WHERE code IN ('expense.record', 'expense.approve', 'expense.view', 'expense.manage', 'ledger.view');
