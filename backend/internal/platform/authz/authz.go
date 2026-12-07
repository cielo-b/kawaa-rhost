// Package authz resolves who is calling, which organization they act for and
// what they may do there (permissions, optionally restricted to facilities).
package authz

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID uuid.UUID
	OrgID  uuid.UUID // uuid.Nil = no active organization
	// PlatformAdmin means platform-wide data access is permitted. True for
	// both admin tiers; AdminTier says which.
	PlatformAdmin bool
	// AdminTier is "system" or "national", empty for an ordinary member.
	AdminTier string
	Family    uuid.UUID // login session (refresh-token family)
	MemberID  uuid.UUID // set by RequireOrg
	Grants    Grants    // set by RequireOrg
}

// InPlatformMode reports whether an administrator above the organization tier
// is acting outside any organization. It is what enables the row-level-security
// bypass, so it covers both the system and the national tier.
func (p *Principal) InPlatformMode() bool { return p.PlatformAdmin && p.OrgID == uuid.Nil }

// IsSystemAdmin reports the system tier, which alone may run the platform and
// appoint administrators.
func (p *Principal) IsSystemAdmin() bool { return p.AdminTier == TierSystem }

// Scope is the database scope for this principal. Platform-wide RLS access is
// only enabled in platform mode; inside an organization an admin is a normal member.
func (p *Principal) Scope() db.Scope {
	return db.Scope{UserID: p.UserID, OrgID: p.OrgID, PlatformAdmin: p.InPlatformMode()}
}

const principalKey = "kawaa.principal"

// From returns the request principal. Only valid behind Authenticate.
func From(c *gin.Context) *Principal {
	p, _ := c.Get(principalKey)
	return p.(*Principal)
}

// Authenticate validates the bearer access token.
func Authenticate(issuer *auth.Issuer) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" {
			httpx.WriteError(c, httpx.Unauthorized("unauthenticated", "A bearer access token is required."))
			return
		}
		claims, err := issuer.Parse(token)
		if err != nil {
			httpx.WriteError(c, httpx.Unauthorized("invalid_token", "The access token is invalid or expired."))
			return
		}
		p := &Principal{PlatformAdmin: claims.PlatformAdmin, AdminTier: claims.AdminTier}
		var e1, e2, e3 error
		p.UserID, e1 = uuid.Parse(claims.Subject)
		p.Family, e2 = uuid.Parse(claims.Family)
		if claims.OrgID != "" {
			p.OrgID, e3 = uuid.Parse(claims.OrgID)
		}
		if err := errors.Join(e1, e2, e3); err != nil {
			httpx.WriteError(c, httpx.Unauthorized("invalid_token", "The access token is invalid or expired."))
			return
		}
		c.Set(principalKey, p)
		c.Next()
	}
}

var (
	ErrNotMember   = httpx.Forbidden("not_a_member", "You are not an active member of this organization.")
	ErrOrgInactive = httpx.Forbidden("organization_inactive", "This organization is not active.")
)

// RequireOrg requires an active organization and loads the caller's grants in it.
// Membership is re-checked on every request, so removing a member takes effect
// immediately rather than when their access token expires.
func RequireOrg(pool *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := From(c)
		if p.OrgID == uuid.Nil {
			httpx.WriteError(c, httpx.Forbidden("organization_required", "Select an organization first (POST /api/v1/auth/switch-organization)."))
			return
		}
		err := db.InTx(c.Request.Context(), pool, p.Scope(), func(tx pgx.Tx) error {
			var err error
			p.MemberID, p.Grants, err = LoadGrants(c.Request.Context(), tx, p.OrgID, p.UserID)
			return err
		})
		if err != nil {
			httpx.WriteError(c, err)
			return
		}
		c.Next()
	}
}

// LoadGrants returns the membership id and permissions of userID in orgID.
// tx must be scoped to that user and organization.
func LoadGrants(ctx context.Context, tx pgx.Tx, orgID, userID uuid.UUID) (uuid.UUID, Grants, error) {
	var memberID uuid.UUID
	var memberStatus, orgStatus string
	err := tx.QueryRow(ctx,
		`SELECT m.id, m.status, o.status
		   FROM organization_members m
		   JOIN organizations o ON o.id = m.organization_id
		  WHERE m.organization_id = $1 AND m.user_id = $2`, orgID, userID).
		Scan(&memberID, &memberStatus, &orgStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil, ErrNotMember
	}
	if err != nil {
		return uuid.Nil, nil, err
	}
	if memberStatus != "active" {
		return uuid.Nil, nil, ErrNotMember
	}
	if orgStatus != "active" {
		return uuid.Nil, nil, ErrOrgInactive
	}
	rows, err := tx.Query(ctx,
		`WITH held AS (
		   SELECT rp.permission_code, mr.facility_id
		     FROM member_roles mr
		     JOIN role_permissions rp ON rp.role_id = mr.role_id
		    WHERE mr.member_id = $1
		 )
		 SELECT permission_code, facility_id FROM held
		  UNION
		 SELECT h.permission_code, site.id -- a washing station's role covers its branch's collection sites
		   FROM held h
		   JOIN facilities station ON station.id = h.facility_id AND station.type = 'washing_station'
		   JOIN facilities site ON site.organization_id = station.organization_id
		    AND site.branch_id = station.branch_id AND site.type = 'collection_site'`, memberID)
	if err != nil {
		return uuid.Nil, nil, err
	}
	defer rows.Close()
	g := Grants{}
	for rows.Next() {
		var code string
		var facility *uuid.UUID
		if err := rows.Scan(&code, &facility); err != nil {
			return uuid.Nil, nil, err
		}
		g.Add(code, facility)
	}
	if err := rows.Err(); err != nil {
		return uuid.Nil, nil, err
	}
	rows.Close()

	// Per-person exceptions to their roles: a deny removes the permission whatever the roles say, and
	// an allow holds it across the organization.
	over, err := tx.Query(ctx,
		`SELECT permission_code, effect FROM member_permission_overrides WHERE member_id = $1`, memberID)
	if err != nil {
		return uuid.Nil, nil, err
	}
	defer over.Close()
	for over.Next() {
		var code, effect string
		if err := over.Scan(&code, &effect); err != nil {
			return uuid.Nil, nil, err
		}
		if effect == "deny" {
			delete(g, code)
		} else {
			g.Add(code, nil)
		}
	}
	return memberID, g, over.Err()
}

