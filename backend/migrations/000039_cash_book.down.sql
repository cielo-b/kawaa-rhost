DROP TABLE cash_book_entries;
DELETE FROM role_permissions WHERE permission_code IN ('cashbook.record', 'cashbook.view');
DELETE FROM permissions WHERE code IN ('cashbook.record', 'cashbook.view');
UPDATE permissions SET description = 'Approve, reject or cancel an expense somebody else recorded' WHERE code = 'expense.approve';
