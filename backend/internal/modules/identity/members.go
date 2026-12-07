package identity

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

type NewUser struct {
	Email    string `json:"email" binding:"omitempty,email,max=320"`
	Phone    string `json:"phone" binding:"omitempty,max=32"`
	FullName string `json:"full_name" binding:"omitempty,max=200"`
	Password string `json:"password" binding:"omitempty,min=8,max=256"`
	// RequireNew refuses to link an existing person: the email or phone must not belong to anybody yet.
	// Appointing an administrator sets it unless the caller said to link them, so a typo or a reused
	// address does not quietly make somebody else's login the administrator of a new organization.
	RequireNew bool `json:"-"`
}

type RoleAssignment struct {
	RoleCode   string     `json:"role_code" binding:"required,max=64"`
	FacilityID *uuid.UUID `json:"facility_id"` // nil = all facilities
}

type ProvisionResult struct {
	MemberID    uuid.UUID
	UserID      uuid.UUID
	UserCreated bool
}

// ProvisionMember finds or creates a user and makes them a member of orgID with
// the given roles. tx must be scoped to orgID (or platform mode).
//
// If actor is non-nil, the roles are checked with checkCanGrant: whoever holds member.grant_any_role
// (the Director and the cooperative administrator) may give any role, and anybody else only roles
// made of permissions they hold themselves.
func (s *Service) ProvisionMember(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, u NewUser, roles []RoleAssignment, actor authz.Grants) (ProvisionResult, error) {
	var res ProvisionResult
	email := NormalizeEmail(u.Email)
	phone := ""
	if u.Phone != "" {
		p, ok := NormalizePhone(u.Phone)
		if !ok {
			return res, &httpx.Error{Status: 422, Code: "validation_failed", Detail: "The request body is invalid.",
				Fields: []httpx.FieldError{{Field: "phone", Message: "must be a valid phone number"}}}
		}
		phone = p
	}
	if email == "" && phone == "" {
		return res, httpx.Unprocessable("identifier_required", "An email or a phone number is required.")
	}
	if len(roles) == 0 {
		return res, httpx.Unprocessable("roles_required", "At least one role is required.")
	}

	// Find the user. Email and phone could belong to two different people.
	rows, err := tx.Query(ctx,
		`SELECT id FROM users WHERE ($1 <> '' AND email = $1) OR ($2 <> '' AND phone = $2)`, email, phone)
	if err != nil {
		return res, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return res, err
	}
	switch len(found) {
	case 0:
		if u.FullName == "" || u.Password == "" {
			return res, httpx.Unprocessable("new_user_details_required", "full_name and password are required to create a new user.")
		}
		hash, err := auth.HashPassword(u.Password)
		if err != nil {
			return res, err
		}
		res.UserID = ids.New()
		res.UserCreated = true
		if _, err := tx.Exec(ctx,
			`INSERT INTO users (id, email, phone, full_name, password_hash) VALUES ($1, $2, $3, $4, $5)`,
			res.UserID, db.NullString(email), db.NullString(phone), u.FullName, hash); err != nil {
			return res, err
		}
	case 1:
		if u.RequireNew {
			var name string
			if err := tx.QueryRow(ctx, `SELECT full_name FROM users WHERE id = $1`, found[0]).Scan(&name); err != nil {
				return res, err
			}
			return res, httpx.Conflict("user_exists",
				"That email or phone number already belongs to "+name+". Use another, or choose to appoint that person.")
		}
		res.UserID = found[0] // existing user: their name and password are left unchanged
	default:
		return res, httpx.Conflict("identifier_conflict", "The email and phone number belong to different users.")
	}

	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM organization_members WHERE organization_id = $1 AND user_id = $2)`,
		orgID, res.UserID).Scan(&exists); err != nil {
		return res, err
	}
	if exists {
		return res, httpx.Conflict("already_member", "This user is already a member of the organization.")
	}
	res.MemberID = ids.New()
	if _, err := tx.Exec(ctx,
		`INSERT INTO organization_members (id, organization_id, user_id) VALUES ($1, $2, $3)`,
		res.MemberID, orgID, res.UserID); err != nil {
		return res, err
	}

	for _, ra := range roles {
		var roleID uuid.UUID
		err := tx.QueryRow(ctx,
			`SELECT r.id FROM roles r WHERE r.code = $1 AND (r.organization_id = $2 OR r.organization_id IS NULL)
			    AND `+roleFits("r", "$2")+`
			  ORDER BY r.organization_id NULLS LAST LIMIT 1`, ra.RoleCode, orgID).Scan(&roleID)
		if errors.Is(err, pgx.ErrNoRows) {
			return res, httpx.Unprocessable("unknown_role", "Unknown role: "+ra.RoleCode)
		}
		if err != nil {
			return res, err
		}
		if actor != nil {
			if err := checkCanGrant(ctx, tx, actor, roleID, ra.FacilityID); err != nil {
				return res, err
			}
		}
		if err := checkRoleSite(ctx, tx, orgID, roleID, ra.FacilityID); err != nil {
			return res, err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO member_roles (id, organization_id, member_id, role_id, facility_id) VALUES ($1, $2, $3, $4, $5)`,
			ids.New(), orgID, res.MemberID, roleID, ra.FacilityID); err != nil {
			return res, err
		}
	}
	return res, nil
}

