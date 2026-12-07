// Package identity handles users, authentication, organization membership and roles.
package identity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/pii"
)

type Service struct {
	pool       *pgxpool.Pool
	issuer     *auth.Issuer
	refreshTTL time.Duration
	reuseGrace time.Duration
	// phoneIdle replaces the idle timeout for a registered phone; 0 sets no idle limit for one.
	phoneIdle time.Duration
	// protector seals two-factor secrets at rest.
	protector *pii.Protector
	// redis holds two-factor's short-lived state. Nil switches two-factor off.
	redis *redis.Client
	// security holds the session rules, kept in .env (see SecurityStore).
	security *SecurityStore
}

func NewService(pool *pgxpool.Pool, issuer *auth.Issuer, protector *pii.Protector, rdb *redis.Client, refreshTTL, reuseGrace time.Duration) *Service {
	return &Service{pool: pool, issuer: issuer, protector: protector, redis: rdb, refreshTTL: refreshTTL, reuseGrace: reuseGrace,
		security: NewSecurityStore(config.Security{IdleTimeoutMinutes: 30, MaxFailedLogins: 5, LockoutMinutes: 15}, "")}
}

// UsePhoneIdleTimeout sets how long a registered phone may sit idle and stay signed in.
func (s *Service) UsePhoneIdleTimeout(d time.Duration) { s.phoneIdle = d }

// Meta is request information recorded in the audit log.
type Meta struct {
	RequestID string
	IP        string
	UserAgent string
}

type OrgSummary struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Type string    `json:"type"`
	// PricesNeedApproval is the organization's four-eyes rule for prices. It
	// travels with the organization rather than being fetched separately
	// because a screen that sets prices has to say, before anything is typed,
	// whether they will take effect or wait for someone else.
	PricesNeedApproval bool `json:"prices_need_approval"`
	// PriceApprovalsRequired is how many other people must approve a price (0: the proposer may).
	PriceApprovalsRequired int `json:"price_approvals_required"`
	// HasDryMill opens the dry mill screens and roles.
	HasDryMill bool `json:"has_dry_mill"`
}

type TokenPair struct {
	TokenType             string     `json:"token_type"`
	AccessToken           string     `json:"access_token"`
	AccessTokenExpiresAt  time.Time  `json:"access_token_expires_at"`
	RefreshToken          string     `json:"refresh_token"`
	RefreshTokenExpiresAt time.Time  `json:"refresh_token_expires_at"`
	ActiveOrganizationID  *uuid.UUID `json:"active_organization_id"`
}

var (
	errInvalidCredentials = httpx.Unauthorized("invalid_credentials", "The identifier or password is incorrect.")
	errSessionIdle        = errors.New("session idle")
	errAccountDisabled    = httpx.Forbidden("account_disabled", "This account is disabled.")
	errInvalidRefresh     = httpx.Unauthorized("invalid_refresh_token", "The refresh token is invalid or has been revoked.")
	errRefreshReused      = errors.New("refresh token reuse detected")
)

// ---------------------------------------------------------------------------
// Login
// ---------------------------------------------------------------------------

type LoginInput struct {
	Identifier     string     `json:"identifier" binding:"required,max=320"` // email or phone
	Password       string     `json:"password" binding:"required,max=256"`
	OrganizationID *uuid.UUID `json:"organization_id"`
	DeviceID       string     `json:"device_id" binding:"max=128"`
}

type LoginResult struct {
	TokenPair
	Organizations []OrgSummary `json:"organizations"`
}

