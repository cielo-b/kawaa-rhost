package identity

// Administrators above the organization tier.
//
// The dashboard manages three tiers: system, country and cooperative. The
// cooperative tier is an organization's own members (members.go). This file is
// the tier above, and today only the system tier exists: a platform
// administrator is the flag users.is_platform_admin, not a role, so it carries
// no permission grants and these routes gate on the flag itself
// (authz.RequirePlatformAdmin).
//
// Rwanda is the only country the platform operates in, so the middle tier is a
// split of capability rather than of geography: a national administrator
// onboards and supports cooperatives, and may not run the platform or appoint
// administrators. "Every organization in the country" and "every organization"
// are the same set, which is why this needs no new row-level-security scope —
// app_is_platform_admin() reads a session variable the application sets, and
// both tiers are granted it outside an organization. A second country would
// make this tier geographic again and need a real scope in those policies.

import (
	"context"
	"errors"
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

// AdminView is an administrator above the organization tier.
type AdminView struct {
	ID       uuid.UUID `json:"id"`
	UserID   uuid.UUID `json:"user_id"`
	FullName string    `json:"full_name"`
	Email    *string   `json:"email"`
	Phone    *string   `json:"phone"`
	// Level is "system" or "national".
	Level string `json:"level"`
	// CountryCode is always null: there is one country, so the national tier
	// does not name it. It stays in the response because the dashboard's table
	// has the column, and a second country would fill it in.
	CountryCode *string   `json:"country_code"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

// ListAdmins returns the administrators above the organization tier. There is
// one row per platform administrator; the id is the user's, because a platform
// administrator is a user with a flag rather than a record of its own.
func (s *Service) ListAdmins(ctx context.Context, level, countryCode string) ([]AdminView, error) {
	// There is one country, so nothing is ever scoped to one.
	if countryCode != "" {
		return []AdminView{}, nil
	}
	if level != "" && level != authz.TierSystem && level != authz.TierNational {
		return []AdminView{}, nil
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, full_name, email, phone, status, created_at,
		        CASE WHEN is_platform_admin THEN $1 ELSE $2 END AS level
		   FROM users
		  WHERE (is_platform_admin OR is_national_admin)
		    AND ($3 = '' OR CASE WHEN is_platform_admin THEN $1 ELSE $2 END = $3)
		  ORDER BY is_platform_admin DESC, created_at`,
		authz.TierSystem, authz.TierNational, level)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	admins := []AdminView{}
	for rows.Next() {
		var a AdminView
		if err := rows.Scan(&a.UserID, &a.FullName, &a.Email, &a.Phone, &a.Status, &a.CreatedAt, &a.Level); err != nil {
			return nil, err
		}
		a.ID = a.UserID
		admins = append(admins, a)
	}
	return admins, rows.Err()
}

// CreateAdminInput creates an administrator and the login they will use.
type CreateAdminInput struct {
	Level       string    `json:"level" binding:"required,oneof=system national"`
	CountryCode string    `json:"country_code" binding:"omitempty,len=2"`
	User        *NewLogin `json:"user" binding:"required"`
}

// NewLogin is the person an administrator record is created for.
type NewLogin struct {
	Email    string `json:"email" binding:"omitempty,email,max=320"`
	Phone    string `json:"phone" binding:"omitempty,max=32"`
	FullName string `json:"full_name" binding:"required,max=200"`
	Password string `json:"password" binding:"omitempty,min=12,max=256"`
}

// CreateAdmin adds an administrator at the given tier, or promotes the user
// who already owns that email or phone.
func (s *Service) CreateAdmin(ctx context.Context, p *authz.Principal, in CreateAdminInput, m Meta) (*AdminView, error) {
	if in.User == nil {
		return nil, httpx.Unprocessable("user_required", "user is required.")
	}
	if in.CountryCode != "" {
		return nil, httpx.Unprocessable("country_code_not_allowed",
			"There is one country, so an administrator is not scoped to one.")
	}
	if in.User.Email == "" && in.User.Phone == "" {
		return nil, httpx.Unprocessable(
			"identifier_required", "Give an email or a phone number so they can sign in.")
	}

	id, err := createAdminUser(ctx, s.pool, in.Level, *in.User)
	if err != nil {
		return nil, err
	}

	if err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		return audit.Write(ctx, tx, audit.Entry{
			ActorID: p.UserID, Action: "admin.create",
			EntityType: "user", EntityID: id,
			Data:      map[string]any{"level": in.Level},
			RequestID: m.RequestID,
		})
	}); err != nil {
		return nil, err
	}

	return s.admin(ctx, id)
}

