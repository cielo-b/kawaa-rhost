package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"
	"github.com/skip2/go-qrcode"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// Two-factor sign-in with an authenticator app (TOTP). It is opt-in: a user
// turns it on from their own account, and from then on a correct password only
// earns a challenge, which a code from the app turns into a session. A user who
// has not turned it on signs in exactly as before.
//
// Turning it on is two steps, so a mistyped QR scan cannot lock anyone out: setup
// stores a secret that is not yet in force, and enable switches it on only once
// the user has proved their app produces matching codes.

const (
	twoFactorIssuer     = "Kawaa"
	maxChallengeAttempt = 5
	backupCodeCount     = 10
)

var (
	errChallengeExpired = httpx.Unauthorized("two_factor_challenge_expired",
		"This sign-in has expired. Sign in again.")
	errTooManyAttempts = httpx.Unauthorized("two_factor_locked",
		"Too many incorrect codes. Sign in again.")
	errInvalidCode = httpx.Unprocessable("invalid_two_factor_code",
		"That code is not right. Try the next one from your app, or use a backup code.")
	errWrongPassword = httpx.Unprocessable("incorrect_password", "The password is incorrect.")
)

// TwoFactorChallenge is what a correct password earns for a user with two-factor
// on, in place of tokens.
type TwoFactorChallenge struct {
	TwoFactorRequired bool      `json:"two_factor_required"`
	ChallengeToken    string    `json:"challenge_token"`
	ExpiresAt         time.Time `json:"expires_at"`
	// SetupRequired is true when an administrator requires two-step sign-in and the person has not set
	// it up: there is no code to answer yet, only the enrol endpoints to use.
	SetupRequired bool `json:"setup_required"`
}

type TwoFactorStatus struct {
	Enabled              bool `json:"enabled"`
	BackupCodesRemaining int  `json:"backup_codes_remaining"`
}

// TwoFactorSetup is the secret to put into an authenticator app, as text and as
// a QR code (a PNG data URL) to scan.
type TwoFactorSetup struct {
	Secret        string `json:"secret"`
	OtpauthURL    string `json:"otpauth_url"`
	QRCodeDataURL string `json:"qr_code_data_url"`
}

// TwoFactorEnabled carries the backup codes. They are shown once: only hashes
// are kept.
type TwoFactorEnabled struct {
	BackupCodes []string `json:"backup_codes"`
}

type VerifyTwoFactorInput struct {
	ChallengeToken string `json:"challenge_token" binding:"required,max=128"`
	Code           string `json:"code" binding:"max=16"`
	BackupCode     string `json:"backup_code" binding:"max=32"`
}

type SetupTwoFactorInput struct {
	Password string `json:"password" binding:"required,max=256"`
}

type EnableTwoFactorInput struct {
	Code string `json:"code" binding:"required,max=16"`
}

// DisableTwoFactorInput needs both the password and a current code (or a backup
// code), so a session left open on a borrowed laptop cannot switch it off.
type DisableTwoFactorInput struct {
	Password   string `json:"password" binding:"required,max=256"`
	Code       string `json:"code" binding:"max=16"`
	BackupCode string `json:"backup_code" binding:"max=32"`
}

func (s *Service) startChallenge(ctx context.Context, userID uuid.UUID, org *uuid.UUID, deviceID string, enroll bool) (*TwoFactorChallenge, error) {
	plain, hash, err := auth.NewRefreshToken()
	if err != nil {
		return nil, err
	}
	// Only the hash is stored, as with refresh tokens, so Redis alone cannot be
	// used to finish somebody's sign-in.
	if err := s.saveChallenge(ctx, hex.EncodeToString(hash), challengeState{UserID: userID, OrgID: org, DeviceID: deviceID, Enroll: enroll}); err != nil {
		return nil, err
	}
	return &TwoFactorChallenge{TwoFactorRequired: true, ChallengeToken: plain, ExpiresAt: time.Now().Add(challengeTTL).UTC(), SetupRequired: enroll}, nil
}

