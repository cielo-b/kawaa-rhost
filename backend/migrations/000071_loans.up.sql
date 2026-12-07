-- What the cooperative has borrowed, from whom, and what it has paid back.
CREATE TABLE loans (
  id               uuid PRIMARY KEY, -- made on the page: a retry never records it twice
  organization_id  uuid NOT NULL REFERENCES organizations (id),
  lender           text NOT NULL CHECK (length(btrim(lender)) > 0),
  reference        text,
  principal        numeric(16, 2) NOT NULL CHECK (principal > 0),
  currency         char(3) NOT NULL,
  interest_percent numeric(6, 3) CHECK (interest_percent >= 0 AND interest_percent < 1000), -- a year, as agreed
  received_on      date NOT NULL,
  due_on           date,
  -- Where the money came in; NULL for a loan whose money was already in the books.
  money_account    text CHECK (money_account IN ('cash', 'bank', 'mobile_money')),
  notes            text,
  recorded_by      uuid NOT NULL REFERENCES users (id),
  recorded_at      timestamptz NOT NULL DEFAULT now(),
  cancelled_at     timestamptz,
  cancelled_by     uuid REFERENCES users (id),
  cancel_reason    text,
  UNIQUE (id, organization_id),
  CHECK (due_on IS NULL OR due_on >= received_on)
);
CREATE INDEX loans_org_idx ON loans (organization_id, received_on DESC);

CREATE TABLE loan_repayments (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  loan_id         uuid NOT NULL,
  principal       numeric(16, 2) NOT NULL CHECK (principal >= 0),
  interest        numeric(16, 2) NOT NULL CHECK (interest >= 0),
  method          text NOT NULL CHECK (method IN ('cash', 'bank', 'mobile_money')),
  paid_on         date NOT NULL,
  reference       text,
  recorded_by     uuid NOT NULL REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  voided_at       timestamptz,
  voided_by       uuid REFERENCES users (id),
  void_reason     text,
  CHECK (principal + interest > 0),
  FOREIGN KEY (loan_id, organization_id) REFERENCES loans (id, organization_id)
);
CREATE INDEX loan_repayments_loan_idx ON loan_repayments (loan_id);

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['loans', 'loan_repayments'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I USING (app_is_platform_admin() OR organization_id = app_org_id())
                     WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id())', t || '_tenant', t);
    EXECUTE format('GRANT SELECT, INSERT ON %I TO kawaa_app', t);
  END LOOP;
END $$;
GRANT UPDATE (cancelled_at, cancelled_by, cancel_reason) ON loans TO kawaa_app;
GRANT UPDATE (voided_at, voided_by, void_reason) ON loan_repayments TO kawaa_app;

INSERT INTO permissions (code, module, description) VALUES
  ('loan.view',   'finance', 'View the cooperative''s loans'),
  ('loan.record', 'finance', 'Record loans and what is paid back on them');
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'loan.record' FROM roles r WHERE r.organization_id IS NULL AND r.code IN ('organization_admin', 'finance_officer');
INSERT INTO role_permissions (role_id, permission_code)
SELECT DISTINCT rp.role_id, 'loan.view' FROM role_permissions rp
 WHERE rp.permission_code IN ('ledger.view', 'cashbook.view', 'loan.record')
ON CONFLICT DO NOTHING;
