-- The cash book: the accountant's single place to record money coming in and going out, with the
-- reason, for everything that has no workflow of its own (a grant, a loan, a bank deposit, a cash
-- purchase, paying a supplier).
--
-- It posts to the same ledger as everything else. Money that arrives or leaves through a workflow
-- (a buyer's payment, daily labour, an agent's float) shows in the cash book statement too, but is
-- recorded where it happens.
--
-- Cash out above the approval limit the director set for expenses waits for somebody else
-- holding expense.approve, never the person who recorded it; cash in, and cash out within the limit,
-- are posted at once. A wrong entry is cancelled with a reason, which reverses it.
--
--   cashbook.record   record cash in and cash out (whole cooperative)
--   cashbook.view     see the cash book (whole cooperative)
INSERT INTO permissions (code, module, description) VALUES
  ('cashbook.record', 'finance', 'Record cash in and cash out, with the reason'),
  ('cashbook.view',   'finance', 'See the cash book: every movement of cash, bank and mobile money');

UPDATE permissions SET description = 'Approve, reject or cancel an expense or a large cash payment somebody else recorded'
 WHERE code = 'expense.approve';

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('finance_officer',    ARRAY['cashbook.record', 'cashbook.view']),
  ('organization_admin', ARRAY['cashbook.record', 'cashbook.view']),
  ('auditor',            ARRAY['cashbook.view'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes)
ON CONFLICT DO NOTHING;

CREATE TABLE cash_book_entries (
  id              uuid PRIMARY KEY, -- made on the page: a retry never records it twice
  organization_id uuid NOT NULL REFERENCES organizations (id),
  facility_id     uuid,             -- the site it concerns, when there is one
  direction       text NOT NULL CHECK (direction IN ('in', 'out')),
  money_account   text NOT NULL CHECK (money_account IN ('cash', 'bank', 'mobile_money')),
  counter_account uuid NOT NULL,    -- what it was for: the other side of the entry
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  entry_on        date NOT NULL,
  reason          text NOT NULL CHECK (length(btrim(reason)) > 0),
  reference       text,
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  decided_by      uuid REFERENCES users (id), -- empty when posted at once
  decided_at      timestamptz,
  decision_reason text,
  ledger_entry_id uuid REFERENCES ledger_entries (id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (counter_account, organization_id) REFERENCES ledger_accounts (id, organization_id)
);
CREATE INDEX cash_book_entries_idx ON cash_book_entries (organization_id, entry_on DESC);
CREATE INDEX cash_book_entries_status_idx ON cash_book_entries (organization_id, status);

ALTER TABLE cash_book_entries ENABLE ROW LEVEL SECURITY;
CREATE POLICY cash_book_entries_tenant ON cash_book_entries
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT ON cash_book_entries TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason, ledger_entry_id) ON cash_book_entries TO kawaa_app;
