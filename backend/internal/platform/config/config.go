// Package config loads runtime configuration from environment variables.
package config

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env       string // development | test | production
	HTTPAddr  string
	DB        DB
	JWTSecret []byte
	// DataKey is the 32-byte master key for encrypting personal data such as
	// national IDs (KAWAA_DATA_KEY, base64). Losing it loses that data.
	DataKey         []byte
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	// RefreshReuseGrace lets a client retry a refresh whose response was lost on a
	// bad network without being treated as token theft.
	RefreshReuseGrace time.Duration
	// PhoneIdleTimeout is how long a registered phone may go without renewing its session
	// (KAWAA_PHONE_IDLE_TIMEOUT, default 168h). Field agents work for days without a network, so it
	// is longer than the idle timeout of Security. 0 leaves only the refresh token's lifetime.
	PhoneIdleTimeout time.Duration
	TrustedProxies   []string
	// PasswordChecks is how many passwords may be hashed or checked at once, each
	// taking about 19 MB (KAWAA_PASSWORD_CHECKS). 0 means one for each CPU, at least two.
	PasswordChecks int
	// SignInPerMinute is how many sign-in requests one client address may make in a
	// minute (KAWAA_SIGNIN_PER_MINUTE, default 60). 0 turns the limit off.
	SignInPerMinute int
	// RequestTimeout is how long one request may take, waiting for a database
	// connection included (KAWAA_REQUEST_TIMEOUT, default 45s). 0 sets no limit.
	RequestTimeout time.Duration
	// MaxInFlight is how many requests are handled at once; more are answered 503
	// (KAWAA_MAX_IN_FLIGHT, default 200). 0 sets no limit.
	MaxInFlight int
	// MaxBodyBytes is the largest request body, file uploads apart, which have
	// their own limit (KAWAA_MAX_BODY_KB, default 2048). 0 sets no limit.
	MaxBodyBytes int64
	// CORSOrigins are browser origins allowed to call the API (KAWAA_CORS_ORIGINS,
	// comma-separated), e.g. the field app's web preview. Empty = none.
	CORSOrigins []string
	// S3 is where attached files (payment slips, receipts) are kept: MinIO or any S3-compatible
	// store. Without an endpoint, attaching is switched off and the rest of the API works.
	S3 S3
	// RedisURL is where short-lived sign-in state is kept: the challenge between a
	// password and its two-factor code, and a secret awaiting its first code
	// (KAWAA_REDIS_URL, e.g. redis://localhost:6380/0). Empty switches two-factor
	// off; the rest of the API works.
	RedisURL string
	// AppDir is the folder holding the Android app (kawaa.apk) that people install by scanning the QR code on
	// the dashboard (KAWAA_APP_DIR, default "downloads"). Without the file, the download says it is not there yet.
	AppDir string
	// Security is the platform's session rules. They live here, in the environment, not in the
	// database: a system administrator changes them on the Security page and the API writes them back
	// to the .env file (see identity.SecurityStore).
	Security Security
}

// Security is idle sign-out and the failed-login lockout. A zero turns either off.
type Security struct {
	IdleTimeoutMinutes int // KAWAA_IDLE_TIMEOUT_MINUTES, 0 or 5-1440, default 30
	MaxFailedLogins    int // KAWAA_MAX_FAILED_LOGINS, 0 or 3-20, default 5
	LockoutMinutes     int // KAWAA_LOCKOUT_MINUTES, 1-1440, default 15
	// AppServerChoice lets the phone app's sign-in screen set the server address.
	AppServerChoice bool // KAWAA_APP_SERVER_CHOICE, true or false, default false
}

// Validate says what is wrong with the numbers, in words fit for the Security page.
func (v Security) Validate() error {
	var errs []error
	if v.IdleTimeoutMinutes != 0 && (v.IdleTimeoutMinutes < 5 || v.IdleTimeoutMinutes > 1440) {
		errs = append(errs, errors.New("idle_timeout_minutes must be 0 (off) or 5 to 1440"))
	}
	if v.MaxFailedLogins != 0 && (v.MaxFailedLogins < 3 || v.MaxFailedLogins > 20) {
		errs = append(errs, errors.New("max_failed_logins must be 0 (off) or 3 to 20"))
	}
	if v.LockoutMinutes < 1 || v.LockoutMinutes > 1440 {
		errs = append(errs, errors.New("lockout_minutes must be 1 to 1440"))
	}
	return errors.Join(errs...)
}

// S3 holds the object store settings (KAWAA_S3_*).
type S3 struct {
	Endpoint  string // e.g. http://localhost:9100
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string
}

// Enabled says whether a store is configured.
func (s S3) Enabled() bool { return s.Endpoint != "" }

