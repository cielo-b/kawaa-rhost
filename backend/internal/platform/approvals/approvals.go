// Package approvals decides how many people must approve something, and who may.
//
// A Director sets rules per kind of approval and by amount (see migration 000046). Each module that has
// something waiting for approval asks here which rule applies to it, records each person's approval, and
// carries out the approval only once enough people have given theirs. With no rule an approval needs one
// person, as it always did.
//
// Who may approve is still decided first by the permission a module checks; a rule's list can only narrow
// that, never widen it.
package approvals

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// The kinds of approval that can have a rule, and the permission each is decided with.
const (
	Expense       = "expense"
	CashOut       = "cash_out"
	FarmerPayment = "farmer_payment"
	SecondPayment = "second_payment"
)

// Permission is what a person must hold to approve this kind at all.
var Permission = map[string]string{
	Expense:       "expense.approve",
	CashOut:       "expense.approve",
	FarmerPayment: "payment.approve",
	SecondPayment: "second_payment.approve",
}

// Rule is one band: from MinCents up, this many people (or all of the list) must approve.
type Rule struct {
	ID       uuid.UUID
	Kind     string
	MinCents int64
	Required int
	All      bool
	// Approvers is who may approve; empty means anyone who holds the permission.
	Approvers []uuid.UUID
}

// Default is the rule when none is set: one approver, anybody who holds the permission.
func Default(kind string) Rule { return Rule{Kind: kind, Required: 1} }

// Allows says whether this person is on the list (or there is no list).
func (r Rule) Allows(user uuid.UUID) bool {
	if len(r.Approvers) == 0 {
		return true
	}
	for _, a := range r.Approvers {
		if a == user {
			return true
		}
	}
	return false
}

// Needed is how many approvals the record needs. The person who recorded it cannot approve it, so with
// "all of the list" they are not counted if they are on it.
func (r Rule) Needed(creator uuid.UUID) int {
	if !r.All {
		return r.Required
	}
	n := 0
	for _, a := range r.Approvers {
		if a != creator {
			n++
		}
	}
	return max(n, 1)
}