// directorPermission is what marks a Director: whoever holds it across the organization runs the
// cooperative. It is what separates a Director from everybody who manages people below one.
const directorPermission = "organization.manage"

// isDirector says the caller holds the Director's permission across the whole organization.
func isDirector(g authz.Grants) bool { return g.HasOrgWide(directorPermission) }

// grantAnyRole is the permission to give any role to anyone, the Director's included. The Director and
// the cooperative administrator hold it. Everybody else who manages people, such as somebody given
// member.manage in a custom role, is held to the rule below.
const grantAnyRole = "member.grant_any_role"

// checkCanGrant decides whether the actor may give a role.
//
// Whoever holds member.grant_any_role may give any role: the cooperative administrator is there to set
// up the cooperative's staff, who hold permissions the administrator does not, and the Director may
// name another Director. What such a person cannot do is give roles to themselves (SetMemberRoles
// refuses that), so nobody makes themselves a Director: somebody else has to, and it is on the audit log.
//
// Everybody else must already hold every permission in the role, at the same scope, so a member manager
// cannot grant more access than they have.
func checkCanGrant(ctx context.Context, tx pgx.Tx, actor authz.Grants, roleID uuid.UUID, facility *uuid.UUID) error {
	if actor.HasOrgWide(grantAnyRole) {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT permission_code FROM role_permissions WHERE role_id = $1`, roleID)
	if err != nil {
		return err
	}
	perms, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, perm := range perms {
		ok := actor.HasOrgWide(perm)
		if facility != nil {
			ok = actor.HasAt(perm, *facility)
		}
		if !ok {
			return httpx.Forbidden("privilege_escalation", "You cannot grant a role with permissions you do not hold ("+perm+").")
		}
	}
	return nil
}

// guardDirector stops an ordinary member manager from changing a Director: suspending them, editing how
// they sign in, or changing their roles or permissions. Without it, whoever manages people could lock a
// Director out, or change their email and take the account over.
//
// Whoever holds member.grant_any_role (the cooperative administrator, as well as the Director) may change
// a Director too: they already give any role to anyone, the Director's included, so the guard on a
// Director would only be a step they can already take around. Every such change is on the audit log.
func guardDirector(ctx context.Context, tx pgx.Tx, p *authz.Principal, memberID uuid.UUID) error {
	// Every change to a member comes through here, so this is also where a site's manager is held to
	// their own people.
	if err := reachesMember(ctx, tx, p, memberID); err != nil {
		return err
	}
	if isDirector(p.Grants) || p.Grants.HasOrgWide(grantAnyRole) {
		return nil
	}
	var director bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM member_roles mr JOIN role_permissions rp ON rp.role_id = mr.role_id
		                 WHERE mr.organization_id = $1 AND mr.member_id = $2 AND rp.permission_code = $3)`,
		p.OrgID, memberID, directorPermission).Scan(&director); err != nil {
		return err
	}
	if director {
		return httpx.Forbidden("director_protected", "Only a director, or an administrator who can give any role, can change a director.")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Members API
// ---------------------------------------------------------------------------

type MemberRoleView struct {
	RoleID uuid.UUID `json:"role_id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	// FacilityID is null when the role applies across the organization.
	FacilityID *uuid.UUID `json:"facility_id"`
	// FacilityName names that site, so a caller does not need a second request
	// to /facilities to show it. Null whenever FacilityID is.
	FacilityName *string `json:"facility_name"`
}

type MemberView struct {
	ID        uuid.UUID        `json:"id"`
	UserID    uuid.UUID        `json:"user_id"`
	FullName  string           `json:"full_name"`
	Email     *string          `json:"email"`
	Phone     *string          `json:"phone"`
	Status    string           `json:"status"`
	Roles     []MemberRoleView `json:"roles"`
	CreatedAt time.Time        `json:"created_at"`
	// TwoFactorEnabled and TwoFactorRequired are the person's, not the organization's.
	TwoFactorEnabled  bool `json:"two_factor_enabled"`
	TwoFactorRequired bool `json:"two_factor_required"`
	// LockedUntil is set while wrong passwords have the account locked.
	LockedUntil *time.Time `json:"locked_until"`
	// Manageable says the caller's member.manage reaches this person.
	Manageable bool `json:"manageable"`
}

const memberSelect = `
SELECT m.id, m.user_id, u.full_name, u.email, u.phone, m.status, m.created_at, u.totp_enabled, u.totp_required,
       CASE WHEN u.locked_until > now() THEN u.locked_until END
  FROM organization_members m JOIN users u ON u.id = m.user_id`

func (s *Service) ListMembers(ctx context.Context, p *authz.Principal, page httpx.Page) (httpx.List[MemberView], error) {
	var members []MemberView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		all, sites := p.Grants.FacilityScope(memberRead)
		rows, err := tx.Query(ctx, memberSelect+`
		  WHERE m.organization_id = $1 AND ($2::uuid IS NULL OR m.id < $2)
		    AND ($4 OR m.id = $5 OR `+worksOnlyAt("$6")+`)
		  ORDER BY m.id DESC LIMIT $3`, p.OrgID, page.After, page.Limit+1, all, p.MemberID, db.UUIDStrings(sites))
		if err != nil {
			return err
		}
		if members, err = collectMembers(rows); err != nil {
			return err
		}
		if err := markManageable(ctx, tx, p, members); err != nil {
			return err
		}
		return attachRoles(ctx, tx, members)
	})
	return httpx.NewList(members, page.Limit, func(m MemberView) uuid.UUID { return m.ID }), err
}

// ListOrganizationMembers returns one organization's members, for an
// administrator above it. The caller must already have been checked as a
// platform administrator in platform mode (authz.RequirePlatformAdmin), which
// is also what turns on the row-level-security bypass this relies on.
//
// Read-only on purpose: adding and changing members is the organization's own
// job. A missing organization is 404 rather than an empty list, so the two are
// distinguishable, and the caller is a platform administrator who may see every
// organization anyway.
func (s *Service) ListOrganizationMembers(ctx context.Context, p *authz.Principal, orgID uuid.UUID, page httpx.Page) (httpx.List[MemberView], error) {
	var members []MemberView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM organizations WHERE id = $1`, orgID).Scan(&exists); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("organization_not_found", "No such organization.")
			}
			return err
		}
		rows, err := tx.Query(ctx, memberSelect+`
		  WHERE m.organization_id = $1 AND ($2::uuid IS NULL OR m.id < $2)
		  ORDER BY m.id DESC LIMIT $3`, orgID, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		if members, err = collectMembers(rows); err != nil {
			return err
		}
		return attachRoles(ctx, tx, members)
	})
	return httpx.NewList(members, page.Limit, func(m MemberView) uuid.UUID { return m.ID }), err
}

