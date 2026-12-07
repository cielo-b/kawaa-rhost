package identity

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// SecuritySettings are the platform's sign-in and session rules, set by a system administrator. A zero turns the
// idle timeout or the lockout off.
type SecuritySettings struct {
	IdleTimeoutMinutes int `json:"idle_timeout_minutes" binding:"min=0,max=1440"`
	MaxFailedLogins    int `json:"max_failed_logins" binding:"min=0,max=20"`
	LockoutMinutes     int `json:"lockout_minutes" binding:"min=1,max=1440"`
	// AppServerChoice shows the server address on the phone app's sign-in screen.
	AppServerChoice bool `json:"app_server_choice"`
}

// idleAllowance is added to the idle timeout when the server judges a refresh. The access token is
// short-lived, so a person who is using the dashboard refreshes every so often; the allowance keeps
// that from looking like inactivity. The dashboard enforces the exact minute itself.
const idleAllowance = 20 * time.Minute

// isRegisteredPhone says whether a session belongs to an Android or iOS device that this user
// registered and nobody has revoked.
func isRegisteredPhone(ctx context.Context, tx pgx.Tx, userID, orgID uuid.UUID, deviceID string) (bool, error) {
	id, err := uuid.Parse(deviceID)
	if err != nil || orgID == uuid.Nil {
		return false, nil
	}
	if err := db.SetScope(ctx, tx, db.Scope{UserID: userID, OrgID: orgID}); err != nil {
		return false, err
	}
	var phone bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM devices d JOIN organization_members m ON m.id = d.member_id
		  WHERE d.id = $1 AND d.organization_id = $2 AND m.user_id = $3
		    AND d.platform IN ('android', 'ios') AND d.status = 'active')`,
		id, orgID, userID).Scan(&phone)
	return phone, err
}

// SecurityStore holds the session rules. They are kept in the environment, in the backend's .env
// file, not in the database: the store reads them at start and, when a system administrator changes
// them, writes them back to the file and uses them at once.
//
// It is one process's memory. Several API instances would each keep their own copy until restarted,
// so run one, or restart the others after a change.
type SecurityStore struct {
	mu      sync.RWMutex
	current SecuritySettings
	// path is the .env file to write; empty keeps changes in memory only, as tests do.
	path string
}

func NewSecurityStore(start config.Security, envFile string) *SecurityStore {
	return &SecurityStore{path: envFile, current: SecuritySettings{
		IdleTimeoutMinutes: start.IdleTimeoutMinutes,
		MaxFailedLogins:    start.MaxFailedLogins,
		LockoutMinutes:     start.LockoutMinutes,
		AppServerChoice:    start.AppServerChoice,
	}}
}

func (st *SecurityStore) Get() SecuritySettings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.current
}

// Set checks the numbers, writes them to .env and only then uses them, so what the page shows is
// what survives a restart.
func (st *SecurityStore) Set(v SecuritySettings) error {
	if err := (config.Security{IdleTimeoutMinutes: v.IdleTimeoutMinutes, MaxFailedLogins: v.MaxFailedLogins,
		LockoutMinutes: v.LockoutMinutes}).Validate(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := config.UpdateDotEnv(st.path, map[string]string{
		"KAWAA_IDLE_TIMEOUT_MINUTES": strconv.Itoa(v.IdleTimeoutMinutes),
		"KAWAA_MAX_FAILED_LOGINS":    strconv.Itoa(v.MaxFailedLogins),
		"KAWAA_LOCKOUT_MINUTES":      strconv.Itoa(v.LockoutMinutes),
		"KAWAA_APP_SERVER_CHOICE":    strconv.FormatBool(v.AppServerChoice),
	}); err != nil {
		return httpx.NewError(500, "settings_not_saved",
			"The settings could not be written to the server's .env file, so nothing was changed. Check that the API may write it.")
	}
	st.current = v
	return nil
}

// UseSecurity makes the service read its session rules from st.
func (s *Service) UseSecurity(st *SecurityStore) { s.security = st }

func (s *Service) SecuritySettings(_ context.Context) (SecuritySettings, error) {
	return s.security.Get(), nil
}

// SetSecuritySettings replaces them. System administrators only (the route checks).
func (s *Service) SetSecuritySettings(ctx context.Context, p *authz.Principal, in SecuritySettings, m Meta) (SecuritySettings, error) {
	before := s.security.Get()
	if err := s.security.Set(in); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return in, err
		}
		return in, fieldError(err)
	}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		return audit.Write(ctx, tx, audit.Entry{ActorID: p.UserID, Action: "platform.security_settings",
			EntityType: "platform", EntityID: uuid.Nil, RequestID: m.RequestID,
			Data: map[string]any{"before": before, "after": in}})
	})
	return in, err
}

// fieldError turns the first complaint of Security.Validate into an error on the field it names.
func fieldError(err error) error {
	msg := err.Error()
	if first, _, ok := strings.Cut(msg, "\n"); ok {
		msg = first
	}
	field, rest, _ := strings.Cut(msg, " ")
	return httpx.FieldErr(field, rest)
}

func lockedError(until time.Time) error {
	mins := int(time.Until(until).Minutes()) + 1
	if mins < 1 {
		mins = 1
	}
	return httpx.NewError(423, "account_locked",
		fmt.Sprintf("Too many incorrect passwords. This account is locked for about %d more minute%s.", mins, plural(mins)))
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// recordFailedLogin counts a wrong password and locks the account when the limit is reached.
func (s *Service) recordFailedLogin(ctx context.Context, userID uuid.UUID, cfg SecuritySettings, m Meta) {
	if cfg.MaxFailedLogins == 0 {
		return
	}
	_ = db.InTx(ctx, s.pool, db.Scope{UserID: userID}, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx,
			`UPDATE users SET
			   failed_logins = CASE WHEN failed_logins + 1 >= $2 THEN 0 ELSE failed_logins + 1 END,
			   locked_until  = CASE WHEN failed_logins + 1 >= $2 THEN now() + make_interval(mins => $3) ELSE locked_until END
			 WHERE id = $1 RETURNING failed_logins = 0`,
			userID, cfg.MaxFailedLogins, cfg.LockoutMinutes).Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return nil
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: userID, Action: "auth.account_locked", EntityType: "user", EntityID: userID,
			Data: map[string]any{"ip": m.IP, "minutes": cfg.LockoutMinutes}, RequestID: m.RequestID})
	})
}

func (s *Service) clearFailedLogins(ctx context.Context, userID uuid.UUID) {
	_, _ = s.pool.Exec(ctx,
		`UPDATE users SET failed_logins = 0, locked_until = NULL WHERE id = $1 AND (failed_logins <> 0 OR locked_until IS NOT NULL)`, userID)
}