// RuleFor finds the band that applies to an amount: the one with the highest start not above it.
func RuleFor(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, kind string, cents int64) (Rule, error) {
	r := Default(kind)
	err := tx.QueryRow(ctx,
		`SELECT id, round(min_amount * 100)::bigint, required, require_all FROM approval_rules
		  WHERE organization_id = $1 AND kind = $2 AND round(min_amount * 100) <= $3
		  ORDER BY min_amount DESC LIMIT 1`, orgID, kind, cents).Scan(&r.ID, &r.MinCents, &r.Required, &r.All)
	if errors.Is(err, pgx.ErrNoRows) {
		return Default(kind), nil
	}
	if err != nil {
		return r, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id FROM approval_rule_approvers WHERE rule_id = $1`, r.ID)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var u uuid.UUID
		if err := rows.Scan(&u); err != nil {
			return r, err
		}
		r.Approvers = append(r.Approvers, u)
	}
	return r, rows.Err()
}

// Count is how many people on the rule's list (or anybody, with no list) have approved.
func Count(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, owner string, id uuid.UUID, r Rule) (int, error) {
	var n int
	var err error
	if len(r.Approvers) == 0 {
		err = tx.QueryRow(ctx, `SELECT count(*)::int FROM approval_votes WHERE organization_id = $1 AND owner_type = $2 AND owner_id = $3`,
			orgID, owner, id).Scan(&n)
	} else {
		err = tx.QueryRow(ctx, `SELECT count(*)::int FROM approval_votes WHERE organization_id = $1 AND owner_type = $2 AND owner_id = $3
			AND user_id = ANY($4::uuid[])`, orgID, owner, id, db.UUIDStrings(r.Approvers)).Scan(&n)
	}
	return n, err
}

// Vote checks the person may approve under the rule and records it. It returns how many approvals the
// record now has and how many it needs; the caller carries the approval out when the first reaches the second.
func Vote(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, owner string, id, user, creator uuid.UUID, r Rule, reason string) (have, needed int, err error) {
	if !r.Allows(user) {
		return 0, 0, httpx.Forbidden("not_an_approver", "You are not one of the people who may approve this.")
	}
	tag, err := tx.Exec(ctx,
		`INSERT INTO approval_votes (id, organization_id, owner_type, owner_id, user_id, reason) VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (owner_type, owner_id, user_id) DO NOTHING`, ids.New(), orgID, owner, id, user, db.NullString(strings.TrimSpace(reason)))
	if err != nil {
		return 0, 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, 0, httpx.Conflict("already_approved", "You have already approved this; it needs somebody else as well.")
	}
	have, err = Count(ctx, tx, orgID, owner, id, r)
	return have, r.Needed(creator), err
}

// MayReject says whether this person may reject under the rule.
func MayReject(r Rule, user uuid.UUID) error {
	if !r.Allows(user) {
		return httpx.Forbidden("not_an_approver", "You are not one of the people who may decide this.")
	}
	return nil
}

// Voter is somebody who has approved.
type Voter struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Contact is somebody who can approve, with the number to reach them on, so whoever is waiting can call.
type Contact struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Phone *string   `json:"phone"`
}

// Scope says where somebody must hold a permission to count as able to approve: at one facility (or
// organization-wide), only organization-wide, or at any scope.
type Scope struct {
	Facility *uuid.UUID
	OrgWide  bool
}

// effectiveGrants is every (member, permission, facility) they hold: what their roles give, less the
// permissions denied to them by name, plus the ones allowed to them across the organization. It is the
// SQL twin of authz.LoadGrants, so a person's exceptions count here as they do everywhere else.
const effectiveGrants = `(
	SELECT mr.member_id, rp.permission_code, mr.facility_id
	  FROM member_roles mr
	  JOIN role_permissions rp ON rp.role_id = mr.role_id
	 WHERE NOT EXISTS (SELECT 1 FROM member_permission_overrides o
	                    WHERE o.member_id = mr.member_id AND o.permission_code = rp.permission_code AND o.effect = 'deny')
	UNION ALL
	SELECT o.member_id, o.permission_code, NULL::uuid
	  FROM member_permission_overrides o WHERE o.effect = 'allow'
)`

// Approvers lists the active members who hold the permission in this scope, so that whoever is waiting
// can call them. Only (when not empty) narrows it to a rule's list, and Exclude leaves out people who
// cannot decide this one: whoever asked for it and anybody who has already approved.
func Approvers(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, perm string, sc Scope, only []uuid.UUID, exclude ...uuid.UUID) ([]Contact, error) {
	rows, err := tx.Query(ctx,
		`SELECT DISTINCT u.id, u.full_name, u.phone
		   FROM organization_members m
		   JOIN users u ON u.id = m.user_id
		   JOIN `+effectiveGrants+` eg ON eg.member_id = m.id
		  WHERE m.organization_id = $1 AND m.status = 'active' AND eg.permission_code = $2
		    AND (($3::uuid IS NULL AND NOT $4) OR eg.facility_id IS NULL OR eg.facility_id = $3::uuid)
		    AND (cardinality($5::uuid[]) = 0 OR u.id = ANY($5::uuid[]))
		    AND NOT (u.id = ANY($6::uuid[]))
		  ORDER BY u.full_name`,
		orgID, perm, sc.Facility, sc.OrgWide, db.UUIDStrings(only), db.UUIDStrings(exclude))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ID, &c.Name, &c.Phone); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Progress is how an approval stands, for the screen: how many are needed and who has given theirs.
type Progress struct {
	Needed int     `json:"needed"`
	Have   int     `json:"have"`
	Voters []Voter `json:"voters"`
	// Allowed is who may approve; empty means anyone who holds the permission.
	Allowed []Voter `json:"allowed"`
	// Approvers is who can be called to approve it now: those who may and have not yet, never the person
	// who recorded it.
	Approvers []Contact `json:"approvers"`
}

// ProgressFor describes a record that is waiting. The amount picks the band; creator is excluded from
// "all of the list".
func ProgressFor(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, kind, owner string, id uuid.UUID, cents int64, creator uuid.UUID) (*Progress, error) {
	r, err := RuleFor(ctx, tx, orgID, kind, cents)
	if err != nil {
		return nil, err
	}
	p := &Progress{Needed: r.Needed(creator), Voters: []Voter{}, Allowed: []Voter{}}
	if len(r.Approvers) > 0 {
		rows, err := tx.Query(ctx, `SELECT u.id, u.full_name FROM users u WHERE u.id = ANY($1::uuid[]) ORDER BY u.full_name`, db.UUIDStrings(r.Approvers))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v Voter
			if err := rows.Scan(&v.ID, &v.Name); err != nil {
				rows.Close()
				return nil, err
			}
			p.Allowed = append(p.Allowed, v)
		}
		rows.Close()
	}
	rows, err := tx.Query(ctx,
		`SELECT u.id, u.full_name FROM approval_votes v JOIN users u ON u.id = v.user_id
		  WHERE v.organization_id = $1 AND v.owner_type = $2 AND v.owner_id = $3 ORDER BY v.voted_at`, orgID, owner, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v Voter
		if err := rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, err
		}
		p.Voters = append(p.Voters, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(r.Approvers) == 0 {
		p.Have = len(p.Voters)
	} else {
		for _, v := range p.Voters {
			if r.Allows(v.ID) {
				p.Have++
			}
		}
	}
	rows.Close()
	skip := []uuid.UUID{creator}
	for _, v := range p.Voters {
		skip = append(skip, v.ID)
	}
	p.Approvers, err = Approvers(ctx, tx, orgID, Permission[kind], Scope{}, r.Approvers, skip...)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func kindName(kind string) (string, error) {
	if _, ok := Permission[kind]; !ok {
		return "", httpx.FieldErr("kind", fmt.Sprintf("must be one of expense, cash_out, farmer_payment, second_payment (not %q).", kind))
	}
	return kind, nil
}