// EditMemberInput changes a member's details. Every field is optional; only
// the ones sent are touched.
type EditMemberInput struct {
	FullName *string `json:"full_name" binding:"omitempty,min=1,max=200"`
	// "" clears the address. The pair is checked after: a person must keep at
	// least one way to sign in.
	Email *string `json:"email" binding:"omitempty,max=320"`
	Phone *string `json:"phone" binding:"omitempty,max=32"`
}

// EditMember changes the person behind a membership: their name and how they
// sign in. Needs member.manage across the organization.
//
// These live on `users`, not on the membership, so the change follows them into
// every organization they belong to — there is one person and one login behind
// all of them. That is why it refuses to leave them with neither an email nor a
// phone: it would be a login nobody could ever use again.
func (s *Service) EditMember(ctx context.Context, p *authz.Principal, memberID uuid.UUID, in EditMemberInput, m Meta) (*MemberView, error) {
	if in.FullName == nil && in.Email == nil && in.Phone == nil {
		return nil, httpx.Unprocessable("nothing_to_change", "Send a name, an email or a phone number.")
	}

	var email, phone *string
	if in.Email != nil {
		if normalized := NormalizeEmail(*in.Email); normalized != "" {
			email = &normalized
		} else {
			empty := ""
			email = &empty
		}
	}
	if in.Phone != nil {
		if strings.TrimSpace(*in.Phone) == "" {
			empty := ""
			phone = &empty
		} else {
			normalized, ok := NormalizePhone(*in.Phone)
			if !ok {
				return nil, &httpx.Error{Status: 422, Code: "validation_failed",
					Detail: "The request body is invalid.",
					Fields: []httpx.FieldError{{Field: "phone", Message: "must be a valid phone number"}}}
			}
			phone = &normalized
		}
	}

	if err := s.checkOwnAccount(ctx, p, memberID); err != nil {
		return nil, err
	}

	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var userID uuid.UUID
		if err := tx.QueryRow(ctx,
			`SELECT user_id FROM organization_members WHERE id = $1 AND organization_id = $2`,
			memberID, p.OrgID).Scan(&userID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("member_not_found", "No such member.")
			}
			return err
		}

		if err := guardDirector(ctx, tx, p, memberID); err != nil {
			return err
		}

		// NULLIF turns a cleared field into NULL, and COALESCE leaves anything
		// not sent exactly as it was.
		var newEmail, newPhone *string
		if err := tx.QueryRow(ctx,
			`UPDATE users SET
			   full_name = COALESCE($2, full_name),
			   email     = CASE WHEN $3::text IS NULL THEN email ELSE NULLIF($3, '') END,
			   phone     = CASE WHEN $4::text IS NULL THEN phone ELSE NULLIF($4, '') END,
			   updated_at = now()
			  WHERE id = $1
			  RETURNING email, phone`,
			userID, in.FullName, email, phone).Scan(&newEmail, &newPhone); err != nil {
			return err
		}
		if newEmail == nil && newPhone == nil {
			return httpx.Unprocessable("identifier_required",
				"Keep an email or a phone number, or they could never sign in again.")
		}

		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "member.edit",
			EntityType: "member", EntityID: memberID,
			Data:      map[string]any{"fields": changedFields(in)},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.organizationMember(ctx, p, p.OrgID, memberID)
}