// UpdateAdminInput changes an administrator's status.
type UpdateAdminInput struct {
	Status string `json:"status" binding:"required,oneof=active disabled"`
	Reason string `json:"reason" binding:"omitempty,max=1000"`
}

// SetAdminStatus disables or re-enables an administrator's login. Disabling is
// what stops them signing in; the platform-admin flag itself is left alone, so
// re-enabling restores exactly what they had.
func (s *Service) SetAdminStatus(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateAdminInput, m Meta) (*AdminView, error) {
	if id == p.UserID {
		return nil, httpx.Unprocessable(
			"cannot_change_own_status", "You cannot change your own administrator status.")
	}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var found bool
		if err := tx.QueryRow(ctx,
			`UPDATE users SET status = $2, updated_at = now()
			  WHERE id = $1 AND (is_platform_admin OR is_national_admin) RETURNING true`,
			id, in.Status).Scan(&found); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("admin_not_found", "No such administrator.")
			}
			return err
		}
		// Disabling must end the sessions they already hold.
		if in.Status == "disabled" {
			if _, err := tx.Exec(ctx,
				`UPDATE refresh_tokens SET revoked_at = now()
				  WHERE user_id = $1 AND revoked_at IS NULL`, id); err != nil {
				return err
			}
		}
		return audit.Write(ctx, tx, audit.Entry{
			ActorID: p.UserID, Action: "admin.status",
			EntityType: "user", EntityID: id,
			Data:      map[string]any{"to": in.Status, "reason": in.Reason},
			RequestID: m.RequestID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.admin(ctx, id)
}

func (s *Service) admin(ctx context.Context, id uuid.UUID) (*AdminView, error) {
	var a AdminView
	err := s.pool.QueryRow(ctx,
		`SELECT id, full_name, email, phone, status, created_at,
		        CASE WHEN is_platform_admin THEN $2 ELSE $3 END
		   FROM users WHERE id = $1`, id, authz.TierSystem, authz.TierNational).
		Scan(&a.UserID, &a.FullName, &a.Email, &a.Phone, &a.Status, &a.CreatedAt, &a.Level)
	if err != nil {
		return nil, err
	}
	a.ID = a.UserID
	return &a, nil
}

// createAdminUser creates the user, or sets the tier of the one who already
// owns that email or phone.
//
// The tier is set rather than added to: users_one_admin_tier allows only one,
// and a system administrator already holds everything a national one does. So
// naming an existing system administrator as national moves them down, which
// is the only reading of the request that the constraint permits.
func createAdminUser(ctx context.Context, pool *pgxpool.Pool, tier string, in NewLogin) (uuid.UUID, error) {
	email := NormalizeEmail(in.Email)
	phone := ""
	if in.Phone != "" {
		p, ok := NormalizePhone(in.Phone)
		if !ok {
			return uuid.Nil, httpx.Unprocessable("invalid_phone", "That is not a valid phone number.")
		}
		phone = p
	}
	isSystem := tier == authz.TierSystem

	var id uuid.UUID
	err := pool.QueryRow(ctx,
		`UPDATE users SET is_platform_admin = $3, is_national_admin = NOT $3, updated_at = now()
		  WHERE ($1 <> '' AND email = $1) OR ($2 <> '' AND phone = $2) RETURNING id`,
		email, phone, isSystem).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}

	// Nobody owns that identifier, so this is a new person and needs a login.
	if in.Password == "" {
		return uuid.Nil, httpx.Unprocessable("password_required",
			"Nobody signs in with that email or phone yet, so set a password of at least 12 characters.")
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return uuid.Nil, err
	}
	id = ids.New()
	_, err = pool.Exec(ctx,
		`INSERT INTO users (id, email, phone, full_name, password_hash, is_platform_admin, is_national_admin)
		 VALUES ($1, $2, $3, $4, $5, $6, NOT $6)`,
		id, db.NullString(email), db.NullString(phone), in.FullName, hash, isSystem)
	return id, err
}