// VerifyTwoFactor finishes a sign-in that the password started. Every attempt
// counts, right or wrong, and the challenge dies after a handful, so six digits
// cannot be guessed by trying them all.
func (s *Service) VerifyTwoFactor(ctx context.Context, in VerifyTwoFactorInput, m Meta) (*LoginResult, error) {
	if (in.Code == "") == (in.BackupCode == "") {
		return nil, httpx.Unprocessable("code_required", "Enter the code from your app, or a backup code.")
	}
	hash := hex.EncodeToString(auth.HashRefreshToken(in.ChallengeToken))

	st, err := s.loadChallenge(ctx, hash)
	if err != nil {
		return nil, err
	}
	if st.Enroll {
		return nil, httpx.Unprocessable("two_factor_setup_required",
			"Two-step sign-in has to be set up first. Follow the set-up step.")
	}
	userID, org, deviceID := st.UserID, st.OrgID, st.DeviceID
	// Every guess counts, right or wrong, and the challenge dies after a handful,
	// so six digits cannot be got by trying them all.
	n, err := s.countAttempt(ctx, hash)
	if err != nil {
		return nil, err
	}
	if n > maxChallengeAttempt {
		_ = s.dropChallenge(ctx, hash)
		return nil, errTooManyAttempts
	}

	var (
		status           string
		isSystem, isNatl bool
	)
	if err := s.pool.QueryRow(ctx,
		`SELECT status, is_platform_admin, is_national_admin FROM users WHERE id = $1`, userID).
		Scan(&status, &isSystem, &isNatl); err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, errAccountDisabled
	}

	ok, err := s.checkSecondFactor(ctx, userID, in.Code, in.BackupCode, true)
	if err != nil {
		return nil, err
	}
	if !ok {
		_ = db.InTx(ctx, s.pool, db.Scope{UserID: userID}, func(tx pgx.Tx) error {
			return audit.Write(ctx, tx, audit.Entry{ActorID: userID, Action: "auth.two_factor_failed", EntityType: "user", EntityID: userID,
				Data: map[string]any{"ip": m.IP, "user_agent": m.UserAgent}, RequestID: m.RequestID})
		})
		return nil, errInvalidCode
	}
	// Deleting is what spends it: of two requests with the right code at once, only
	// one finds the challenge still there.
	if spent, err := s.consumeChallenge(ctx, hash); err != nil {
		return nil, err
	} else if !spent {
		return nil, errChallengeExpired
	}
	return s.completeLogin(ctx, userID, isSystem, isNatl, org, deviceID, m)
}

// checkSecondFactor reports whether a TOTP code, or a backup code, is good for
// the user. A backup code that matches is used up when spend is true.
func (s *Service) checkSecondFactor(ctx context.Context, userID uuid.UUID, code, backup string, spend bool) (bool, error) {
	var (
		sealed  *string
		enabled bool
		hashes  []string
	)
	if err := s.pool.QueryRow(ctx,
		`SELECT totp_secret, totp_enabled, totp_backup_codes FROM users WHERE id = $1`, userID).
		Scan(&sealed, &enabled, &hashes); err != nil {
		return false, err
	}
	if !enabled || sealed == nil {
		return false, nil
	}
	if backup != "" {
		return s.useBackupCode(ctx, userID, hashes, backup, spend)
	}
	secret, err := s.protector.Decrypt(*sealed, userID.String())
	if err != nil {
		return false, err
	}
	return totp.Validate(strings.TrimSpace(code), secret), nil
}

func (s *Service) useBackupCode(ctx context.Context, userID uuid.UUID, hashes []string, code string, spend bool) (bool, error) {
	code = normalizeBackupCode(code)
	for i, h := range hashes {
		match, err := auth.VerifyPassword(code, h)
		// Not having had a turn is not a wrong code: say so, rather than count it against them.
		if errors.Is(err, auth.ErrBusy) {
			return false, err
		}
		if err != nil || !match {
			continue
		}
		if !spend {
			return true, nil
		}
		// Removing by value, and only while it is still there, means two requests
		// presenting the same code cannot both succeed.
		tag, err := s.pool.Exec(ctx,
			`UPDATE users SET totp_backup_codes = array_remove(totp_backup_codes, $2), updated_at = now() WHERE id = $1 AND $2 = ANY (totp_backup_codes)`,
			userID, hashes[i])
		if err != nil {
			return false, err
		}
		return tag.RowsAffected() == 1, nil
	}
	return false, nil
}

func normalizeBackupCode(c string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(c), " ", ""))
}

