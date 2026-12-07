package identity

// Roles an organization defines for itself.
//
// The seeded roles (organization_id IS NULL) are the platform's and cannot be
// changed here; these are the organization's own, for a job the seeded set does
// not describe. They are ordinary roles in every other way: bundles of
// permissions, grantable per site, and checked by code through permissions
// rather than by name.
//
// The rule that makes this safe is the same one that governs granting a role:
// nobody may put a permission in a role that they do not hold themselves. A
// member manager cannot mint a role with permissions beyond their own and hand
// it to somebody else.

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// CreateRoleInput defines a role for the active organization.
type CreateRoleInput struct {
	Code        string   `json:"code" binding:"required,min=2,max=64"`
	Name        string   `json:"name" binding:"required,min=1,max=100"`
	Description string   `json:"description" binding:"omitempty,max=500"`
	Permissions []string `json:"permissions" binding:"required,min=1,dive,required"`
}

// UpdateRoleInput changes a role the organization defined. The code is not
// editable: member_roles point at the role by id, but reports, exports and the
// field app read the code, so changing it would rewrite history.
type UpdateRoleInput struct {
	Name        *string   `json:"name" binding:"omitempty,min=1,max=100"`
	Description *string   `json:"description" binding:"omitempty,max=500"`
	Permissions *[]string `json:"permissions" binding:"omitempty,min=1,dive,required"`
}

var codePattern = func(code string) bool {
	if len(code) < 2 {
		return false
	}
	for i, r := range code {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		case r == '_' && i > 0:
		default:
			return false
		}
	}
	return true
}

// CreateRole defines a role for the active organization. Needs role.manage
// across the organization.
func (s *Service) CreateRole(ctx context.Context, p *authz.Principal, in CreateRoleInput, m Meta) (*RoleView, error) {
	code := strings.ToLower(strings.TrimSpace(in.Code))
	if !codePattern(code) {
		return nil, &httpx.Error{Status: 422, Code: "validation_failed",
			Detail: "The request body is invalid.",
			Fields: []httpx.FieldError{{Field: "code",
				Message: "use lower-case letters, digits and underscores, starting with a letter"}}}
	}

	var roleID uuid.UUID
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		// A code that a seeded role already uses would shadow it: roleByCode
		// prefers the organization's own, so granting "director" afterwards
		// would silently mean this role instead of the platform's.
		var taken bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM roles WHERE code = $1 AND organization_id IS NULL`, code).
			Scan(&taken); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if taken {
			return &httpx.Error{Status: 422, Code: "role_code_reserved",
				Detail: "A platform role already uses that code.",
				Fields: []httpx.FieldError{{Field: "code", Message: "already used by a platform role"}}}
		}

		if err := checkPermissionsExist(ctx, tx, in.Permissions); err != nil {
			return err
		}
		if err := checkCanGrantPermissions(p.Grants, in.Permissions); err != nil {
			return err
		}

		roleID = ids.New()
		if _, err := tx.Exec(ctx,
			`INSERT INTO roles (id, organization_id, code, name, description, audience)
			 VALUES ($1, $2, $3, $4, $5,
			         (SELECT CASE WHEN type = 'regulator' THEN 'regulator' ELSE 'cooperative' END FROM organizations WHERE id = $2))`,
			roleID, p.OrgID, code, strings.TrimSpace(in.Name), in.Description); err != nil {
			if isUniqueViolation(err) {
				return &httpx.Error{Status: 422, Code: "role_code_taken",
					Detail: "This organization already has a role with that code.",
					Fields: []httpx.FieldError{{Field: "code", Message: "already in use"}}}
			}
			return err
		}
		if err := replacePermissions(ctx, tx, roleID, in.Permissions); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "role.create",
			EntityType: "role", EntityID: roleID,
			Data:      map[string]any{"code": code, "permissions": in.Permissions},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.role(ctx, p, roleID)
}

// UpdateRole changes a role the organization defined. A seeded role is not
// editable: every organization shares it.
func (s *Service) UpdateRole(ctx context.Context, p *authz.Principal, roleID uuid.UUID, in UpdateRoleInput, m Meta) (*RoleView, error) {
	if in.Name == nil && in.Description == nil && in.Permissions == nil {
		return nil, httpx.Unprocessable("nothing_to_change", "Send a name, a description or permissions.")
	}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := ownRole(ctx, tx, p.OrgID, roleID); err != nil {
			return err
		}
		if in.Permissions != nil {
			if err := checkPermissionsExist(ctx, tx, *in.Permissions); err != nil {
				return err
			}
			if err := checkCanGrantPermissions(p.Grants, *in.Permissions); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx,
			`UPDATE roles SET name = COALESCE($2, name), description = COALESCE($3, description)
			  WHERE id = $1`, roleID, in.Name, in.Description); err != nil {
			return err
		}
		if in.Permissions != nil {
			if err := replacePermissions(ctx, tx, roleID, *in.Permissions); err != nil {
				return err
			}
		}
		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "role.update",
			EntityType: "role", EntityID: roleID,
			Data:      map[string]any{"permissions": in.Permissions},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.role(ctx, p, roleID)
}

// DeleteRole removes a role the organization defined, if nobody holds it.
// Taking a role away from people is done by editing them, so that the change
// is visible per person rather than happening to everyone at once.
func (s *Service) DeleteRole(ctx context.Context, p *authz.Principal, roleID uuid.UUID, m Meta) error {
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := ownRole(ctx, tx, p.OrgID, roleID); err != nil {
			return err
		}
		var holders int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM member_roles WHERE role_id = $1`, roleID).Scan(&holders); err != nil {
			return err
		}
		if holders > 0 {
			return httpx.Unprocessable("role_in_use",
				"Somebody still holds this role. Take it off them first.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM roles WHERE id = $1`, roleID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "role.delete",
			EntityType: "role", EntityID: roleID, RequestID: m.RequestID,
		})
	})
}

