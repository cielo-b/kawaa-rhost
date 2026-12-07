ALTER INDEX farmers_name_trgm_idx RESET (fastupdate);
DROP FUNCTION farmer_duplicate_ids(uuid, text, text, text, uuid);
