DROP TABLE stock_sale_payments;
DELETE FROM role_permissions WHERE permission_code = 'stock.payment.record';
DELETE FROM permissions WHERE code = 'stock.payment.record';
