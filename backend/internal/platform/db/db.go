// Package db provides the connection pool and tenant-scoped transactions.
//
// Every query from the API must run inside InTx with a Scope, so PostgreSQL
// row-level security sees who is asking and which organization they act for.
package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers pgx5://
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/migrations"
)

// Connect opens a pool that times its statements (see SlowestQueries).
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db connect: %w", err)
	}
	cfg.ConnConfig.Tracer = newQueryStats()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db ping: %w", err)
	}
	return pool, nil
}

// Scope is the security context of one transaction.
type Scope struct {
	UserID uuid.UUID
	OrgID  uuid.UUID // uuid.Nil = no active organization
	// PlatformAdmin enables platform-wide access in RLS. Only set it when a
	// platform administrator acts without an active organization.
	PlatformAdmin bool
}

// SetScope applies a scope to the current transaction (transaction-local settings).
func SetScope(ctx context.Context, tx pgx.Tx, s Scope) error {
	pa := "off"
	if s.PlatformAdmin {
		pa = "on"
	}
	_, err := tx.Exec(ctx,
		`SELECT set_config('app.user_id', $1, true), set_config('app.org_id', $2, true), set_config('app.platform_admin', $3, true)`,
		uuidString(s.UserID), uuidString(s.OrgID), pa)
	return err
}

// InTx runs fn in a transaction with the given scope. The transaction commits if
// fn returns nil and rolls back otherwise.
func InTx(ctx context.Context, pool *pgxpool.Pool, s Scope, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	if err := SetScope(ctx, tx, s); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// NullUUID converts uuid.Nil to SQL NULL.
func NullUUID(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

// NullString converts "" to SQL NULL.
func NullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// IsUniqueViolation reports whether err is a PostgreSQL unique-constraint violation.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// IsForeignKeyViolation reports whether err is a PostgreSQL foreign-key
// violation. Composite keys to (id, organization_id) mean an id belonging to
// another tenant fails here, so this turns that into a field error rather than
// a 500 (ADR 0001, item 5).
func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// UUIDStrings converts ids for use with a `$n::uuid[]` parameter.
func UUIDStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

// NewMigrator returns a migrator for the embedded migrations. url must use the
// schema-owner credentials.
func NewMigrator(url string) (*migrate.Migrate, error) {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	for _, prefix := range []string{"postgres://", "postgresql://"} {
		if strings.HasPrefix(url, prefix) {
			url = "pgx5://" + strings.TrimPrefix(url, prefix)
			break
		}
	}
	return migrate.NewWithSourceInstance("iofs", src, url)
}

func uuidString(u uuid.UUID) string {
	if u == uuid.Nil {
		return ""
	}
	return u.String()
}
