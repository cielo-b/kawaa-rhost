-- Who must approve, and how many of them.
--
-- Until now a payment waiting for approval needed one person who holds the permission and did not
-- record it. A Director can now say, for each kind of approval and by amount:
--   * how many different people must approve before it counts (one, two, ...), or all of a list;
--   * who may approve, as a list of people, or anyone who holds the permission when the list is empty.
--
-- A rule is a band: it applies from `min_amount` up to the next band's. With no rule an approval needs
-- one approver, as it always did. Each person's approval is kept (approval_votes), so the record shows who
-- has approved and who is still awaited; one rejection by an allowed person ends it.
CREATE TABLE approval_rules (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  kind            text NOT NULL CHECK (kind IN ('expense', 'cash_out', 'farmer_payment', 'second_payment')),
  min_amount      numeric(14, 2) NOT NULL DEFAULT 0 CHECK (min_amount >= 0),
  required        integer NOT NULL DEFAULT 1 CHECK (required BETWEEN 1 AND 10),
  require_all     boolean NOT NULL DEFAULT false, -- every person on the list, whatever `required` says
  created_by      uuid NOT NULL REFERENCES users (id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, kind, min_amount),
  UNIQUE (id, organization_id)
);

CREATE TABLE approval_rule_approvers (
  rule_id         uuid NOT NULL,
  organization_id uuid NOT NULL,
  user_id         uuid NOT NULL REFERENCES users (id),
  PRIMARY KEY (rule_id, user_id),
  FOREIGN KEY (rule_id, organization_id) REFERENCES approval_rules (id, organization_id) ON DELETE CASCADE
);

CREATE TABLE approval_votes (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  owner_type      text NOT NULL CHECK (owner_type IN ('expense', 'cash_book_entry', 'farmer_run')),
  owner_id        uuid NOT NULL,
  user_id         uuid NOT NULL REFERENCES users (id),
  reason          text,
  voted_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (owner_type, owner_id, user_id) -- nobody approves the same thing twice
);
CREATE INDEX approval_votes_owner_idx ON approval_votes (organization_id, owner_type, owner_id);

ALTER TABLE approval_rules          ENABLE ROW LEVEL SECURITY;
ALTER TABLE approval_rule_approvers ENABLE ROW LEVEL SECURITY;
ALTER TABLE approval_votes          ENABLE ROW LEVEL SECURITY;
CREATE POLICY approval_rules_tenant ON approval_rules
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY approval_rule_approvers_tenant ON approval_rule_approvers
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());
CREATE POLICY approval_votes_tenant ON approval_votes
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, DELETE ON approval_rules, approval_rule_approvers TO kawaa_app;
GRANT SELECT, INSERT ON approval_votes TO kawaa_app;

INSERT INTO permissions (code, module, description) VALUES
  ('approval.manage', 'finance', 'Set how many people must approve a payment, and who may');

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'approval.manage'
FROM roles r
WHERE r.organization_id IS NULL AND r.code = 'organization_admin'
ON CONFLICT DO NOTHING;
