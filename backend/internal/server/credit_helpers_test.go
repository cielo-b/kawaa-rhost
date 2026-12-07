package server_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// backdateSale makes an approved sale look as if it was made some days ago. A sale cannot be made in the
// past, so the only way to test what happens to one that has gone unpaid for weeks is to move its date.
func backdateSale(t *testing.T, a *api, id string, days int) {
	t.Helper()
	err := db.InTx(context.Background(), a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE stock_out_requests SET decided_at = now() - make_interval(days => $2) WHERE id = $1`, id, days)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
