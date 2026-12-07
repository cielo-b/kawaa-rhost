DELETE FROM agent_settlement_items WHERE kind = 'own_money_transporter_payment';
ALTER TABLE agent_settlement_items DROP CONSTRAINT agent_settlement_items_kind_check;
ALTER TABLE agent_settlement_items ADD CONSTRAINT agent_settlement_items_kind_check
  CHECK (kind IN ('own_money_delivery', 'own_money_payment', 'commission'));
DROP TABLE IF EXISTS transporter_payments;
