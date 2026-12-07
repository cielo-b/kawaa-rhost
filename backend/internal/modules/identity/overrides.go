package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// PermissionOverride is one exception to what a member's roles give. Inherit is not stored: a
// permission with no override simply follows the roles.
type PermissionOverride struct {
	PermissionCode string `json:"permission_code" binding:"required,max=100"`
	Effect         string `json:"effect" binding:"required,oneof=allow deny"`
}

// SetPermissionOverridesInput replaces every override a member has.
type SetPermissionOverridesInput struct {
	Overrides []PermissionOverride `json:"overrides" binding:"required,dive"`
}

// MemberPermissions is what the edit screen starts from: the permissions the member's roles give them,
// and the exceptions set on top. Together they are everything needed to show what they can do, with no
// need for the editor to be allowed to read roles.
type MemberPermissions struct {
	// RolePermissions is every permission their roles give, before any exception.
	RolePermissions []string `json:"role_permissions"`
	// Roles says which role gives which, so the screen can group them and act on one role at a time.
	Roles []RolePermissions    `json:"roles"`
	Items []PermissionOverride `json:"items"`
}

// RolePermissions is one role the member holds, with what it gives.
type RolePermissions struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

// MemberPermissionOverrides lists a member's role permissions and overrides. Needs member.read.
func (s *Service) MemberPermissionOverrides(ctx context.Context, p *authz.Principal, memberID uuid.UUID) (*MemberPermissions, error) {
	res := &MemberPermissions{RolePermissions: []string{}, Roles: []RolePermissions{}, Items: []PermissionOverride{}}
	out := &res.Items
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := memberInOrg(ctx, tx, p.OrgID, memberID); err != nil {
			return err
		}
		if err := seesMember(ctx, tx, p, memberID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT permission_code, effect FROM member_permission_overrides
			  WHERE member_id = $1 ORDER BY permission_code`, memberID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var o PermissionOverride
			if err := rows.Scan(&o.PermissionCode, &o.Effect); err != nil {
				return err
			}
			*out = append(*out, o)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		perms, err := tx.Query(ctx,
			`SELECT DISTINCT rp.permission_code FROM member_roles mr
			   JOIN role_permissions rp ON rp.role_id = mr.role_id
			  WHERE mr.member_id = $1 ORDER BY rp.permission_code`, memberID)
		if err != nil {
			return err
		}
		if res.RolePermissions, err = pgx.CollectRows(perms, pgx.RowTo[string]); err != nil {
			return err
		}
		roleRows, err := tx.Query(ctx,
			`SELECT r.code, r.name,
			        COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code)
			                 FILTER (WHERE rp.permission_code IS NOT NULL), '{}')
			   FROM (SELECT DISTINCT role_id FROM member_roles WHERE member_id = $1) mr
			   JOIN roles r ON r.id = mr.role_id
			   LEFT JOIN role_permissions rp ON rp.role_id = r.id
			  GROUP BY r.id, r.code, r.name ORDER BY r.name`, memberID)
		if err != nil {
			return err
		}
		defer roleRows.Close()
		for roleRows.Next() {
			var rp RolePermissions
			if err := roleRows.Scan(&rp.Code, &rp.Name, &rp.Permissions); err != nil {
				return err
			}
			res.Roles = append(res.Roles, rp)
		}
		return roleRows.Err()
	})
	return res, err
}

// SetMemberPermissionOverrides replaces a member's overrides with exactly the set given. Needs
// member.manage across the organization.
//
// The same guards as changing roles apply: nobody changes their own, and only a Director or whoever may give any role changes a
// Director. An allow is checked against the actor's own grants, so nobody can hand out a permission they
// do not hold (member.grant_any_role lifts that, as it does for roles). A deny is always allowed: it can
// only take something away. organization.manage cannot be allowed here, because that is what makes a
// Director and a Director is made by role, on the audit log.
func (s *Service) SetMemberPermissionOverrides(ctx context.Context, p *authz.Principal, memberID uuid.UUID, in SetPermissionOverridesInput, m Meta) (*MemberPermissions, error) {
	if memberID == p.MemberID {
		return nil, httpx.Unprocessable("cannot_change_own_permissions",
			"You cannot change your own permissions. Ask another administrator.")
	}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := memberInOrg(ctx, tx, p.OrgID, memberID); err != nil {
			return err
		}
		if err := guardDirector(ctx, tx, p, memberID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM member_permission_overrides WHERE member_id = $1 AND organization_id = $2`,
			memberID, p.OrgID); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, o := range in.Overrides {
			if seen[o.PermissionCode] {
				return httpx.Unprocessable("duplicate_override", "The same permission is listed twice.")
			}
			seen[o.PermissionCode] = true

			var known bool
			if err := tx.QueryRow(ctx, `SELECT true FROM permissions WHERE code = $1`, o.PermissionCode).Scan(&known); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return httpx.Unprocessable("permission_not_found", "No permission with code "+o.PermissionCode+".")
				}
				return err
			}
			if o.Effect == "allow" {
				if o.PermissionCode == directorPermission {
					return httpx.Unprocessable("director_by_role",
						"A director is made by giving the Director role, not by a single permission.")
				}
				if !p.Grants.HasOrgWide(grantAnyRole) && !p.Grants.HasOrgWide(o.PermissionCode) {
					return httpx.Forbidden("privilege_escalation",
						"You cannot grant a permission you do not hold ("+o.PermissionCode+").")
				}
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO member_permission_overrides (id, organization_id, member_id, permission_code, effect)
				 VALUES ($1, $2, $3, $4, $5)`,
				ids.New(), p.OrgID, memberID, o.PermissionCode, o.Effect); err != nil {
				return err
			}
		}
		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "member.permissions",
			EntityType: "member", EntityID: memberID,
			Data:      map[string]any{"overrides": in.Overrides},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.MemberPermissionOverrides(ctx, p, memberID)
}

func memberInOrg(ctx context.Context, tx pgx.Tx, orgID, memberID uuid.UUID) error {
	var exists bool
	err := tx.QueryRow(ctx,
		`SELECT true FROM organization_members WHERE id = $1 AND organization_id = $2`,
		memberID, orgID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("member_not_found", "No such member.")
	}
	return err
}