func newBackupCodes() (plain, hashed []string, err error) {
	for range backupCodeCount {
		buf := make([]byte, 5)
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, err
		}
		raw := strings.ToUpper(hex.EncodeToString(buf))
		code := raw[:5] + "-" + raw[5:]
		h, err := auth.HashPassword(code)
		if err != nil {
			return nil, nil, err
		}
		plain = append(plain, code)
		hashed = append(hashed, h)
	}
	return plain, hashed, nil
}

func (s *Service) TwoFactorStatus(ctx context.Context, p *authz.Principal) (*TwoFactorStatus, error) {
	var st TwoFactorStatus
	err := s.pool.QueryRow(ctx,
		`SELECT totp_enabled, cardinality(totp_backup_codes) FROM users WHERE id = $1`, p.UserID).
		Scan(&st.Enabled, &st.BackupCodesRemaining)
	return &st, err
}

// requirePassword re-checks the caller's password: changing how they sign in is
// worth asking for it even though they are signed in.
func (s *Service) requirePassword(ctx context.Context, userID uuid.UUID, password string) error {
	var hash string
	if err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&hash); err != nil {
		return err
	}
	ok, err := auth.VerifyPassword(password, hash)
	if err != nil {
		return err
	}
	if !ok {
		return errWrongPassword
	}
	return nil
}

// SetupTwoFactor makes a new secret for the caller to scan. It is kept, sealed,
// in Redis for ten minutes and is not yet in force. Asking again replaces it, so
// an abandoned attempt costs nothing and leaves nothing behind.
func (s *Service) SetupTwoFactor(ctx context.Context, p *authz.Principal, in SetupTwoFactorInput) (*TwoFactorSetup, error) {
	if err := s.requirePassword(ctx, p.UserID, in.Password); err != nil {
		return nil, err
	}
	return s.newSecret(ctx, p.UserID)
}

// newSecret makes and keeps, unconfirmed, a secret for the user to scan.
func (s *Service) newSecret(ctx context.Context, userID uuid.UUID) (*TwoFactorSetup, error) {
	var (
		enabled      bool
		email, phone *string
	)
	if err := s.pool.QueryRow(ctx,
		`SELECT totp_enabled, email, phone FROM users WHERE id = $1`, userID).Scan(&enabled, &email, &phone); err != nil {
		return nil, err
	}
	if enabled {
		return nil, httpx.Conflict("two_factor_already_enabled",
			"Two-factor sign-in is already on. Turn it off first to set it up again.")
	}
	account := deref(email)
	if account == "" {
		account = deref(phone)
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: twoFactorIssuer, AccountName: account})
	if err != nil {
		return nil, err
	}
	sealed, err := s.protector.Encrypt(key.Secret(), userID.String())
	if err != nil {
		return nil, err
	}
	if err := s.savePending(ctx, userID, sealed); err != nil {
		return nil, err
	}
	png, err := qrcode.Encode(key.URL(), qrcode.Medium, 256)
	if err != nil {
		return nil, err
	}
	return &TwoFactorSetup{
		Secret:        key.Secret(),
		OtpauthURL:    key.URL(),
		QRCodeDataURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	}, nil
}

// EnableTwoFactor switches it on once the caller's app has produced a matching
// code, and returns the backup codes they will need if they lose the phone.
func (s *Service) EnableTwoFactor(ctx context.Context, p *authz.Principal, in EnableTwoFactorInput, m Meta) (*TwoFactorEnabled, error) {
	return s.enableTwoFactor(ctx, p.Scope(), p.OrgID, p.UserID, in.Code, m)
}