func changedFields(in EditMemberInput) []string {
	var fields []string
	if in.FullName != nil {
		fields = append(fields, "full_name")
	}
	if in.Email != nil {
		fields = append(fields, "email")
	}
	if in.Phone != nil {
		fields = append(fields, "phone")
	}
	return fields
}

// SetMemberRolesInput replaces every role a member holds.
type SetMemberRolesInput struct {
	Roles []RoleAssignment `json:"roles" binding:"required"`
}

// SetMemberRoles replaces a member's roles with exactly the set given. Needs
// member.manage across the organization.
//
// Replace rather than add and remove: the dashboard shows the whole set and
// saves the whole set, so there is no order in which two concurrent edits can
// leave a half-applied mixture.
//
// The actor's own grants are checked for every role, the same rule creation
// follows, so a member manager cannot grant permissions they do not hold
// themselves. An empty set is allowed and leaves someone with no permissions —
// still a member, able to sign in, able to do nothing.
func (s *Service) SetMemberRoles(ctx context.Context, p *authz.Principal, memberID uuid.UUID, in SetMemberRolesInput, m Meta) (*MemberView, error) {
	// Taking away your own roles could take away member.manage with them.
	if memberID == p.MemberID {
		return nil, httpx.Unprocessable("cannot_change_own_roles",
			"You cannot change your own roles. Ask another administrator.")
	}

	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM organization_members WHERE id = $1 AND organization_id = $2`,
			memberID, p.OrgID).Scan(&exists); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("member_not_found", "No such member.")
			}
			return err
		}

		if err := guardDirector(ctx, tx, p, memberID); err != nil {
			return err
		}
		// Left with no role, somebody would belong to no station and be out of its manager's reach.
		if len(in.Roles) == 0 && !p.Grants.HasOrgWide(memberManage) {
			return httpx.Unprocessable("roles_required", "At least one role is required. Suspend them instead.")
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM member_roles WHERE member_id = $1 AND organization_id = $2`,
			memberID, p.OrgID); err != nil {
			return err
		}

		seen := map[string]bool{}
		for _, ra := range in.Roles {
			roleID, assignable, err := roleByCode(ctx, tx, p.OrgID, ra.RoleCode)
			if err != nil {
				return err
			}
			if !assignable {
				return httpx.Unprocessable("role_not_assignable",
					"The "+ra.RoleCode+" role is granted with its own profile and cannot be given by hand.")
			}
			key := ra.RoleCode + "@"
			if ra.FacilityID != nil {
				key += ra.FacilityID.String()
			}
			if seen[key] {
				return httpx.Unprocessable("duplicate_role",
					"The same role is listed twice for the same place.")
			}
			seen[key] = true

			if err := checkMayAssign(ctx, tx, p.Grants, roleID, ra.FacilityID); err != nil {
				return err
			}
			if err := checkRoleSite(ctx, tx, p.OrgID, roleID, ra.FacilityID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO member_roles (id, organization_id, member_id, role_id, facility_id)
				 VALUES ($1, $2, $3, $4, $5)`,
				ids.New(), p.OrgID, memberID, roleID, ra.FacilityID); err != nil {
				return err
			}
		}

		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "member.roles",
			EntityType: "member", EntityID: memberID,
			Data:      map[string]any{"roles": in.Roles},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.organizationMember(ctx, p, p.OrgID, memberID)
}

// fitsOrganization is the SQL saying that the role or permission aliased t belongs to the kind of
// organization named by the parameter: a regulator has its own, and every other kind shares the
// cooperative's. Where the parameter names no organization (platform mode) everything fits.
func fitsOrganization(t, param string) string {
	return `NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id = ` + param + ` AND ` + t + `.audience <> 'both'
		AND (` + t + `.audience = 'regulator') <> (o.type = 'regulator'))`
}

// checkRoleSite holds a dry mill role to a dry mill. Given for the whole organization, its stock
// permissions would reach every washing station, and its holder would be shown their stock.
func checkRoleSite(ctx context.Context, tx pgx.Tx, orgID, roleID uuid.UUID, facility *uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx,
		`SELECT NOT r.needs_dry_mill OR EXISTS (SELECT 1 FROM facilities f WHERE f.id = $3 AND f.organization_id = $2 AND f.type = 'dry_mill')
		   FROM roles r WHERE r.id = $1`, roleID, orgID, facility).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.Unprocessable("dry_mill_site_required",
			"This role is given at a dry mill: choose the dry mill site it is for. Add one under Sites if there is none.")
	}
	// A branch director or admin belongs to one station. Given for the whole organization it would reach them all.
	if err := tx.QueryRow(ctx,
		`SELECT r.organization_id IS NOT NULL OR r.code NOT IN ('branch_director', 'branch_admin')
		        OR EXISTS (SELECT 1 FROM facilities f WHERE f.id = $3 AND f.organization_id = $2 AND f.type = 'washing_station')
		   FROM roles r WHERE r.id = $1`, roleID, orgID, facility).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.Unprocessable("washing_station_required",
			"A branch director or branch admin is given at a washing station: choose the station.")
	}
	return nil
}

// roleFits is fitsOrganization for a role, which may also need the organization to have a dry mill.
func roleFits(t, param string) string {
	return fitsOrganization(t, param) + ` AND (NOT ` + t + `.needs_dry_mill OR NOT EXISTS
		(SELECT 1 FROM organizations o WHERE o.id = ` + param + ` AND NOT o.has_dry_mill))`
}

// roleByCode finds a role usable by this organization: its own, or a system one.
func roleByCode(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, code string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	var assignable bool
	err := tx.QueryRow(ctx,
		`SELECT r.id, r.assignable FROM roles r
		  WHERE r.code = $1 AND (r.organization_id = $2 OR r.organization_id IS NULL)
		    AND `+roleFits("r", "$2")+`
		  ORDER BY r.organization_id NULLS LAST LIMIT 1`, code, orgID).Scan(&id, &assignable)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, httpx.Unprocessable("role_not_found", "No role with code "+code+".")
	}
	return id, assignable, err
}

// UpdateMemberInput changes a member's standing in the organization.
type UpdateMemberInput struct {
	Status string `json:"status" binding:"required,oneof=active suspended"`
	Reason string `json:"reason" binding:"omitempty,max=1000"`
}

// SetMemberStatus suspends a member of the active organization, or puts them
// back. Needs member.manage across the organization.
//
// Suspending takes effect on their next request: authz.LoadGrants treats a
// member who is not active as not a member at all. Their login is deliberately
// left alone — a suspension is from this organization, and the same person may
// be a member of others, so ending their sessions would reach further than the
// decision does.
//
// The 'removed' status the column allows is not reachable here. Suspending is
// reversible and keeps the record; removal is neither, and nothing yet says
// what should happen to the deliveries, payments and assignments that name
// them.
func (s *Service) SetMemberStatus(ctx context.Context, p *authz.Principal, memberID uuid.UUID, in UpdateMemberInput, m Meta) (*MemberView, error) {
	// Suspending yourself would take away the permission needed to undo it.
	//
	// This one check is also what keeps an organization from locking itself out
	// of managing its people: the route needs member.manage across the whole
	// organization (authz.RequireOrgWide) and LoadGrants only grants it to an
	// active member, so whoever suspends someone is themselves an active
	// member manager who is still there afterwards. At least one always remains.
	if memberID == p.MemberID {
		return nil, httpx.Unprocessable("cannot_change_own_status",
			"You cannot change your own membership. Ask another administrator.")
	}

	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var was string
		if err := tx.QueryRow(ctx,
			`SELECT status FROM organization_members WHERE id = $1 AND organization_id = $2`,
			memberID, p.OrgID).Scan(&was); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("member_not_found", "No such member.")
			}
			return err
		}
		if err := guardDirector(ctx, tx, p, memberID); err != nil {
			return err
		}
		if was == "removed" {
			return httpx.Unprocessable("member_removed", "That member has been removed.")
		}
		if was == in.Status {
			return nil // Already there; say so by returning the member unchanged.
		}

		if _, err := tx.Exec(ctx,
			`UPDATE organization_members SET status = $3, updated_at = now()
			  WHERE id = $1 AND organization_id = $2`, memberID, p.OrgID, in.Status); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{
			OrgID: p.OrgID, ActorID: p.UserID, Action: "member.status",
			EntityType: "member", EntityID: memberID,
			Data:      map[string]any{"from": was, "to": in.Status, "reason": in.Reason},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.organizationMember(ctx, p, p.OrgID, memberID)
}

// AppointAdminInput appoints an administrator for an organization.
type AppointAdminInput struct {
	Email    string `json:"email" binding:"omitempty,email,max=320"`
	Phone    string `json:"phone" binding:"omitempty,max=32"`
	FullName string `json:"full_name" binding:"required,max=200"`
	Password string `json:"password" binding:"omitempty,min=8,max=256"`
	// LinkExisting appoints a person who already has a login; without it, an address that is taken is refused.
	LinkExisting bool `json:"link_existing"`
}

// AdminRoleFor is the role the platform gives the administrator it makes for an organization of this
// type: one who manages the organization's users. A cooperative's Org Admin appoints its Director.
func AdminRoleFor(orgType string) string {
	if orgType == "regulator" {
		return "regulator_admin"
	}
	return "user_admin"
}

// AppointOrganizationAdmin gives an organization a new administrator, for an
// administrator above it. The caller must already have been checked as a system
// or national administrator in platform mode (authz.RequireAdminTier).
//
// This exists because an organization whose only administrator is gone cannot
// appoint another: POST /members needs member.manage inside that organization,
// and nobody holds it. Without this the cooperative is locked out for good.
//
// The role is the administrator role of the organization's type (the Director, or the
// regulator administrator), the same role POST /organizations gives the first administrator. No other role can be granted here: adding
// ordinary staff is the organization's own job, and keeping this to one role
// keeps the write the tier above can make as small as the reason for it.
//
// ProvisionMember is called with a nil actor, so no escalation check runs. That
// is deliberate and safe only because of the route guard: an administrator
// above an organization is a member of none and holds no grants at all, so an
// escalation check would compare against an empty set and refuse everything.
func (s *Service) AppointOrganizationAdmin(ctx context.Context, p *authz.Principal, orgID uuid.UUID, in AppointAdminInput, m Meta) (*MemberView, error) {
	if in.Email == "" && in.Phone == "" {
		return nil, httpx.Unprocessable("identifier_required",
			"Give an email or a phone number so they can sign in.")
	}

	var memberID uuid.UUID
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var name, orgType string
		if err := tx.QueryRow(ctx,
			`SELECT name, type FROM organizations WHERE id = $1`, orgID).Scan(&name, &orgType); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("organization_not_found", "No such organization.")
			}
			return err
		}
		res, err := s.ProvisionMember(ctx, tx, orgID,
			NewUser{Email: in.Email, Phone: in.Phone, FullName: in.FullName, Password: in.Password, RequireNew: !in.LinkExisting},
			[]RoleAssignment{{RoleCode: AdminRoleFor(orgType)}}, nil)
		if err != nil {
			return err
		}
		memberID = res.MemberID
		// A write into another tenant by the tier above it, so the audit entry
		// is the record of who reached in and why.
		return audit.Write(ctx, tx, audit.Entry{
			OrgID: orgID, ActorID: p.UserID, Action: "organization.administrator.appoint",
			EntityType: "member", EntityID: res.MemberID,
			Data:      map[string]any{"organization": name, "role": AdminRoleFor(orgType)},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.organizationMember(ctx, p, orgID, memberID)
}

// organizationMember reads one member back, for the tier above the organization.
func (s *Service) organizationMember(ctx context.Context, p *authz.Principal, orgID, memberID uuid.UUID) (*MemberView, error) {
	var member MemberView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, memberSelect+`
		  WHERE m.organization_id = $1 AND m.id = $2`, orgID, memberID)
		if err != nil {
			return err
		}
		members, err := collectMembers(rows)
		if err != nil {
			return err
		}
		if len(members) == 0 {
			return httpx.NotFound("member_not_found", "No such member.")
		}
		if err := attachRoles(ctx, tx, members); err != nil {
			return err
		}
		if err := markManageable(ctx, tx, p, members); err != nil {
			return err
		}
		member = members[0]
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &member, nil
}

type AddMemberInput struct {
	NewUser
	Roles []RoleAssignment `json:"roles" binding:"required,min=1,dive"`
}

func (s *Service) AddMember(ctx context.Context, p *authz.Principal, in AddMemberInput, m Meta) (*MemberView, error) {
	var view *MemberView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var res ProvisionResult
		var err error
		if p.Grants.HasOrgWide(memberManage) {
			res, err = s.ProvisionMember(ctx, tx, p.OrgID, in.NewUser, in.Roles, p.Grants)
		} else {
			res, err = s.provisionAtSite(ctx, tx, p, in)
		}
		if err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "member.add",
			EntityType: "organization_member", EntityID: res.MemberID,
			Data: map[string]any{"user_id": res.UserID, "user_created": res.UserCreated, "roles": in.Roles}, RequestID: m.RequestID}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, memberSelect+` WHERE m.id = $1`, res.MemberID)
		if err != nil {
			return err
		}
		members, err := collectMembers(rows)
		if err != nil {
			return err
		}
		if err := attachRoles(ctx, tx, members); err != nil {
			return err
		}
		if err := markManageable(ctx, tx, p, members); err != nil {
			return err
		}
		view = &members[0]
		return nil
	})
	return view, err
}

func collectMembers(rows pgx.Rows) ([]MemberView, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MemberView, error) {
		var mv MemberView
		err := r.Scan(&mv.ID, &mv.UserID, &mv.FullName, &mv.Email, &mv.Phone, &mv.Status, &mv.CreatedAt, &mv.TwoFactorEnabled, &mv.TwoFactorRequired, &mv.LockedUntil)
		mv.Roles = []MemberRoleView{}
		return mv, err
	})
}

func attachRoles(ctx context.Context, tx pgx.Tx, members []MemberView) error {
	if len(members) == 0 {
		return nil
	}
	idx := make(map[uuid.UUID]int, len(members))
	memberIDs := make([]uuid.UUID, 0, len(members))
	for i, m := range members {
		idx[m.ID] = i
		memberIDs = append(memberIDs, m.ID)
	}
	rows, err := tx.Query(ctx,
		`SELECT mr.member_id, r.id, r.code, r.name, mr.facility_id, f.name
		   FROM member_roles mr
		   JOIN roles r ON r.id = mr.role_id
		   LEFT JOIN facilities f ON f.id = mr.facility_id
		  WHERE mr.member_id = ANY ($1::uuid[])
		  ORDER BY r.code`, db.UUIDStrings(memberIDs))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var memberID uuid.UUID
		var rv MemberRoleView
		if err := rows.Scan(&memberID, &rv.RoleID, &rv.Code, &rv.Name, &rv.FacilityID, &rv.FacilityName); err != nil {
			return err
		}
		i := idx[memberID]
		members[i].Roles = append(members[i].Roles, rv)
	}
	return rows.Err()
}

// ---------------------------------------------------------------------------
// Roles and permissions
// ---------------------------------------------------------------------------

type RoleView struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	System      bool      `json:"system"`
	// Assignable is false for a role a profile grants automatically, and for
	// one fully superseded by another. Such a role is still honoured where it
	// is already granted; it is simply not offered in a role picker.
	Assignable  bool     `json:"assignable"`
	Permissions []string `json:"permissions"`
	// NeedsDryMill is a role that is given at a dry mill site, never for the whole organization.
	NeedsDryMill bool `json:"needs_dry_mill"`
	// StationDelegable says a station's own administrator may give this role there.
	StationDelegable bool `json:"station_delegable"`
}

func (s *Service) ListRoles(ctx context.Context, p *authz.Principal) ([]RoleView, error) {
	var roles []RoleView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT r.id, r.code, r.name, r.description, r.organization_id IS NULL, r.assignable,
			        COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code)
			                 FILTER (WHERE rp.permission_code IS NOT NULL), '{}'),
			        r.needs_dry_mill, r.station_delegable
			   FROM roles r LEFT JOIN role_permissions rp ON rp.role_id = r.id
			  WHERE `+roleFits("r", "$1")+`
			  GROUP BY r.id
			  ORDER BY r.organization_id NULLS FIRST, r.name`, p.OrgID)
		if err != nil {
			return err
		}
		roles, err = pgx.CollectRows(rows, pgx.RowToStructByPos[RoleView])
		return err
	})
	return roles, err
}