// Login checks the password. A user without two-factor gets their tokens
// straight away; a user who has turned it on gets a challenge to answer at
// POST /auth/2fa/verify instead, and the first result is nil.
func (s *Service) Login(ctx context.Context, in LoginInput, m Meta) (*LoginResult, *TwoFactorChallenge, error) {
	email, phone := splitIdentifier(in.Identifier)
	var (
		userID    uuid.UUID
		hash      string
		isSystem  bool
		isNatl    bool
		status    string
		twoFactor bool
		required  bool
		failed    int
		lockedTil *time.Time
	)
	err := s.pool.QueryRow(ctx,
		`SELECT id, password_hash, is_platform_admin, is_national_admin, status, totp_enabled, totp_required, failed_logins, locked_until FROM users
		  WHERE ($1 <> '' AND email = $1) OR ($2 <> '' AND phone = $2)
		  LIMIT 1`, email, phone).Scan(&userID, &hash, &isSystem, &isNatl, &status, &twoFactor, &required, &failed, &lockedTil)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := auth.VerifyDummy(in.Password); err != nil {
			return nil, nil, err
		}
		return nil, nil, errInvalidCredentials
	}
	if err != nil {
		return nil, nil, err
	}
	cfg, err := s.SecuritySettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	// A locked account refuses even the right password, until the time is up.
	if cfg.MaxFailedLogins > 0 && lockedTil != nil && lockedTil.After(time.Now()) {
		return nil, nil, lockedError(*lockedTil)
	}
	ok, err := auth.VerifyPassword(in.Password, hash)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		s.recordFailedLogin(ctx, userID, cfg, m)
		_ = db.InTx(ctx, s.pool, db.Scope{UserID: userID}, func(tx pgx.Tx) error {
			return audit.Write(ctx, tx, audit.Entry{ActorID: userID, Action: "auth.login_failed", EntityType: "user", EntityID: userID,
				Data: map[string]any{"ip": m.IP, "user_agent": m.UserAgent}, RequestID: m.RequestID})
		})
		return nil, nil, errInvalidCredentials
	}
	if status != "active" {
		return nil, nil, errAccountDisabled
	}
	if failed > 0 || lockedTil != nil {
		s.clearFailedLogins(ctx, userID)
	}

	if twoFactor {
		ch, err := s.startChallenge(ctx, userID, in.OrganizationID, in.DeviceID, false)
		return nil, ch, err
	}
	// Required but not set up: no session until they have, only a way to set it up.
	if required {
		ch, err := s.startChallenge(ctx, userID, in.OrganizationID, in.DeviceID, true)
		return nil, ch, err
	}
	res, err := s.completeLogin(ctx, userID, isSystem, isNatl, in.OrganizationID, in.DeviceID, m)
	return res, nil, err
}

