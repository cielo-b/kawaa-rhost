DROP TABLE IF EXISTS agent_settlement_items;
DROP TABLE IF EXISTS agent_settlements;
DROP TABLE IF EXISTS agent_commissions;
DROP TABLE IF EXISTS agent_cash_floats;
ALTER TABLE field_agents DROP COLUMN IF EXISTS commission_per_kg;