// enableTwoFactor checks the code against the pending secret and switches two-step on. It is the one
// place that does, for both the signed-in user and the person being made to set it up at sign-in.
func (s *Service) enableTwoFactor(ctx context.Context, scope db.Scope, orgID, userID uuid.UUID, code string, m Meta) (*TwoFactorEnabled, error) {
	var enabled bool
	if err := s.pool.QueryRow(ctx,
		`SELECT totp_enabled FROM users WHERE id = $1`, userID).Scan(&enabled); err != nil {
		return nil, err
	}
	if enabled {
		return nil, httpx.Conflict("two_factor_already_enabled", "Two-factor sign-in is already on.")
	}
	sealed, err := s.loadPending(ctx, userID)
	if err != nil {
		return nil, err
	}
	if sealed == "" {
		return nil, httpx.Unprocessable("two_factor_not_set_up", "Start the setup first, then enter a code from your app. It may have timed out.")
	}
	secret, err := s.protector.Decrypt(sealed, userID.String())
	if err != nil {
		return nil, err
	}
	if !totp.Validate(strings.TrimSpace(code), secret) {
		return nil, errInvalidCode
	}
	plain, hashed, err := newBackupCodes()
	if err != nil {
		return nil, err
	}
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET totp_enabled = true, totp_secret = $3, totp_backup_codes = $2, updated_at = now() WHERE id = $1`,
			userID, hashed, sealed); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: orgID, ActorID: userID, Action: "auth.two_factor_enabled",
			EntityType: "user", EntityID: userID, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	_ = s.dropPending(ctx, userID)
	return &TwoFactorEnabled{BackupCodes: plain}, nil
}

// DisableTwoFactor turns it off for the caller.
func (s *Service) DisableTwoFactor(ctx context.Context, p *authz.Principal, in DisableTwoFactorInput, m Meta) error {
	var required bool
	if err := s.pool.QueryRow(ctx, `SELECT totp_required FROM users WHERE id = $1`, p.UserID).Scan(&required); err != nil {
		return err
	}
	if required {
		return httpx.Forbidden("two_factor_required",
			"Your administrator requires two-step sign-in, so you cannot turn it off.")
	}
	if (in.Code == "") == (in.BackupCode == "") {
		return httpx.Unprocessable("code_required", "Enter the code from your app, or a backup code.")
	}
	if err := s.requirePassword(ctx, p.UserID, in.Password); err != nil {
		return err
	}
	ok, err := s.checkSecondFactor(ctx, p.UserID, in.Code, in.BackupCode, false)
	if err != nil {
		return err
	}
	if !ok {
		return errInvalidCode
	}
	return s.clearTwoFactor(ctx, p, p.UserID, "auth.two_factor_disabled", m)
}

// ResetMemberTwoFactor lets an organization's administrator clear two-factor for
// someone who has lost their phone and their backup codes. They then sign in
// with their password alone and can set it up again.
//
// It refuses accounts it should not be able to weaken: an administrator above
// the organization, and anyone who also belongs to another organization, since
// their account is not this organization's to change.
func (s *Service) ResetMemberTwoFactor(ctx context.Context, p *authz.Principal, memberID uuid.UUID, m Meta) error {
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
		return err
	}
	var above bool
	if err := s.pool.QueryRow(ctx,
		`SELECT is_platform_admin OR is_national_admin FROM users WHERE id = $1`, userID).Scan(&above); err != nil {
		return err
	}
	shared, err := s.usedElsewhere(ctx, userID, p.OrgID)
	if err != nil {
		return err
	}
	if above || shared {
		return httpx.Forbidden("two_factor_reset_not_allowed",
			"This account is used beyond your organization. Ask a platform administrator to reset it.")
	}
	return s.resetTwoFactor(ctx, p, userID, "member.two_factor_reset", m)
}

// ResetAdminTwoFactor is the system tier's reset for an administrator above the
// organizations.
func (s *Service) ResetAdminTwoFactor(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta) error {
	var isAdmin bool
	if err := s.pool.QueryRow(ctx,
		`SELECT is_platform_admin OR is_national_admin FROM users WHERE id = $1`, id).Scan(&isAdmin); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("admin_not_found", "No such administrator.")
		}
		return err
	}
	if !isAdmin {
		return httpx.NotFound("admin_not_found", "No such administrator.")
	}
	return s.resetTwoFactor(ctx, p, id, "admin.two_factor_reset", m)
}

// resetTwoFactor clears it for somebody else and ends their sessions, because
// whoever held them did so on the strength of a second factor that is now gone.
func (s *Service) resetTwoFactor(ctx context.Context, p *authz.Principal, userID uuid.UUID, action string, m Meta) error {
	if userID == p.UserID {
		return httpx.Unprocessable("cannot_reset_own_two_factor",
			"Turn off your own two-factor sign-in from your account, with a code.")
	}
	if err := s.clearTwoFactor(ctx, p, userID, action, m); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	return err
}

func (s *Service) clearTwoFactor(ctx context.Context, p *authz.Principal, userID uuid.UUID, action string, m Meta) error {
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET totp_enabled = false, totp_secret = NULL, totp_backup_codes = '{}', updated_at = now() WHERE id = $1`,
			userID); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action,
			EntityType: "user", EntityID: userID, RequestID: m.RequestID})
	})
}