func Load() (Config, error) {
	c := Config{
		Env:      env("KAWAA_ENV", "development"),
		HTTPAddr: env("KAWAA_HTTP_ADDR", ":8080"),
		DB: DB{
			Host:            env("KAWAA_DB_HOST", "localhost"),
			Port:            env("KAWAA_DB_PORT", "5432"),
			Name:            env("KAWAA_DB_NAME", "kawaa_db"),
			SSLMode:         env("KAWAA_DB_SSLMODE", "disable"),
			User:            env("KAWAA_DB_USER", "kawaa_app"),
			Password:        os.Getenv("KAWAA_DB_PASSWORD"),
			MigrateUser:     env("KAWAA_DB_MIGRATE_USER", "postgres"),
			MigratePassword: os.Getenv("KAWAA_DB_MIGRATE_PASSWORD"),
		},
		JWTSecret: []byte(os.Getenv("KAWAA_JWT_SECRET")),
		RedisURL:  strings.TrimSpace(os.Getenv("KAWAA_REDIS_URL")),
		AppDir:    env("KAWAA_APP_DIR", "downloads"),
		S3: S3{
			Endpoint:  strings.TrimSpace(os.Getenv("KAWAA_S3_ENDPOINT")),
			Bucket:    env("KAWAA_S3_BUCKET", "kawaa-attachments"),
			AccessKey: os.Getenv("KAWAA_S3_ACCESS_KEY"),
			SecretKey: os.Getenv("KAWAA_S3_SECRET_KEY"),
			Region:    env("KAWAA_S3_REGION", "us-east-1"),
		},
	}
	if p := strings.TrimSpace(os.Getenv("KAWAA_TRUSTED_PROXIES")); p != "" {
		for _, s := range strings.Split(p, ",") {
			c.TrustedProxies = append(c.TrustedProxies, strings.TrimSpace(s))
		}
	}
	if o := strings.TrimSpace(os.Getenv("KAWAA_CORS_ORIGINS")); o != "" {
		c.CORSOrigins = strings.Split(o, ",")
	}
	var err error
	if c.DB.Pool, err = loadPool(); err != nil {
		return c, err
	}
	if c.PasswordChecks, err = integer("KAWAA_PASSWORD_CHECKS", 0); err != nil {
		return c, err
	}
	if c.PasswordChecks < 0 || c.PasswordChecks > 1000 {
		return c, errors.New("KAWAA_PASSWORD_CHECKS must be 1 to 1000, or 0 for the default")
	}
	if c.SignInPerMinute, err = integer("KAWAA_SIGNIN_PER_MINUTE", 60); err != nil {
		return c, err
	}
	if c.SignInPerMinute < 0 || c.SignInPerMinute > 100000 {
		return c, errors.New("KAWAA_SIGNIN_PER_MINUTE must be 1 to 100000, or 0 to turn the limit off")
	}
	for _, t := range []struct {
		key  string
		def  time.Duration
		into *time.Duration
	}{
		{"KAWAA_REQUEST_TIMEOUT", 45 * time.Second, &c.RequestTimeout},
		{"KAWAA_DB_STATEMENT_TIMEOUT", 30 * time.Second, &c.DB.Timeouts.Statement},
		{"KAWAA_DB_LOCK_TIMEOUT", 10 * time.Second, &c.DB.Timeouts.Lock},
		{"KAWAA_DB_IDLE_TX_TIMEOUT", time.Minute, &c.DB.Timeouts.IdleTx},
	} {
		if *t.into, err = duration(t.key, t.def); err != nil {
			return c, err
		}
		// Anything under a millisecond would reach PostgreSQL as "no limit".
		if *t.into < 0 || (*t.into > 0 && *t.into < time.Millisecond) {
			return c, fmt.Errorf("%s must be 0 (no limit) or at least 1ms", t.key)
		}
	}
	if c.MaxInFlight, err = integer("KAWAA_MAX_IN_FLIGHT", 200); err != nil {
		return c, err
	}
	if c.MaxInFlight < 0 || c.MaxInFlight > 100000 {
		return c, errors.New("KAWAA_MAX_IN_FLIGHT must be 1 to 100000, or 0 for no limit")
	}
	kb, err := integer("KAWAA_MAX_BODY_KB", 2048)
	if err != nil {
		return c, err
	}
	// Under 64 KB an ordinary sync from a phone would not fit.
	if kb < 0 || kb > 102400 || (kb > 0 && kb < 64) {
		return c, errors.New("KAWAA_MAX_BODY_KB must be 64 to 102400, or 0 for no limit")
	}
	c.MaxBodyBytes = int64(kb) << 10
	if k := strings.TrimSpace(os.Getenv("KAWAA_DATA_KEY")); k != "" {
		if c.DataKey, err = base64.StdEncoding.DecodeString(k); err != nil {
			return c, errors.New("KAWAA_DATA_KEY must be base64")
		}
	}
	if c.AccessTokenTTL, err = duration("KAWAA_ACCESS_TOKEN_TTL", 15*time.Minute); err != nil {
		return c, err
	}
	if c.RefreshTokenTTL, err = duration("KAWAA_REFRESH_TOKEN_TTL", 30*24*time.Hour); err != nil {
		return c, err
	}
	if c.RefreshReuseGrace, err = duration("KAWAA_REFRESH_REUSE_GRACE", 2*time.Minute); err != nil {
		return c, err
	}
	if c.PhoneIdleTimeout, err = duration("KAWAA_PHONE_IDLE_TIMEOUT", 7*24*time.Hour); err != nil {
		return c, err
	}
	if c.PhoneIdleTimeout < 0 {
		return c, errors.New("KAWAA_PHONE_IDLE_TIMEOUT must be 0 (no limit) or a positive duration such as 168h")
	}
	if c.Security.IdleTimeoutMinutes, err = integer("KAWAA_IDLE_TIMEOUT_MINUTES", 30); err != nil {
		return c, err
	}
	if c.Security.MaxFailedLogins, err = integer("KAWAA_MAX_FAILED_LOGINS", 5); err != nil {
		return c, err
	}
	if c.Security.LockoutMinutes, err = integer("KAWAA_LOCKOUT_MINUTES", 15); err != nil {
		return c, err
	}
	if v := strings.TrimSpace(os.Getenv("KAWAA_APP_SERVER_CHOICE")); v != "" {
		if c.Security.AppServerChoice, err = strconv.ParseBool(v); err != nil {
			return c, fmt.Errorf("KAWAA_APP_SERVER_CHOICE must be true or false, not %q", v)
		}
	}
	if err := c.Security.Validate(); err != nil {
		return c, fmt.Errorf("session security settings in the environment: %w", err)
	}
	return c, nil
}

