package identity

import (
	"context"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

type ChangePasswordInput struct {
	CurrentPassword string `json:"current_password" binding:"required,max=256"`
	NewPassword     string `json:"new_password" binding:"required,min=8,max=256"`
}

// ChangePassword sets a new password for the caller. It needs the current one, so a session left open
// on a borrowed laptop cannot take the account over. Every other login of theirs is signed out, because
// whoever holds one did so on the strength of the old password; the one making the change stays in.
func (s *Service) ChangePassword(ctx context.Context, p *authz.Principal, in ChangePasswordInput, m Meta) error {
	if in.CurrentPassword == in.NewPassword {
		return httpx.Unprocessable("password_unchanged", "Choose a password different from your current one.")
	}
	if err := s.requirePassword(ctx, p.UserID, in.CurrentPassword); err != nil {
		return err
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, p.UserID, hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE refresh_tokens SET revoked_at = now()
			  WHERE user_id = $1 AND family_id <> $2 AND revoked_at IS NULL`, p.UserID, p.Family); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "auth.password_changed",
			EntityType: "user", EntityID: p.UserID, RequestID: m.RequestID})
	})
}
