package identity

// Getting a member back into their account: clearing a lock left by wrong passwords, and setting a
// new password for somebody who has forgotten theirs.

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

type ResetPasswordInput struct {
	Password string `json:"password" binding:"required,min=8,max=256"`
}

// memberAccount finds the person behind a membership of the active organization, refusing what the
// caller may not touch: a Director, unless they may change one, and an administrator above the
// organizations.
func memberAccount(ctx context.Context, tx pgx.Tx, p *authz.Principal, memberID uuid.UUID) (uuid.UUID, error) {
	var userID uuid.UUID
	var above bool
	err := tx.QueryRow(ctx,
		`SELECT u.id, u.is_platform_admin OR u.is_national_admin FROM organization_members m JOIN users u ON u.id = m.user_id
		  WHERE m.id = $1 AND m.organization_id = $2`, memberID, p.OrgID).Scan(&userID, &above)
	if errors.Is(err, pgx.ErrNoRows) {
		return userID, httpx.NotFound("member_not_found", "No such member.")
	}
	if err != nil {
		return userID, err
	}
	if above {
		return userID, httpx.Forbidden("account_beyond_organization", "This is a platform administrator's account.")
	}
	return userID, guardDirector(ctx, tx, p, memberID)
}

// usedElsewhere says whether the person also belongs to another organization. Row-level security
// hides that from inside this one, so it is asked as the person, who may see all their own.
func (s *Service) usedElsewhere(ctx context.Context, userID, orgID uuid.UUID) (bool, error) {
	var elsewhere bool
	err := db.InTx(ctx, s.pool, db.Scope{UserID: userID}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM organization_members WHERE user_id = $1 AND organization_id <> $2)`,
			userID, orgID).Scan(&elsewhere)
	})
	return elsewhere, err
}

// UnlockMember lets somebody locked out by wrong passwords try again at once. Their password and
// two-step sign-in are as they were.
func (s *Service) UnlockMember(ctx context.Context, p *authz.Principal, memberID uuid.UUID, m Meta) error {
	if err := s.checkOwnAccount(ctx, p, memberID); err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		userID, err := memberAccount(ctx, tx, p, memberID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET failed_logins = 0, locked_until = NULL, updated_at = now() WHERE id = $1`, userID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "member.unlock",
			EntityType: "member", EntityID: memberID, RequestID: m.RequestID})
	})
}

// ResetMemberPassword sets a new password for a member, who is signed out everywhere and any lock
// cleared. Whoever sets it knows it, which amounts to being able to sign in as them, so it is held
// to more than other changes: never one's own (that needs the current password), never an account
// also used in another organization, and never somebody who holds more than the caller could give.
func (s *Service) ResetMemberPassword(ctx context.Context, p *authz.Principal, memberID uuid.UUID, in ResetPasswordInput, m Meta) error {
	if memberID == p.MemberID {
		return httpx.Unprocessable("cannot_reset_own_password", "Change your own password from My account.")
	}
	var userID uuid.UUID
	if err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if userID, err = memberAccount(ctx, tx, p, memberID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT role_id, facility_id FROM member_roles WHERE member_id = $1`, memberID)
		if err != nil {
			return err
		}
		held, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct {
			role     uuid.UUID
			facility *uuid.UUID
		}, error) {
			var x struct {
				role     uuid.UUID
				facility *uuid.UUID
			}
			return x, r.Scan(&x.role, &x.facility)
		})
		if err != nil {
			return err
		}
		// A site's manager was held to station jobs by memberAccount; the rest are checked role by role.
		if !p.Grants.HasOrgWide(memberManage) {
			return nil
		}
		for _, h := range held {
			if err := checkCanGrant(ctx, tx, p.Grants, h.role, h.facility); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	shared, err := s.usedElsewhere(ctx, userID, p.OrgID)
	if err != nil {
		return err
	}
	if shared {
		return httpx.Forbidden("account_beyond_organization",
			"This account is also used in another organization. Ask a platform administrator.")
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET password_hash = $2, failed_logins = 0, locked_until = NULL, updated_at = now() WHERE id = $1`,
			userID, hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "member.password_reset",
			EntityType: "member", EntityID: memberID, RequestID: m.RequestID})
	})
}

func (h *Handler) unlockMember(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.UnlockMember(c.Request.Context(), authz.From(c), id, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) resetMemberPassword(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ResetPasswordInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if err := h.svc.ResetMemberPassword(c.Request.Context(), authz.From(c), id, in, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}
