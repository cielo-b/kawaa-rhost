package identity

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/redis/go-redis/v9"

	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/pii"
	"kawaa/internal/platform/testdb"
)

func problemCode(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// testRedis connects to the development Redis (docker compose -f deploy/docker-compose.yml
// up -d redis), or the one KAWAA_REDIS_URL names. It skips when there is none, unless
// KAWAA_TEST_REQUIRE_DB=1, as the database helper does.
func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("KAWAA_REDIS_URL")
	if url == "" {
		url = "redis://localhost:6380/15"
	}
	opts, err := redis.ParseURL(url)
	if err == nil {
		rdb := redis.NewClient(opts)
		if err = rdb.Ping(context.Background()).Err(); err == nil {
			t.Cleanup(func() { _ = rdb.Close() })
			return rdb
		}
	}
	if os.Getenv("KAWAA_TEST_REQUIRE_DB") == "1" {
		t.Fatalf("redis: %v", err)
	}
	t.Skipf("redis unavailable: %v", err)
	return nil
}

func TestTwoFactorSignIn(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()

	protector, err := pii.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(pool, auth.NewIssuer([]byte("0123456789abcdef0123456789abcdef"), time.Minute), protector, testRedis(t), time.Hour, time.Minute)

	const password = "correct horse battery"
	id, err := CreatePlatformAdmin(ctx, pool, "boss@example.org", "", "Boss", password)
	if err != nil {
		t.Fatal(err)
	}
	p := &authz.Principal{UserID: id}
	login := LoginInput{Identifier: "boss@example.org", Password: password, DeviceID: "d1"}

	// Off by default: a password is enough, as it was before two-factor existed.
	res, ch, err := svc.Login(ctx, login, Meta{})
	if err != nil || res == nil || ch != nil {
		t.Fatalf("plain login: res=%v ch=%v err=%v", res, ch, err)
	}

	// Setup needs the password.
	if _, err := svc.SetupTwoFactor(ctx, p, SetupTwoFactorInput{Password: "wrong"}); problemCode(err) != "incorrect_password" {
		t.Fatalf("setup with wrong password: %v", err)
	}
	setup, err := svc.SetupTwoFactor(ctx, p, SetupTwoFactorInput{Password: password})
	if err != nil || setup.Secret == "" || setup.QRCodeDataURL == "" {
		t.Fatalf("setup: %+v %v", setup, err)
	}

	// The unconfirmed secret waits in Redis, not on the user's row.
	var onRow *string
	if err := pool.QueryRow(ctx, `SELECT totp_secret FROM users WHERE id = $1`, id).Scan(&onRow); err != nil || onRow != nil {
		t.Fatalf("pending secret must not be stored in Postgres: %v %v", onRow, err)
	}

	// Pending is not in force: login still needs no code.
	if _, ch, _ := svc.Login(ctx, login, Meta{}); ch != nil {
		t.Fatal("a secret that was never confirmed must not lock the account")
	}

	// A wrong code does not enable it.
	if _, err := svc.EnableTwoFactor(ctx, p, EnableTwoFactorInput{Code: "000000"}, Meta{}); problemCode(err) != "invalid_two_factor_code" {
		t.Fatalf("enable with wrong code: %v", err)
	}
	code, _ := totp.GenerateCode(setup.Secret, time.Now())
	enabled, err := svc.EnableTwoFactor(ctx, p, EnableTwoFactorInput{Code: code}, Meta{})
	if err != nil || len(enabled.BackupCodes) != backupCodeCount {
		t.Fatalf("enable: %+v %v", enabled, err)
	}

	// The secret is sealed at rest.
	var stored string
	if err := pool.QueryRow(ctx, `SELECT totp_secret FROM users WHERE id = $1`, id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == setup.Secret {
		t.Fatal("secret stored in the clear")
	}

	// Now a password earns a challenge, not tokens.
	res, ch, err = svc.Login(ctx, login, Meta{})
	if err != nil || res != nil || ch == nil || !ch.TwoFactorRequired {
		t.Fatalf("login with two-factor: res=%v ch=%v err=%v", res, ch, err)
	}

	// A wrong code is refused; the right one completes the sign-in.
	if _, err := svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, Code: "000000"}, Meta{}); problemCode(err) != "invalid_two_factor_code" {
		t.Fatalf("wrong code: %v", err)
	}
	code, _ = totp.GenerateCode(setup.Secret, time.Now())
	done, err := svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, Code: code}, Meta{})
	if err != nil || done.AccessToken == "" {
		t.Fatalf("verify: %+v %v", done, err)
	}
	// The challenge is single-use.
	if _, err := svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, Code: code}, Meta{}); problemCode(err) != "two_factor_challenge_expired" {
		t.Fatalf("reused challenge: %v", err)
	}

	// A backup code works once.
	_, ch, _ = svc.Login(ctx, login, Meta{})
	if _, err := svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, BackupCode: enabled.BackupCodes[0]}, Meta{}); err != nil {
		t.Fatalf("backup code: %v", err)
	}
	_, ch, _ = svc.Login(ctx, login, Meta{})
	if _, err := svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, BackupCode: enabled.BackupCodes[0]}, Meta{}); problemCode(err) != "invalid_two_factor_code" {
		t.Fatalf("used backup code: %v", err)
	}
	if st, _ := svc.TwoFactorStatus(ctx, p); st.BackupCodesRemaining != backupCodeCount-1 {
		t.Fatalf("remaining: %+v", st)
	}

	// Guessing is capped: after five attempts even the right code is refused.
	_, ch, _ = svc.Login(ctx, login, Meta{})
	for range maxChallengeAttempt {
		_, _ = svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, Code: "000000"}, Meta{})
	}
	code, _ = totp.GenerateCode(setup.Secret, time.Now())
	if _, err := svc.VerifyTwoFactor(ctx, VerifyTwoFactorInput{ChallengeToken: ch.ChallengeToken, Code: code}, Meta{}); problemCode(err) != "two_factor_locked" {
		t.Fatalf("after too many attempts: %v", err)
	}

	// Turning it off needs the password and a code.
	if err := svc.DisableTwoFactor(ctx, p, DisableTwoFactorInput{Password: password, Code: "000000"}, Meta{}); problemCode(err) != "invalid_two_factor_code" {
		t.Fatalf("disable with wrong code: %v", err)
	}
	code, _ = totp.GenerateCode(setup.Secret, time.Now())
	if err := svc.DisableTwoFactor(ctx, p, DisableTwoFactorInput{Password: password, Code: code}, Meta{}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if res, ch, _ := svc.Login(ctx, login, Meta{}); res == nil || ch != nil {
		t.Fatal("after disabling, a password should be enough again")
	}

	// Cannot reset your own from the admin route.
	if err := svc.ResetAdminTwoFactor(ctx, p, id, Meta{}); problemCode(err) != "cannot_reset_own_two_factor" {
		t.Fatalf("self reset: %v", err)
	}
}

func TestTwoFactorUnavailableWithoutRedis(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	protector, _ := pii.New(make([]byte, 32))
	svc := NewService(pool, auth.NewIssuer([]byte("0123456789abcdef0123456789abcdef"), time.Minute), protector, nil, time.Hour, time.Minute)

	id, err := CreatePlatformAdmin(ctx, pool, "x@example.org", "", "X", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetupTwoFactor(ctx, &authz.Principal{UserID: id}, SetupTwoFactorInput{Password: "correct horse battery"}); problemCode(err) != "two_factor_unavailable" {
		t.Fatalf("setup without redis: %v", err)
	}
	// Someone who had it on is refused rather than let in on a password alone.
	if _, err := pool.Exec(ctx, `UPDATE users SET totp_enabled = true, totp_secret = 'x' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if res, _, err := svc.Login(ctx, LoginInput{Identifier: "x@example.org", Password: "correct horse battery"}, Meta{}); res != nil || problemCode(err) != "two_factor_unavailable" {
		t.Fatalf("login without redis: res=%v err=%v", res, err)
	}
}