// ValidateAPI checks the settings the API server needs.
func (c Config) ValidateAPI() error {
	var errs []error
	if c.DB.Password == "" {
		errs = append(errs, errors.New("KAWAA_DB_PASSWORD is required"))
	}
	if len(c.JWTSecret) < 32 {
		errs = append(errs, errors.New("KAWAA_JWT_SECRET must be at least 32 bytes"))
	}
	if len(c.DataKey) != 32 {
		errs = append(errs, errors.New("KAWAA_DATA_KEY must be 32 random bytes, base64-encoded (generate: openssl rand -base64 32)"))
	}
	if c.S3.Enabled() && (c.S3.AccessKey == "" || c.S3.SecretKey == "") {
		errs = append(errs, errors.New("KAWAA_S3_ACCESS_KEY and KAWAA_S3_SECRET_KEY are required when KAWAA_S3_ENDPOINT is set"))
	}
	if c.Env == "production" && !c.S3.Enabled() {
		errs = append(errs, errors.New("KAWAA_S3_ENDPOINT is required in production: payment slips need somewhere to be kept"))
	}
	if c.Env == "production" && c.RedisURL == "" {
		errs = append(errs, errors.New("KAWAA_REDIS_URL is required in production: two-factor sign-in keeps its challenges there"))
	}
	return errors.Join(errs...)
}

// ValidateMigrate checks the settings the migrate command needs.
func (c Config) ValidateMigrate() error {
	if c.DB.MigratePassword == "" {
		return errors.New("KAWAA_DB_MIGRATE_PASSWORD is required")
	}
	return nil
}

// DB holds the PostgreSQL connection settings. Two logins are used: the
// restricted application role (row-level security always applies) and the
// schema owner, which only the migrate command and tests use.
type DB struct {
	Host            string
	Port            string
	Name            string
	SSLMode         string
	User            string
	Password        string
	MigrateUser     string
	MigratePassword string
	Pool            Pool
	Timeouts        Timeouts
}

// Timeouts are the database's own limits on the API's connections, so that stuck
// work gives its connection back. A zero sets no limit.
type Timeouts struct {
	Statement time.Duration // KAWAA_DB_STATEMENT_TIMEOUT, one statement, default 30s
	Lock      time.Duration // KAWAA_DB_LOCK_TIMEOUT, waiting for a lock, default 10s
	IdleTx    time.Duration // KAWAA_DB_IDLE_TX_TIMEOUT, a transaction doing nothing, default 1m
}

