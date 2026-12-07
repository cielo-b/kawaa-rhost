DELETE FROM role_permissions WHERE permission_code = 'approval.manage';
DELETE FROM permissions WHERE code = 'approval.manage';
DROP TABLE approval_votes;
DROP TABLE approval_rule_approvers;
DROP TABLE approval_rules;