// completeLogin picks the organization to work in and issues the tokens. It is
// the second half of signing in, shared by a plain login and by the two-factor
// step that follows a password.
func (s *Service) completeLogin(ctx context.Context, userID uuid.UUID, isSystem, isNatl bool, requestedOrg *uuid.UUID, deviceID string, m Meta) (*LoginResult, error) {
	orgs, err := s.userOrganizations(ctx, userID)
	if err != nil {
		return nil, err
	}
	active := uuid.Nil
	tier := adminTier(isSystem, isNatl)
	switch {
	case requestedOrg != nil:
		if !containsOrg(orgs, *requestedOrg) {
			return nil, authz.ErrNotMember
		}
		active = *requestedOrg
	// An administrator of either tier stays above the organizations rather than
	// being dropped into one they happen to belong to.
	case len(orgs) == 1 && tier == "":
		active = orgs[0].ID // most users belong to exactly one organization
	}

	var pair TokenPair
	err = db.InTx(ctx, s.pool, db.Scope{UserID: userID, OrgID: active}, func(tx pgx.Tx) error {
		var err error
		if pair, _, err = s.issueTokens(ctx, tx, userID, active, tier, ids.New(), deviceID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: active, ActorID: userID, Action: "auth.login", EntityType: "user", EntityID: userID,
			Data: map[string]any{"ip": m.IP, "user_agent": m.UserAgent, "device_id": deviceID}, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &LoginResult{TokenPair: pair, Organizations: orgs}, nil
}

// ---------------------------------------------------------------------------
// Refresh (rotation with reuse detection)
// ---------------------------------------------------------------------------

type RefreshInput struct {
	RefreshToken string `json:"refresh_token" binding:"required,max=128"`
}

// Refresh exchanges a refresh token for a new pair. Each refresh token is
// single-use. Presenting a used token again is treated as theft and revokes the
// whole family, except within a short grace window: field networks often drop
// the response, and the app must be able to retry without being logged out.
func (s *Service) Refresh(ctx context.Context, in RefreshInput, m Meta) (*TokenPair, error) {
	hash := auth.HashRefreshToken(in.RefreshToken)
	var (
		pair           TokenPair
		family, userID uuid.UUID
	)
	err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) error {
		var (
			id                uuid.UUID
			orgID, replacedBy *uuid.UUID
			deviceID          *string
			expiresAt         time.Time
			issuedAt          time.Time
			usedAt, revokedAt *time.Time
		)
		err := tx.QueryRow(ctx,
			`SELECT id, user_id, family_id, organization_id, device_id, expires_at, used_at, revoked_at, replaced_by, created_at
			   FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE`, hash).
			Scan(&id, &userID, &family, &orgID, &deviceID, &expiresAt, &usedAt, &revokedAt, &replacedBy, &issuedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidRefresh
		}
		if err != nil {
			return err
		}
		if revokedAt != nil {
			return errInvalidRefresh
		}
		if usedAt != nil {
			if replacedBy == nil || time.Since(*usedAt) > s.reuseGrace {
				return errRefreshReused
			}
			// Retry within the grace window: the client never received the
			// replacement, so revoke it and issue another. If the replacement
			// was already used, the old token is being replayed: theft.
			tag, err := tx.Exec(ctx,
				`UPDATE refresh_tokens SET revoked_at = now()
				  WHERE id = $1 AND used_at IS NULL AND revoked_at IS NULL`, *replacedBy)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errRefreshReused
			}
		}
		// A session that has sat idle too long is over, however long its token would last. The
		// token was issued at the last refresh, so its age is how long nothing has used it.
		// A registered phone is allowed longer.
		if cfg, err := s.SecuritySettings(ctx); err == nil && cfg.IdleTimeoutMinutes > 0 {
			limit := time.Duration(cfg.IdleTimeoutMinutes) * time.Minute
			if idle := time.Since(issuedAt); idle > limit+idleAllowance {
				var org uuid.UUID
				if orgID != nil {
					org = *orgID
				}
				phone, err := isRegisteredPhone(ctx, tx, userID, org, deref(deviceID))
				if err != nil {
					return err
				}
				if !phone || (s.phoneIdle > 0 && idle > max(limit, s.phoneIdle)+idleAllowance) {
					return errSessionIdle
				}
			}
		}
		if time.Now().After(expiresAt) {
			return httpx.Unauthorized("refresh_token_expired", "The refresh token has expired. Please log in again.")
		}

		var isSystem, isNatl bool
		var status string
		if err := tx.QueryRow(ctx,
			`SELECT is_platform_admin, is_national_admin, status FROM users WHERE id = $1`,
			userID).Scan(&isSystem, &isNatl, &status); err != nil {
			return err
		}
		if status != "active" {
			return errAccountDisabled
		}

		// Keep the organization only if the membership is still active.
		active := uuid.Nil
		if orgID != nil {
			if err := db.SetScope(ctx, tx, db.Scope{UserID: userID, OrgID: *orgID}); err != nil {
				return err
			}
			ok, err := isActiveMember(ctx, tx, *orgID, userID)
			if err != nil {
				return err
			}
			if ok {
				active = *orgID
			}
		}

		newPair, newID, err := s.issueTokens(ctx, tx, userID, active, adminTier(isSystem, isNatl), family, deref(deviceID))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET used_at = COALESCE(used_at, now()), replaced_by = $2 WHERE id = $1`,
			id, newID); err != nil {
			return err
		}
		pair = newPair
		return nil
	})
	if errors.Is(err, errSessionIdle) {
		if err := s.revokeFamily(ctx, family, userID, "auth.session_idle", m); err != nil {
			return nil, err
		}
		return nil, httpx.Unauthorized("session_idle", "You were signed out after being inactive. Please sign in again.")
	}
	if errors.Is(err, errRefreshReused) {
		if err := s.revokeFamily(ctx, family, userID, "auth.refresh_reuse_detected", m); err != nil {
			return nil, err
		}
		return nil, httpx.Unauthorized("refresh_token_reused", "This refresh token was already used. The session has been signed out; please log in again.")
	}
	if err != nil {
		return nil, err
	}
	return &pair, nil
}

// ---------------------------------------------------------------------------
// Logout and organization switching
// ---------------------------------------------------------------------------

// Logout revokes the caller's refresh-token family. The current access token
// stays valid until it expires (at most the access token TTL).
func (s *Service) Logout(ctx context.Context, p *authz.Principal, m Meta) error {
	return s.revokeFamily(ctx, p.Family, p.UserID, "auth.logout", m)
}

type SwitchInput struct {
	// OrganizationID nil switches a platform administrator to platform mode.
	OrganizationID *uuid.UUID `json:"organization_id"`
	DeviceID       string     `json:"device_id" binding:"max=128"`
}

func (s *Service) SwitchOrganization(ctx context.Context, p *authz.Principal, in SwitchInput, m Meta) (*TokenPair, error) {
	var isSystem, isNatl bool
	var status string
	if err := s.pool.QueryRow(ctx,
		`SELECT is_platform_admin, is_national_admin, status FROM users WHERE id = $1`,
		p.UserID).Scan(&isSystem, &isNatl, &status); err != nil {
		return nil, err
	}
	tier := adminTier(isSystem, isNatl)
	if status != "active" {
		return nil, errAccountDisabled
	}
	target := uuid.Nil
	if in.OrganizationID != nil {
		target = *in.OrganizationID
	} else if tier == "" {
		return nil, httpx.Unprocessable("organization_required", "organization_id is required.")
	}

	var pair TokenPair
	err := db.InTx(ctx, s.pool, db.Scope{UserID: p.UserID, OrgID: target}, func(tx pgx.Tx) error {
		if target != uuid.Nil {
			ok, err := isActiveMember(ctx, tx, target, p.UserID)
			if err != nil {
				return err
			}
			if !ok {
				return authz.ErrNotMember
			}
		}
		if _, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET revoked_at = now() WHERE family_id = $1 AND user_id = $2 AND revoked_at IS NULL`,
			p.Family, p.UserID); err != nil {
			return err
		}
		var err error
		if pair, _, err = s.issueTokens(ctx, tx, p.UserID, target, tier, ids.New(), in.DeviceID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: target, ActorID: p.UserID, Action: "auth.switch_organization",
			EntityType: "user", EntityID: p.UserID, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &pair, nil
}

// ---------------------------------------------------------------------------
// Me
// ---------------------------------------------------------------------------

type UserView struct {
	ID              uuid.UUID `json:"id"`
	FullName        string    `json:"full_name"`
	Email           *string   `json:"email"`
	Phone           *string   `json:"phone"`
	IsPlatformAdmin bool      `json:"is_platform_admin"`
}

type MeResult struct {
	User                 UserView     `json:"user"`
	Organizations        []OrgSummary `json:"organizations"`
	ActiveOrganizationID *uuid.UUID   `json:"active_organization_id"`
	// MemberID is this user's membership of the active organization. The field
	// app uses it to recognise itself in records keyed by member, such as the
	// transporter whose pickups it records.
	MemberID    *uuid.UUID        `json:"member_id"`
	Permissions []authz.GrantView `json:"permissions"`
	// AdminLevel is the tier this user administers, or null for an ordinary
	// member. It is "system" exactly when the user is a platform administrator.
	// The country tier is not built yet; see ADR 0003 and the dashboard's
	// docs/user-management.md.
	AdminLevel *string `json:"admin_level"`
	// AdminCountryCodes are the countries administered, which only a country
	// administrator has. Always empty until that tier exists.
	AdminCountryCodes []string `json:"admin_country_codes"`
	// CreatableAdminLevels are the tiers this user may create an administrator
	// at. The dashboard renders whatever this lists, so who may create whom is
	// decided here rather than in the client.
	CreatableAdminLevels []string `json:"creatable_admin_levels"`
}

func (s *Service) Me(ctx context.Context, p *authz.Principal) (*MeResult, error) {
	res := &MeResult{
		Permissions:          []authz.GrantView{},
		AdminCountryCodes:    []string{},
		CreatableAdminLevels: []string{},
	}
	// The tier travels in the access token, so it is already decided.
	if p.AdminTier != "" {
		tier := p.AdminTier
		res.AdminLevel = &tier
		// Only the system tier appoints administrators, and it may appoint
		// either kind.
		if p.AdminTier == authz.TierSystem {
			res.CreatableAdminLevels = []string{authz.TierSystem, authz.TierNational}
		}
	}
	err := s.pool.QueryRow(ctx,
		`SELECT id, full_name, email, phone, is_platform_admin FROM users WHERE id = $1`, p.UserID).
		Scan(&res.User.ID, &res.User.FullName, &res.User.Email, &res.User.Phone, &res.User.IsPlatformAdmin)
	if err != nil {
		return nil, err
	}
	if res.Organizations, err = s.userOrganizations(ctx, p.UserID); err != nil {
		return nil, err
	}
	if p.OrgID != uuid.Nil {
		err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
			memberID, grants, err := authz.LoadGrants(ctx, tx, p.OrgID, p.UserID)
			if errors.Is(err, authz.ErrNotMember) || errors.Is(err, authz.ErrOrgInactive) {
				return nil
			}
			if err != nil {
				return err
			}
			org := p.OrgID
			res.ActiveOrganizationID = &org
			if memberID != uuid.Nil {
				member := memberID
				res.MemberID = &member
			}
			res.Permissions = grants.Views()
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// adminTier maps the two flags to one tier. A system administrator already
// holds everything a national one does, so it wins when both are set, though
// users_one_admin_tier stops that happening.
func adminTier(isSystem, isNational bool) string {
	switch {
	case isSystem:
		return authz.TierSystem
	case isNational:
		return authz.TierNational
	default:
		return ""
	}
}

func (s *Service) issueTokens(ctx context.Context, tx pgx.Tx, userID, orgID uuid.UUID, tier string, family uuid.UUID, deviceID string) (TokenPair, uuid.UUID, error) {
	access, accessExp, err := s.issuer.Issue(userID, orgID, tier, family)
	if err != nil {
		return TokenPair{}, uuid.Nil, err
	}
	plain, hash, err := auth.NewRefreshToken()
	if err != nil {
		return TokenPair{}, uuid.Nil, err
	}
	id := ids.New()
	refreshExp := time.Now().Add(s.refreshTTL)
	_, err = tx.Exec(ctx,
		`INSERT INTO refresh_tokens (id, user_id, family_id, token_hash, organization_id, device_id, expires_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, userID, family, hash, db.NullUUID(orgID), db.NullString(deviceID), refreshExp)
	if err != nil {
		return TokenPair{}, uuid.Nil, err
	}
	pair := TokenPair{
		TokenType:             "Bearer",
		AccessToken:           access,
		AccessTokenExpiresAt:  accessExp.UTC(),
		RefreshToken:          plain,
		RefreshTokenExpiresAt: refreshExp.UTC(),
	}
	if orgID != uuid.Nil {
		pair.ActiveOrganizationID = &orgID
	}
	return pair, id, nil
}

func (s *Service) revokeFamily(ctx context.Context, family, userID uuid.UUID, action string, m Meta) error {
	return db.InTx(ctx, s.pool, db.Scope{UserID: userID}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET revoked_at = now() WHERE family_id = $1 AND user_id = $2 AND revoked_at IS NULL`,
			family, userID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: userID, Action: action, EntityType: "user", EntityID: userID,
			Data: map[string]any{"family_id": family, "ip": m.IP}, RequestID: m.RequestID})
	})
}

func (s *Service) userOrganizations(ctx context.Context, userID uuid.UUID) ([]OrgSummary, error) {
	var orgs []OrgSummary
	err := db.InTx(ctx, s.pool, db.Scope{UserID: userID}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT o.id, o.code, o.name, o.type, o.prices_need_approval, o.price_approvals_required, o.has_dry_mill
			   FROM organization_members m
			   JOIN organizations o ON o.id = m.organization_id
			  WHERE m.user_id = $1 AND m.status = 'active' AND o.status = 'active'`, userID)
		if err != nil {
			return err
		}
		orgs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[OrgSummary])
		return err
	})
	if orgs == nil {
		orgs = []OrgSummary{}
	}
	return orgs, err
}

func isActiveMember(ctx context.Context, tx pgx.Tx, orgID, userID uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM organization_members m JOIN organizations o ON o.id = m.organization_id
		    WHERE m.organization_id = $1 AND m.user_id = $2 AND m.status = 'active' AND o.status = 'active')`,
		orgID, userID).Scan(&ok)
	return ok, err
}

func containsOrg(orgs []OrgSummary, id uuid.UUID) bool {
	for _, o := range orgs {
		if o.ID == id {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
