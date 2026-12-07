// Package siteaccess keeps a member's site-scoped roles in step with their
// assignments (field agent at a site, transporter at a site), generates short
// per-organization codes, and provisions logins for new people.
package siteaccess

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/httpx"
)

// NewMember describes a person who needs a login. Exactly how the user and
// membership are created is the identity module's job (see Provisioner).
type NewMember struct {
	Email    string `json:"email" binding:"omitempty,email,max=320"`
	Phone    string `json:"phone" binding:"omitempty,max=32"`
	FullName string `json:"full_name" binding:"omitempty,max=200"`
	Password string `json:"password" binding:"omitempty,min=8,max=256"`
}

// Provisioner finds or creates the user, makes them a member of orgID and
// grants roleCode at each facility. Supplied by the identity module.
type Provisioner func(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, m NewMember, roleCode string, facilityIDs []uuid.UUID) (memberID uuid.UUID, err error)

// Assignment is one period during which a person works at a facility.
type Assignment struct {
	ID           uuid.UUID  `json:"id"`
	FacilityID   uuid.UUID  `json:"facility_id"`
	FacilityCode string     `json:"facility_code"`
	FacilityName string     `json:"facility_name"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at"`
}

// Active reports whether the assignment has not ended.
func (a Assignment) Active() bool { return a.EndedAt == nil }

// NextCode returns the next code for kind within the organization, e.g.
// NextCode(ctx, tx, org, "agent", "A", 4) -> "A0001".
func NextCode(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, kind, prefix string, width int) (string, error) {
	var n int64
	err := tx.QueryRow(ctx,
		`INSERT INTO code_counters (organization_id, kind, last_value) VALUES ($1, $2, 1)
		 ON CONFLICT (organization_id, kind) DO UPDATE SET last_value = code_counters.last_value + 1
		 RETURNING last_value`, orgID, kind).Scan(&n)
	if err != nil {
		return "", err
	}
	s := strconv.FormatInt(n, 10)
	if len(s) < width {
		s = strings.Repeat("0", width-len(s)) + s
	}
	return prefix + s, nil
}

// CheckFacility verifies an active facility of the organization.
func CheckFacility(ctx context.Context, tx pgx.Tx, orgID, facilityID uuid.UUID, field string) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM facilities WHERE id = $1 AND organization_id = $2`, facilityID, orgID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr(field, "facility not found")
	}
	if err != nil {
		return err
	}
	if status != "active" {
		return httpx.FieldErr(field, "facility is inactive")
	}
	return nil
}

func systemRoleID(ctx context.Context, tx pgx.Tx, code string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE code = $1 AND organization_id IS NULL`, code).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("system role %q is missing", code)
	}
	return id, err
}

// GrantSiteRole gives a member a system role at one facility (idempotent).
func GrantSiteRole(ctx context.Context, tx pgx.Tx, orgID, memberID uuid.UUID, roleCode string, facilityID uuid.UUID, newID uuid.UUID) error {
	roleID, err := systemRoleID(ctx, tx, roleCode)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO member_roles (id, organization_id, member_id, role_id, facility_id)
		 VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
		newID, orgID, memberID, roleID, facilityID)
	return err
}

// RevokeSiteRole removes a member's system role at one facility.
func RevokeSiteRole(ctx context.Context, tx pgx.Tx, memberID uuid.UUID, roleCode string, facilityID uuid.UUID) error {
	roleID, err := systemRoleID(ctx, tx, roleCode)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`DELETE FROM member_roles WHERE member_id = $1 AND role_id = $2 AND facility_id = $3`,
		memberID, roleID, facilityID)
	return err
}

// LoadAssignments returns assignments from table (agent_assignments or
// transporter_assignments) for the given owners, keyed by owner id.
// activeOnly limits the result to current assignments.
func LoadAssignments(ctx context.Context, tx pgx.Tx, table, ownerColumn string, ownerIDs []uuid.UUID, activeOnly bool) (map[uuid.UUID][]Assignment, error) {
	out := map[uuid.UUID][]Assignment{}
	if len(ownerIDs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(ownerIDs))
	for _, id := range ownerIDs {
		ids = append(ids, id.String())
	}
	q := `SELECT a.` + ownerColumn + `, a.id, a.facility_id, f.code, f.name, a.started_at, a.ended_at
	        FROM ` + table + ` a JOIN facilities f ON f.id = a.facility_id
	       WHERE a.` + ownerColumn + ` = ANY ($1::uuid[])`
	if activeOnly {
		q += ` AND a.ended_at IS NULL`
	}
	q += ` ORDER BY a.started_at, a.id`
	rows, err := tx.Query(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner uuid.UUID
		var a Assignment
		if err := rows.Scan(&owner, &a.ID, &a.FacilityID, &a.FacilityCode, &a.FacilityName, &a.StartedAt, &a.EndedAt); err != nil {
			return nil, err
		}
		out[owner] = append(out[owner], a)
	}
	return out, rows.Err()
}
