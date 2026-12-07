-- How coffee really moves at a washing station, and what it sells for.
--
--   Cherry is weighed in on a load, pulped by machine and dried on beds in the sun.
--   When it is dry it is put in sacks, and the storekeeper records the sacks and the
--   kilos in them. That is bagging: dried coffee enters the stock, and (when the
--   storekeeper knows it) the cherry it came from leaves, so the books do not keep
--   cherry that is long gone and the yield can be seen.
--
--   Coffee goes out in two ways: a transfer to one of the cooperative's own places,
--   or a sale to a buyer, at a price per kg for each grade.
--
-- 'convert' is the ledger's kind for bagging: the dried coffee in (+) and the
-- cherry it came from out (-), in one document.
ALTER TABLE stock_movements
  ADD COLUMN purpose    text CHECK (purpose IN ('transfer', 'sale')), -- set on every out
  ADD COLUMN unit_price numeric(12, 2) CHECK (unit_price >= 0),       -- per kg, on a sale
  ADD COLUMN currency   char(3);                                      -- of that price

-- The earlier checks said what a kind of movement is; they now know about bagging
-- and sales. Dropped by what they say, as their generated names are not promised.
DO $$
DECLARE c record;
BEGIN
  FOR c IN SELECT conname FROM pg_constraint
            WHERE conrelid = 'stock_movements'::regclass AND contype = 'c'
              AND pg_get_constraintdef(oid) ~ '(kind|kg_delta)'
  LOOP
    EXECUTE format('ALTER TABLE stock_movements DROP CONSTRAINT %I', c.conname);
  END LOOP;
END $$;

UPDATE stock_movements SET purpose = 'transfer' WHERE kind = 'out' AND purpose IS NULL;

ALTER TABLE stock_movements
  ADD CONSTRAINT stock_movements_kind_ck CHECK (kind IN ('in', 'out', 'adjust', 'convert')),
  ADD CONSTRAINT stock_movements_sign_ck
    CHECK ((kind = 'in' AND kg_delta > 0) OR (kind = 'out' AND kg_delta < 0) OR kind IN ('adjust', 'convert')),
  ADD CONSTRAINT stock_movements_out_ck CHECK (
    -- A transfer goes to one place: a site of the cooperative, or somewhere named.
    (kind = 'out' AND purpose = 'transfer' AND unit_price IS NULL AND currency IS NULL
       AND ((destination_facility_id IS NOT NULL) <> (destination_other IS NOT NULL)))
    -- A sale goes to a buyer, named, at a price.
    OR (kind = 'out' AND purpose = 'sale' AND unit_price IS NOT NULL AND currency IS NOT NULL
       AND destination_other IS NOT NULL AND destination_facility_id IS NULL)
    OR (kind <> 'out' AND purpose IS NULL AND unit_price IS NULL AND currency IS NULL));
CREATE INDEX stock_movements_sales_idx ON stock_movements (facility_id, moved_at DESC) WHERE purpose = 'sale';
