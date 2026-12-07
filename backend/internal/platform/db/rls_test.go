package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"kawaa/internal/platform/db"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/testdb"
)

// These tests bypass the API and query as the application role directly, proving
// that PostgreSQL itself isolates tenants even if an API query forgets a filter.
func TestRowLevelSecurityIsolatesTenants(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	orgA, orgB := ids.New(), ids.New()
	platform := db.Scope{PlatformAdmin: true}

	must(t, db.InTx(ctx, pool, platform, func(tx pgx.Tx) error {
		for _, o := range []struct {
			id   uuid.UUID
			code string
		}{{orgA, "COOP-A"}, {orgB, "COOP-B"}} {
			if _, err := tx.Exec(ctx, `INSERT INTO organizations (id, code, name, type) VALUES ($1, $2, $2, 'cooperative')`, o.id, o.code); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO facilities (id, organization_id, code, name, type) VALUES ($1, $2, 'SITE-1', 'Site 1', 'collection_site')`, ids.New(), o.id); err != nil {
				return err
			}
		}
		return nil
	}))

	count := func(s db.Scope, query string) int {
		var n int
		must(t, db.InTx(ctx, pool, s, func(tx pgx.Tx) error { return tx.QueryRow(ctx, query).Scan(&n) }))
		return n
	}

	// No filter in the query: RLS alone must restrict the rows.
	if n := count(db.Scope{OrgID: orgA}, `SELECT count(*) FROM facilities`); n != 1 {
		t.Fatalf("org A should see 1 facility, saw %d", n)
	}
	if n := count(db.Scope{OrgID: orgA}, `SELECT count(*) FROM facilities WHERE organization_id = '`+orgB.String()+`'`); n != 0 {
		t.Fatalf("org A must not see org B facilities, saw %d", n)
	}
	if n := count(db.Scope{}, `SELECT count(*) FROM facilities`); n != 0 {
		t.Fatalf("no scope must see nothing, saw %d", n)
	}
	if n := count(db.Scope{OrgID: orgA}, `SELECT count(*) FROM organizations`); n != 1 {
		t.Fatalf("org A should see only itself, saw %d organizations", n)
	}
	if n := count(platform, `SELECT count(*) FROM facilities`); n != 2 {
		t.Fatalf("platform admin should see all facilities, saw %d", n)
	}

	// Writing into another tenant is rejected by the database.
	err := db.InTx(ctx, pool, db.Scope{OrgID: orgA}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO facilities (id, organization_id, code, name, type) VALUES ($1, $2, 'SITE-X', 'X', 'collection_site')`, ids.New(), orgB)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("expected RLS violation (42501), got %v", err)
	}

	// Updating another tenant's rows silently matches nothing.
	must(t, db.InTx(ctx, pool, db.Scope{OrgID: orgA}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE facilities SET name = 'hijacked' WHERE organization_id = $1`, orgB)
		if err == nil && tag.RowsAffected() != 0 {
			t.Fatalf("org A updated %d org B rows", tag.RowsAffected())
		}
		return err
	}))

	// The audit log is append-only for the application role.
	err = db.InTx(ctx, pool, platform, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM audit_logs`)
		return err
	})
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("expected permission denied deleting audit logs, got %v", err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
