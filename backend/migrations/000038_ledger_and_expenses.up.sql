-- The cooperative's books, and the first thing that posts to them: expenses.
--
-- A ledger is an append-only journal. Every entry has lines that debit and credit accounts and
-- must balance. Nothing is edited or deleted: a mistake is reversed by a second entry that mirrors
-- the first. Other modules post through the same journal as they are built (agent money, labour,
-- transport, sales and buyer receipts, farmer payments).
--
-- Expenses are anything the cooperative spends. Somebody with expense.record records one; if it is
-- within the approval limit the director set it is approved at once, otherwise somebody else
-- with expense.approve decides. Only an approved expense is posted.
--
--   expense.record             record an expense, at a site or for the whole cooperative
--   expense.approve            approve, reject or cancel an expense (never one's own)
--   expense.view               see expenses
--   expense.manage             the categories and the approval limit (whole cooperative)
--   ledger.view                the chart of accounts and the balances
INSERT INTO permissions (code, module, description) VALUES
  ('expense.record',  'finance', 'Record an expense the cooperative paid or owes'),
  ('expense.approve', 'finance', 'Approve, reject or cancel an expense somebody else recorded'),
  ('expense.view',    'finance', 'See the expenses'),
  ('expense.manage',  'finance', 'Set expense categories and the limit above which an expense needs approval'),
  ('ledger.view',     'finance', 'See the chart of accounts and what each account holds');

INSERT INTO roles (id, organization_id, code, name, description) VALUES
  (gen_random_uuid(), NULL, 'expense_clerk', 'Expense Recorder',
   'Records what the cooperative spends; somebody else approves large amounts');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM (VALUES
  ('expense_clerk',      ARRAY['facility.read', 'expense.record', 'expense.view']),
  ('finance_officer',    ARRAY['expense.record', 'expense.approve', 'expense.view', 'ledger.view']),
  ('organization_admin', ARRAY['expense.record', 'expense.approve', 'expense.view', 'expense.manage', 'ledger.view']),
  ('auditor',            ARRAY['expense.view', 'ledger.view'])
) AS grants (role_code, codes)
JOIN roles r ON r.organization_id IS NULL AND r.code = grants.role_code
JOIN permissions p ON p.code = ANY (grants.codes)
ON CONFLICT DO NOTHING;

-- An expense at or under this needs no approval. Empty means every expense needs one.
ALTER TABLE organizations ADD COLUMN expense_approval_limit numeric(14, 2) CHECK (expense_approval_limit >= 0);

CREATE TABLE ledger_accounts (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  code            text NOT NULL,
  name            text NOT NULL,
  kind            text NOT NULL CHECK (kind IN ('asset', 'liability', 'equity', 'income', 'cost', 'expense')),
  system_key      text,              -- the accounts the system posts to by name
  active          boolean NOT NULL DEFAULT true,
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, code),
  UNIQUE (organization_id, system_key),
  UNIQUE (id, organization_id)
);

CREATE TABLE ledger_entries (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  facility_id     uuid,
  session_id      uuid,
  entry_date      date NOT NULL,
  memo            text NOT NULL,
  source_type     text NOT NULL,     -- what caused it, e.g. expense
  source_id       uuid NOT NULL,
  reversal_of     uuid REFERENCES ledger_entries (id),
  created_by      uuid REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  UNIQUE (id, organization_id)
);
CREATE INDEX ledger_entries_source_idx ON ledger_entries (source_type, source_id);
CREATE UNIQUE INDEX ledger_entries_reversal_uq ON ledger_entries (reversal_of) WHERE reversal_of IS NOT NULL;

CREATE TABLE ledger_lines (
  entry_id        uuid NOT NULL,
  organization_id uuid NOT NULL,
  line_no         int NOT NULL,
  account_id      uuid NOT NULL,
  debit           numeric(16, 2) NOT NULL DEFAULT 0 CHECK (debit >= 0),
  credit          numeric(16, 2) NOT NULL DEFAULT 0 CHECK (credit >= 0),
  PRIMARY KEY (entry_id, line_no),
  CHECK ((debit > 0) <> (credit > 0)),
  FOREIGN KEY (entry_id, organization_id) REFERENCES ledger_entries (id, organization_id),
  FOREIGN KEY (account_id, organization_id) REFERENCES ledger_accounts (id, organization_id)
);
CREATE INDEX ledger_lines_account_idx ON ledger_lines (account_id);

-- An entry that does not balance cannot be committed.
CREATE FUNCTION ledger_entry_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (SELECT COALESCE(sum(debit), 0) <> COALESCE(sum(credit), 0) FROM ledger_lines WHERE entry_id = NEW.entry_id) THEN
    RAISE EXCEPTION 'ledger entry % does not balance', NEW.entry_id;
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ledger_lines_balanced AFTER INSERT ON ledger_lines
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_entry_balanced();

CREATE TABLE expense_categories (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  name            text NOT NULL,
  -- cost_of_coffee goes into what the coffee cost; overhead is written off in the period.
  treatment       text NOT NULL CHECK (treatment IN ('overhead', 'cost_of_coffee')),
  account_id      uuid NOT NULL,
  active          boolean NOT NULL DEFAULT true,
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (account_id, organization_id) REFERENCES ledger_accounts (id, organization_id),
  UNIQUE (organization_id, name),
  UNIQUE (id, organization_id)
);

CREATE TABLE expenses (
  id              uuid PRIMARY KEY, -- made on the phone or page: a retry never records it twice
  organization_id uuid NOT NULL REFERENCES organizations (id),
  facility_id     uuid,             -- empty for a cost of the whole cooperative
  session_id      uuid,
  category_id     uuid NOT NULL,
  amount          numeric(14, 2) NOT NULL CHECK (amount > 0),
  incurred_on     date NOT NULL,
  paid_from       text NOT NULL CHECK (paid_from IN ('cash', 'bank', 'mobile_money', 'on_credit')),
  supplier        text,
  receipt_no      text,
  note            text,
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  decided_by      uuid REFERENCES users (id), -- empty when it was within the limit
  decided_at      timestamptz,
  decision_reason text,
  entry_id        uuid REFERENCES ledger_entries (id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (category_id, organization_id) REFERENCES expense_categories (id, organization_id)
);
CREATE INDEX expenses_facility_idx ON expenses (organization_id, facility_id, incurred_on DESC);
CREATE INDEX expenses_status_idx ON expenses (organization_id, status);

ALTER TABLE ledger_accounts    ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_entries     ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_lines       ENABLE ROW LEVEL SECURITY;
ALTER TABLE expense_categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE expenses           ENABLE ROW LEVEL SECURITY;
CREATE POLICY ledger_accounts_tenant ON ledger_accounts
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY ledger_entries_tenant ON ledger_entries
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY ledger_lines_tenant ON ledger_lines
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY expense_categories_tenant ON expense_categories
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY expenses_tenant ON expenses
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

-- The journal is append-only: no UPDATE or DELETE is granted on entries or lines.
GRANT SELECT, INSERT ON ledger_entries TO kawaa_app;
GRANT SELECT, INSERT ON ledger_lines TO kawaa_app;
GRANT SELECT, INSERT ON ledger_accounts TO kawaa_app;
GRANT UPDATE (name, active) ON ledger_accounts TO kawaa_app;
GRANT SELECT, INSERT ON expense_categories TO kawaa_app;
GRANT UPDATE (name, treatment, active) ON expense_categories TO kawaa_app;
GRANT SELECT, INSERT ON expenses TO kawaa_app;
GRANT UPDATE (status, decided_by, decided_at, decision_reason, entry_id) ON expenses TO kawaa_app;