type PermissionView struct {
	Code        string `json:"code"`
	Module      string `json:"module"`
	Description string `json:"description"`
}

// ListPermissions is the catalogue as it applies to the active organization.
func (s *Service) ListPermissions(ctx context.Context, p *authz.Principal) ([]PermissionView, error) {
	var out []PermissionView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT p.code, p.module, p.description FROM permissions p
			  WHERE `+fitsOrganization("p", "$1")+` ORDER BY p.module, p.code`, p.OrgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PermissionView])
		return err
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Bootstrap
// ---------------------------------------------------------------------------

// CreatePlatformAdmin creates a platform administrator, or promotes an existing
// user with the same email/phone. Used by the migrate CLI and tests.
func CreatePlatformAdmin(ctx context.Context, pool *pgxpool.Pool, email, phone, fullName, password string) (uuid.UUID, error) {
	email = NormalizeEmail(email)
	if phone != "" {
		p, ok := NormalizePhone(phone)
		if !ok {
			return uuid.Nil, errors.New("invalid phone number")
		}
		phone = p
	}
	if email == "" && phone == "" {
		return uuid.Nil, errors.New("email or phone is required")
	}
	var id uuid.UUID
	err := pool.QueryRow(ctx,
		`UPDATE users SET is_platform_admin = true, updated_at = now()
		  WHERE ($1 <> '' AND email = $1) OR ($2 <> '' AND phone = $2) RETURNING id`, email, phone).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	if fullName == "" || len(password) < 12 {
		return uuid.Nil, errors.New("a new platform admin needs a name and a password of at least 12 characters")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return uuid.Nil, err
	}
	id = ids.New()
	_, err = pool.Exec(ctx,
		`INSERT INTO users (id, email, phone, full_name, password_hash, is_platform_admin) VALUES ($1, $2, $3, $4, $5, true)`,
		id, db.NullString(email), db.NullString(phone), fullName, hash)
	return id, err
}
