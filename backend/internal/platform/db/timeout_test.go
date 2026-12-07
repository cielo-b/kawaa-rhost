package db_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/testdb"
)

// The settings travel in the connection URL, so ask a real server whether they arrived.
func TestDatabaseTimeLimitsAreInForce(t *testing.T) {
	pool := testdb.New(t)
	c := pool.Config().ConnConfig
	d := config.DB{Host: c.Host, Port: strconv.Itoa(int(c.Port)), Name: c.Database, SSLMode: "disable", User: c.User, Password: c.Password,
		Timeouts: config.Timeouts{Statement: 50 * time.Millisecond, Lock: 2 * time.Second, IdleTx: time.Minute}}
	limited, err := db.Connect(context.Background(), d.AppURL())
	if err != nil {
		t.Fatal(err)
	}
	defer limited.Close()
	var lock, idle string
	if err := limited.QueryRow(context.Background(),
		`SELECT current_setting('lock_timeout'), current_setting('idle_in_transaction_session_timeout')`).Scan(&lock, &idle); err != nil {
		t.Fatal(err)
	}
	if lock != "2s" || idle != "1min" {
		t.Fatalf("lock %q, idle in transaction %q", lock, idle)
	}
	_, err = limited.Exec(context.Background(), `SELECT pg_sleep(2)`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Fatalf("a slow statement was not cut off: %v", err)
	}
}
