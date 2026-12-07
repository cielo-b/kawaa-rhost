package server_test

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"kawaa/internal/platform/config"
	"kawaa/internal/platform/testdb"
	"kawaa/internal/server"
)

func TestSignInIsLimitedByAddressAndRefreshIsNot(t *testing.T) {
	pool := testdb.New(t)
	h, err := server.New(server.Deps{
		Cfg: config.Config{
			Env: "test", JWTSecret: []byte(strings.Repeat("k", 32)), DataKey: []byte(strings.Repeat("d", 32)),
			AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour, SignInPerMinute: 2,
		},
		Pool: pool, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	a := &api{t: t, h: h, pool: pool}
	wrong := map[string]any{"identifier": "nobody@kawaa.test", "password": "wrong-password"}
	a.expect(a.call("POST", "/api/v1/auth/login", "", wrong), 401)
	a.expect(a.call("POST", "/api/v1/auth/login", "", wrong), 401)
	refused := a.expect(a.call("POST", "/api/v1/auth/login", "", wrong), 429)
	if str(refused, "code") != "too_many_requests" {
		t.Fatalf("refused: %s", refused.Raw)
	}
	// The allowance is shared with the second sign-in step, and does not touch a signed-in session's renewal.
	a.expect(a.call("POST", "/api/v1/auth/2fa/verify", "", map[string]any{"challenge_token": "x", "code": "123456"}), 429)
	a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": "unknown"}), 401)
}