// Pool sizes the API's connection pool. A zero leaves the driver's default.
type Pool struct {
	MaxConns        int           // KAWAA_DB_MAX_CONNS, default the number of CPUs and at least 4
	MinConns        int           // KAWAA_DB_MIN_CONNS, kept open even when idle, default 0
	MaxConnLifetime time.Duration // KAWAA_DB_MAX_CONN_LIFETIME, default 1h
	MaxConnIdleTime time.Duration // KAWAA_DB_MAX_CONN_IDLE_TIME, default 30m
}

func loadPool() (Pool, error) {
	var p Pool
	var err error
	if p.MaxConns, err = integer("KAWAA_DB_MAX_CONNS", 0); err != nil {
		return p, err
	}
	if p.MinConns, err = integer("KAWAA_DB_MIN_CONNS", 0); err != nil {
		return p, err
	}
	if p.MaxConnLifetime, err = duration("KAWAA_DB_MAX_CONN_LIFETIME", 0); err != nil {
		return p, err
	}
	if p.MaxConnIdleTime, err = duration("KAWAA_DB_MAX_CONN_IDLE_TIME", 0); err != nil {
		return p, err
	}
	switch {
	case p.MaxConns < 0 || p.MaxConns > 1000:
		err = errors.New("KAWAA_DB_MAX_CONNS must be 1 to 1000, or 0 for the default")
	case p.MinConns < 0:
		err = errors.New("KAWAA_DB_MIN_CONNS cannot be negative")
	case p.MinConns > 0 && p.MinConns > p.MaxConns:
		err = errors.New("KAWAA_DB_MIN_CONNS needs KAWAA_DB_MAX_CONNS set at least as large")
	case p.MaxConnLifetime < 0 || p.MaxConnIdleTime < 0:
		err = errors.New("KAWAA_DB_MAX_CONN_LIFETIME and KAWAA_DB_MAX_CONN_IDLE_TIME cannot be negative")
	}
	return p, err
}

// AppURL is the connection URL for the API (restricted role). It carries the
// pool settings, which pgxpool reads from the URL.
func (d DB) AppURL() string {
	u, _ := url.Parse(d.URL(d.User, d.Password, d.Name)) // built just above, so it parses
	q := u.Query()
	if d.Pool.MaxConns > 0 {
		q.Set("pool_max_conns", strconv.Itoa(d.Pool.MaxConns))
	}
	if d.Pool.MinConns > 0 {
		q.Set("pool_min_conns", strconv.Itoa(d.Pool.MinConns))
	}
	if d.Pool.MaxConnLifetime > 0 {
		q.Set("pool_max_conn_lifetime", d.Pool.MaxConnLifetime.String())
	}
	if d.Pool.MaxConnIdleTime > 0 {
		q.Set("pool_max_conn_idle_time", d.Pool.MaxConnIdleTime.String())
	}
	// Not pool settings: pgx passes these to PostgreSQL, which takes milliseconds.
	for name, limit := range map[string]time.Duration{
		"statement_timeout":                   d.Timeouts.Statement,
		"lock_timeout":                        d.Timeouts.Lock,
		"idle_in_transaction_session_timeout": d.Timeouts.IdleTx,
	} {
		if limit > 0 {
			q.Set(name, strconv.FormatInt(limit.Milliseconds(), 10))
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// MigrateURL is the connection URL for migrations (schema owner).
func (d DB) MigrateURL() string { return d.URL(d.MigrateUser, d.MigratePassword, d.Name) }

// URL builds a connection URL. Credentials are escaped, so passwords may
// contain any characters.
func (d DB) URL(user, password, database string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(d.Host, d.Port),
		Path:     "/" + database,
		RawQuery: url.Values{"sslmode": {d.SSLMode}}.Encode(),
	}
	return u.String()
}

// LoadDotEnv reads KEY=VALUE lines from path into the environment without
// overriding variables that are already set. A missing file is not an error.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); !set {
			_ = os.Setenv(k, v)
		}
	}
	return s.Err()
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func integer(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be a whole number", key)
	}
	return n, nil
}

func duration(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

// UpdateDotEnv sets KEY=VALUE for each key in updates, in the file at path, and in this process's
// environment. Other lines, comments and their order are kept: a key already in the file is replaced
// where it stands, and a missing one is added at the end. The file is written to a new file beside it
// and moved into place, so a crash cannot leave it half written, and keeps its permissions.
func UpdateDotEnv(path string, updates map[string]string) error {
	for k, v := range updates {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mode := fs.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}

	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(raw) == 0 {
		lines = nil
	}
	done := map[string]bool{}
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, _, ok := strings.Cut(t, "=")
		k = strings.TrimSpace(k)
		if v, wanted := updates[k]; ok && wanted {
			lines[i] = k + "=" + v
			done[k] = true
		}
	}
	var missing []string
	for k := range updates {
		if !done[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	for _, k := range missing {
		lines = append(lines, k+"="+updates[k])
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".env.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
