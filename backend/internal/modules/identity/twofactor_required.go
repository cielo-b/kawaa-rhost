package identity

import (
	"context"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// Requiring two-step sign-in. An administrator marks a person; from their next password sign-in they
// get no session until they have set it up, and cannot turn it off afterwards. The flag is on the user,
// so it is refused for accounts used beyond the organization, as a reset is.

type RequireTwoFactorInput struct {
	Required *bool `json:"required" binding:"required"`
}

// RequireMemberTwoFactor sets or clears the requirement for a member. Needs member.manage across the
// organization. Nobody sets it on themselves, and only a Director or whoever may give any role changes a Director.
func (s *Service) RequireMemberTwoFactor(ctx context.Context, p *authz.Principal, memberID uuid.UUID, in RequireTwoFactorInput, m Meta) (*MemberView, error) {
	if memberID == p.MemberID {
		return nil, httpx.Unprocessable("cannot_change_own_two_factor",
			"You cannot change this for yourself. Ask another administrator.")
	}
	userID, err := s.twoFactorTarget(ctx, p, memberID)
	if err != nil {
		return nil, err
	}
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET totp_required = $2, updated_at = now() WHERE id = $1`, userID, *in.Required); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "member.two_factor_required",
			EntityType: "member", EntityID: memberID, Data: map[string]any{"required": *in.Required}, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	// Whoever is signed in now got in without it, so they sign in again and set it up.
	if *in.Required {
		if _, err := s.pool.Exec(ctx,
			`UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
			return nil, err
		}
	}
	return s.organizationMember(ctx, p, p.OrgID, memberID)
}

// twoFactorTarget finds the user behind a member and refuses what an organization may not change: a
// Director (unless the caller is one) and an account used beyond this organization.
func (s *Service) twoFactorTarget(ctx context.Context, p *authz.Principal, memberID uuid.UUID) (uuid.UUID, error) {
	var userID uuid.UUID
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT user_id FROM organization_members WHERE id = $1 AND organization_id = $2`,
			memberID, p.OrgID).Scan(&userID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("member_not_found", "No such member.")
			}
			return err
		}
		return guardDirector(ctx, tx, p, memberID)
	})
	if err != nil {
		return uuid.Nil, err
	}
	var shared bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND (is_platform_admin OR is_national_admin))
		     OR EXISTS (SELECT 1 FROM organization_members WHERE user_id = $1 AND organization_id <> $2)`,
		userID, p.OrgID).Scan(&shared); err != nil {
		return uuid.Nil, err
	}
	if shared {
		return uuid.Nil, httpx.Forbidden("two_factor_reset_not_allowed",
			"This account is used beyond your organization. Ask a platform administrator.")
	}
	return userID, nil
}

type EnrollSetupInput struct {
	ChallengeToken string `json:"challenge_token" binding:"required,max=128"`
}

type EnrollEnableInput struct {
	ChallengeToken string `json:"challenge_token" binding:"required,max=128"`
	Code           string `json:"code" binding:"required,max=16"`
}

// EnrolledLogin is the session a person gets once they have set two-step up, with the backup codes
// they will need if they lose the phone. They are shown this once.
type EnrolledLogin struct {
	LoginResult
	BackupCodes []string `json:"backup_codes"`
}

// enrollChallenge loads a set-up challenge and counts the attempt, so a code cannot be guessed.
func (s *Service) enrollChallenge(ctx context.Context, token string) (string, *challengeState, error) {
	hash := hex.EncodeToString(auth.HashRefreshToken(token))
	st, err := s.loadChallenge(ctx, hash)
	if err != nil {
		return "", nil, err
	}
	if !st.Enroll {
		return "", nil, errChallengeExpired
	}
	n, err := s.countAttempt(ctx, hash)
	if err != nil {
		return "", nil, err
	}
	if n > maxChallengeAttempt*3 {
		_ = s.dropChallenge(ctx, hash)
		return "", nil, errTooManyAttempts
	}
	return hash, st, nil
}

// EnrollSetup starts set-up for someone who must set two-step up before they can sign in. The correct
// password already earned the challenge, so it stands in for the password a signed-in user gives.
func (s *Service) EnrollSetup(ctx context.Context, in EnrollSetupInput) (*TwoFactorSetup, error) {
	_, st, err := s.enrollChallenge(ctx, in.ChallengeToken)
	if err != nil {
		return nil, err
	}
	return s.newSecret(ctx, st.UserID)
}

// EnrollEnable proves the app produces matching codes, switches two-step on and finishes the sign-in.
func (s *Service) EnrollEnable(ctx context.Context, in EnrollEnableInput, m Meta) (*EnrolledLogin, error) {
	hash, st, err := s.enrollChallenge(ctx, in.ChallengeToken)
	if err != nil {
		return nil, err
	}
	var (
		status           string
		isSystem, isNatl bool
	)
	if err := s.pool.QueryRow(ctx,
		`SELECT status, is_platform_admin, is_national_admin FROM users WHERE id = $1`, st.UserID).
		Scan(&status, &isSystem, &isNatl); err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, errAccountDisabled
	}
	org := uuid.Nil
	if st.OrgID != nil {
		org = *st.OrgID
	}
	enabled, err := s.enableTwoFactor(ctx, db.Scope{UserID: st.UserID, OrgID: org}, org, st.UserID, in.Code, m)
	if err != nil {
		return nil, err
	}
	if spent, err := s.consumeChallenge(ctx, hash); err != nil {
		return nil, err
	} else if !spent {
		return nil, errChallengeExpired
	}
	res, err := s.completeLogin(ctx, st.UserID, isSystem, isNatl, st.OrgID, st.DeviceID, m)
	if err != nil {
		return nil, err
	}
	return &EnrolledLogin{LoginResult: *res, BackupCodes: enabled.BackupCodes}, nil
}
