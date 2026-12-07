package collection

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
)

// A phone numbers its own receipts and slips so that it can print them with no
// connection: <SITE>-<DEVICE>-000042, ...-P00007 for pickups, ...-T0003 for
// loads. Only the phone keeps the count, so a phone that lost it (reinstalled,
// or its data cleared) would start again at 1 under the same device code and
// have everything refused as already taken. The server therefore tells a phone
// how far its device code has got.

// LastNumbers is the highest count already stored for one device code, over all
// sites; zero where there is none.
type LastNumbers struct {
	Receipt  int64 `json:"receipt"`
	Pickup   int64 `json:"pickup"`
	Dispatch int64 `json:"dispatch"`
}

func lastNumbers(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, deviceCode string) (LastNumbers, error) {
	// deviceCode is the server's own (D001), so it is safe inside the pattern.
	var n LastNumbers
	err := tx.QueryRow(ctx,
		`SELECT
		   (SELECT COALESCE(max(substring(receipt_number FROM '-' || $2 || '-([0-9]{1,12})$')::bigint), 0)
		      FROM deliveries WHERE organization_id = $1),
		   (SELECT COALESCE(max(substring(slip_number FROM '-' || $2 || '-P([0-9]{1,12})$')::bigint), 0)
		      FROM pickups WHERE organization_id = $1),
		   (SELECT COALESCE(max(substring(slip_number FROM '-' || $2 || '-T([0-9]{1,12})$')::bigint), 0)
		      FROM dispatches WHERE organization_id = $1)`,
		orgID, deviceCode).Scan(&n.Receipt, &n.Pickup, &n.Dispatch)
	return n, err
}

// LastNumbersFor reads them in a transaction of its own.
func LastNumbersFor(ctx context.Context, pool *pgxpool.Pool, p *authz.Principal, deviceCode string) (LastNumbers, error) {
	var out LastNumbers
	err := db.InTx(ctx, pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = lastNumbers(ctx, tx, p.OrgID, deviceCode)
		return err
	})
	return out, err
}
