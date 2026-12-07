// Package testdb gives integration tests a fresh, migrated database.
//
// It uses the same KAWAA_DB_* settings as the API (read from backend/.env) and
// creates its databases on that server; it never touches KAWAA_DB_NAME. If the
// server is unreachable the test is skipped, unless KAWAA_TEST_REQUIRE_DB=1
// (use in CI).
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
)

// New creates a throwaway database, applies all migrations as the owner and
// returns a pool connected as the restricted application role, so tests run
// under the same row-level security as production.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	loadBackendDotEnv()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	d := cfg.DB

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Connect to the server's maintenance database to create the test database.
	admin, err := pgx.Connect(ctx, d.URL(d.MigrateUser, d.MigratePassword, "postgres"))
	if err != nil {
		if os.Getenv("KAWAA_TEST_REQUIRE_DB") == "1" {
			t.Fatalf("test database unavailable: %v", err)
		}
		t.Skipf("test database unavailable (check KAWAA_DB_* in backend/.env): %v", err)
	}

	name := "kawaa_test_" + randomHex(6)
	if _, err := admin.Exec(context.Background(), "CREATE DATABASE "+name); err != nil {
		admin.Close(context.Background())
		t.Fatalf("create database: %v", err)
	}

	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})

	m, err := db.NewMigrator(d.URL(d.MigrateUser, d.MigratePassword, name))
	if err != nil {
		t.Fatalf("migrator: %v", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate up: %v", err)
	}
	if srcErr, dbErr := m.Close(); srcErr != nil || dbErr != nil {
		t.Fatalf("migrator close: %v %v", srcErr, dbErr)
	}

	pool, err := db.Connect(context.Background(), d.URL(d.User, d.Password, name))
	if err != nil {
		t.Fatalf("connect as app role: %v", err)
	}
	t.Cleanup(pool.Close) // runs before the DROP above (LIFO)
	return pool
}

// loadBackendDotEnv loads backend/.env (found by walking up to go.mod), so tests
// use the same local database settings as the API. Real env vars take precedence.
func loadBackendDotEnv() {
	dir, err := os.Getwd()
	if err != nil {
		return
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = config.LoadDotEnv(filepath.Join(dir, ".env"))
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
