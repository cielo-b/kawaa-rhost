package server_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kawaa/internal/platform/config"
	"kawaa/internal/server"
)

// CORS needs no database: preflight requests never reach a handler.
func TestCORSAllowsOnlyConfiguredOrigins(t *testing.T) {
	h, err := server.New(server.Deps{
		Cfg: config.Config{Env: "test", JWTSecret: []byte(strings.Repeat("k", 32)), DataKey: []byte(strings.Repeat("d", 32)),
			AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour, CORSOrigins: []string{"http://localhost:8081/"}},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/sync/pull", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "GET")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	ok := do(http.MethodOptions, "http://localhost:8081")
	if ok.Code != http.StatusNoContent || ok.Header().Get("Access-Control-Allow-Origin") != "http://localhost:8081" ||
		!strings.Contains(ok.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("allowed origin preflight failed: %d %v", ok.Code, ok.Header())
	}
	if ok.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal("credentials must never be allowed")
	}
	other := do(http.MethodOptions, "https://evil.example")
	if other.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("unknown origin must not be allowed: %v", other.Header())
	}
	// Real requests from the allowed origin carry the header too (here: 401, no token).
	get := do(http.MethodGet, "http://localhost:8081")
	if get.Code != http.StatusUnauthorized || get.Header().Get("Access-Control-Allow-Origin") != "http://localhost:8081" {
		t.Fatalf("allowed origin GET: %d %v", get.Code, get.Header())
	}
}
