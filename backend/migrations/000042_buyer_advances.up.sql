-- Money a buyer pays before there is a priced sale to put it against.
--
-- A buyer may pay in advance, before the coffee is ready, sold or priced. Until a sale exists the
-- cooperative owes the buyer either the coffee or the money back, so it is booked as a debt
-- ("Advances from buyers") and not as income. When a sale is priced the accountant applies the advance
-- to it: that is recorded as an ordinary payment on the sale, with method "advance", and moves the
-- money from "Advances from buyers" to what the buyer owes, so the sale shows paid. An advance can be
-- applied to several sales, in parts, and what is left can be refunded.
--
-- Nothing is edited or deleted. A wrong advance is cancelled with a reason (only while nothing has been
-- taken from it); a refund is its own record. The same permission as buyers' payments covers all of it:
-- stock.payment.record, across the whole cooperative.
CREATE TABLE buyer_advances (
  id              uuid PRIMARY KEY, -- made on the page: a retry never records it twice
  organization_id uuid NOT NULL REFERENCES organizations (id),
  buyer           text NOT NULL CHECK (length(btrim(buyer)) > 0),
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  method          text NOT NULL CHECK (method IN ('cash', 'mobile_money', 'bank_transfer', 'cheque')),
  reference       text,
  note            text,
  received_at     timestamptz NOT NULL DEFAULT now(),
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  voided_at       timestamptz,
  voided_by       uuid REFERENCES users (id),
  void_reason     text,
  CHECK ((voided_at IS NULL) = (voided_by IS NULL) AND (voided_at IS NULL) = (void_reason IS NULL))
);
CREATE INDEX buyer_advances_org_idx ON buyer_advances (organization_id, received_at DESC);
CREATE INDEX buyer_advances_buyer_idx ON buyer_advances (organization_id, lower(buyer));

CREATE TABLE buyer_advance_refunds (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  advance_id      uuid NOT NULL REFERENCES buyer_advances (id),
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  method          text NOT NULL CHECK (method IN ('cash', 'mobile_money', 'bank_transfer', 'cheque')),
  reference       text,
  reason          text NOT NULL CHECK (length(btrim(reason)) > 0),
  refunded_at     timestamptz NOT NULL DEFAULT now(),
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX buyer_advance_refunds_advance_idx ON buyer_advance_refunds (advance_id);

-- A payment on a sale may be an advance applied to it. Such a payment brings no money in: it settles
-- what the buyer owes out of what the cooperative holds for them.
ALTER TABLE stock_sale_payments ADD COLUMN advance_id uuid REFERENCES buyer_advances (id);
ALTER TABLE stock_sale_payments DROP CONSTRAINT IF EXISTS stock_sale_payments_method_check;
ALTER TABLE stock_sale_payments ADD CONSTRAINT stock_sale_payments_method_check
  CHECK (method IN ('cash', 'mobile_money', 'bank_transfer', 'cheque', 'advance'));
ALTER TABLE stock_sale_payments ADD CONSTRAINT stock_sale_payments_advance_ck
  CHECK ((method = 'advance') = (advance_id IS NOT NULL));
CREATE INDEX stock_sale_payments_advance_idx ON stock_sale_payments (advance_id) WHERE advance_id IS NOT NULL;

ALTER TABLE buyer_advances        ENABLE ROW LEVEL SECURITY;
ALTER TABLE buyer_advance_refunds ENABLE ROW LEVEL SECURITY;
CREATE POLICY buyer_advances_tenant ON buyer_advances
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY buyer_advance_refunds_tenant ON buyer_advance_refunds
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT ON buyer_advances, buyer_advance_refunds TO kawaa_app;
GRANT UPDATE (voided_at, voided_by, void_reason) ON buyer_advances TO kawaa_app;