func deny() error {
	return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
}

// RequirePermission requires perm at any scope (some or all facilities).
// Handlers must still check facility-level access with Grants.HasAt.
func RequirePermission(perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !From(c).Grants.Has(perm) {
			httpx.WriteError(c, deny())
			return
		}
		c.Next()
	}
}

// RequireAny requires at least one of perms at any scope.
func RequireAny(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		g := From(c).Grants
		for _, perm := range perms {
			if g.Has(perm) {
				c.Next()
				return
			}
		}
		httpx.WriteError(c, deny())
	}
}

// RequireOrgWide requires perm for the whole organization (not facility-limited).
func RequireOrgWide(perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !From(c).Grants.HasOrgWide(perm) {
			httpx.WriteError(c, deny())
			return
		}
		c.Next()
	}
}

// Admin tiers above the organization. Rwanda is the only country, so the
// national tier is a split of capability rather than geography.
const (
	TierSystem   = "system"
	TierNational = "national"
)

// RequireAdminTier requires either admin tier, acting outside an organization.
func RequireAdminTier() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !From(c).InPlatformMode() {
			httpx.WriteError(c, httpx.Forbidden("admin_required", "This action requires a system or national administrator outside any organization."))
			return
		}
		c.Next()
	}
}

// RequireSystemAdmin requires the system tier: running the platform itself and
// appointing administrators, which a national administrator may not do.
func RequireSystemAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := From(c)
		if !p.InPlatformMode() || !p.IsSystemAdmin() {
			httpx.WriteError(c, httpx.Forbidden("system_admin_required", "This action requires a system administrator outside any organization."))
			return
		}
		c.Next()
	}
}

// Grants maps permission code -> scope.
type Grants map[string]*grantScope

type grantScope struct {
	all        bool
	facilities map[uuid.UUID]struct{}
}

// Add grants perm for one facility, or the whole organization when facility is nil.
func (g Grants) Add(perm string, facility *uuid.UUID) {
	s := g[perm]
	if s == nil {
		s = &grantScope{facilities: map[uuid.UUID]struct{}{}}
		g[perm] = s
	}
	if facility == nil {
		s.all = true
	} else {
		s.facilities[*facility] = struct{}{}
	}
}

func (g Grants) Has(perm string) bool {
	_, ok := g[perm]
	return ok
}

func (g Grants) HasOrgWide(perm string) bool {
	s := g[perm]
	return s != nil && s.all
}

func (g Grants) HasAt(perm string, facility uuid.UUID) bool {
	s := g[perm]
	if s == nil {
		return false
	}
	if s.all {
		return true
	}
	_, ok := s.facilities[facility]
	return ok
}

// FacilityScope returns whether perm covers all facilities, else which ones.
func (g Grants) FacilityScope(perm string) (all bool, facilities []uuid.UUID) {
	s := g[perm]
	if s == nil {
		return false, nil
	}
	if s.all {
		return true, nil
	}
	return false, sortedIDs(s.facilities)
}

// FacilityScopeAny is the union of FacilityScope over several permissions.
func (g Grants) FacilityScopeAny(perms ...string) (all bool, facilities []uuid.UUID) {
	set := map[uuid.UUID]struct{}{}
	for _, perm := range perms {
		a, ids := g.FacilityScope(perm)
		if a {
			return true, nil
		}
		for _, id := range ids {
			set[id] = struct{}{}
		}
	}
	return false, sortedIDs(set)
}

type GrantView struct {
	Code          string      `json:"code"`
	AllFacilities bool        `json:"all_facilities"`
	FacilityIDs   []uuid.UUID `json:"facility_ids"`
}

func (g Grants) Views() []GrantView {
	out := make([]GrantView, 0, len(g))
	for code, s := range g {
		v := GrantView{Code: code, AllFacilities: s.all, FacilityIDs: []uuid.UUID{}}
		if !s.all {
			v.FacilityIDs = sortedIDs(s.facilities)
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func sortedIDs(m map[uuid.UUID]struct{}) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}