// ownRole checks the role belongs to this organization, so a seeded role or
// another tenant's is never reachable.
func ownRole(ctx context.Context, tx pgx.Tx, orgID, roleID uuid.UUID) error {
	var own bool
	// COALESCE matters: a seeded role has organization_id NULL, so
	// `organization_id = $2` is NULL rather than false, and scanning NULL into
	// a bool fails — which turned "you may not edit a platform role" into a 500.
	err := tx.QueryRow(ctx,
		`SELECT COALESCE(organization_id = $2, false) FROM roles WHERE id = $1`,
		roleID, orgID).Scan(&own)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("role_not_found", "No such role.")
	}
	if err != nil {
		return err
	}
	if !own {
		return httpx.Unprocessable("role_not_editable",
			"That is a platform role, shared by every organization, so it cannot be changed here.")
	}
	return nil
}

func checkPermissionsExist(ctx context.Context, tx pgx.Tx, codes []string) error {
	rows, err := tx.Query(ctx,
		`SELECT code FROM permissions WHERE code = ANY ($1::text[])`, codes)
	if err != nil {
		return err
	}
	known, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, c := range known {
		have[c] = true
	}
	for _, c := range codes {
		if !have[c] {
			return httpx.Unprocessable("permission_not_found", "No permission with code "+c+".")
		}
	}
	return nil
}

// checkCanGrantPermissions stops a role being built out of permissions its
// author does not hold, which would otherwise be a way around the same check
// on granting a role.
func checkCanGrantPermissions(actor authz.Grants, codes []string) error {
	for _, code := range codes {
		if !actor.HasOrgWide(code) {
			return httpx.Forbidden("privilege_escalation",
				"You cannot put a permission in a role that you do not hold across the organization ("+code+").")
		}
	}
	return nil
}

func replacePermissions(ctx context.Context, tx pgx.Tx, roleID uuid.UUID, codes []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role_id = $1`, roleID); err != nil {
		return err
	}
	for _, code := range codes {
		if _, err := tx.Exec(ctx,
			`INSERT INTO role_permissions (role_id, permission_code) VALUES ($1, $2)
			 ON CONFLICT DO NOTHING`, roleID, code); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) role(ctx context.Context, p *authz.Principal, roleID uuid.UUID) (*RoleView, error) {
	var r RoleView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT r.id, r.code, r.name, r.description, r.organization_id IS NULL, r.assignable,
			        COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code)
			                 FILTER (WHERE rp.permission_code IS NOT NULL), '{}'),
			        r.needs_dry_mill, r.station_delegable
			   FROM roles r LEFT JOIN role_permissions rp ON rp.role_id = r.id
			  WHERE r.id = $1
			  GROUP BY r.id`, roleID).
			Scan(&r.ID, &r.Code, &r.Name, &r.Description, &r.System, &r.Assignable, &r.Permissions, &r.NeedsDryMill, &r.StationDelegable)
	})
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 23505")
}
