-- How to reach the buyer of a sale, as the storekeeper gave it (a phone or an email). It is kept with
-- the request so a buyer typed once is on the list the next time with their contact, before the sale
-- is even priced.
ALTER TABLE stock_out_requests ADD COLUMN buyer_contact text;
