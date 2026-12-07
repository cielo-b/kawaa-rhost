-- When a buyer is to pay for a sale.
--
-- A sale on credit, or paid in parts, needs a date by which the rest is due, so the office can see what
-- is late. It is agreed when the sale is priced, and may be changed afterwards (each change is audited
-- with what it replaced). A sale with no date is simply owed with no date agreed: it is never reported as
-- late, and is listed apart so that it is not forgotten.
ALTER TABLE stock_out_requests ADD COLUMN payment_due_on date;
GRANT UPDATE (payment_due_on) ON stock_out_requests TO kawaa_app;
