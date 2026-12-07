package ledger_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/testdb"
)

// The journal is the record of the cooperative's money, so the database itself, not just the Go
// code, must refuse what would corrupt it: an entry that does not balance, and any change to an
// entry once written.
func TestJournalIsBalancedAndAppendOnly(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	org := ids.New()
	scope := db.Scope{OrgID: org}
	if err := db.InTx(ctx, pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO organizations (id, code, name, type) VALUES ($1, 'COOP-L', 'Coop', 'cooperative')`, org)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var cash, bank uuid.UUID
	var entry uuid.UUID
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	if err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) (err error) {
		if cash, err = ledger.Account(ctx, tx, org, ledger.Cash); err != nil {
			return err
		}
		if bank, err = ledger.Account(ctx, tx, org, ledger.Bank); err != nil {
			return err
		}
		entry, err = ledger.Post(ctx, tx, ledger.Entry{OrgID: org, Date: day, Memo: "Moved to the bank", SourceType: "test", SourceID: ids.New(),
			Lines: []ledger.Line{{AccountID: bank, Debit: 100000}, {AccountID: cash, Credit: 100000}}})
		return err
	}); err != nil {
		t.Fatalf("a balanced entry posts: %v", err)
	}

	// The balance is what an account holds, not only what moved in the dates: looking at the days after
	// the entry, the bank still holds 1,000.00 (opened with it), and nothing moved in them.
	if err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
		rows, err := ledger.Balances(ctx, tx, org, day.AddDate(0, 0, 1), day.AddDate(0, 0, 2))
		if err != nil {
			return err
		}
		for _, b := range rows {
			if b.ID == bank && (b.Opening != "1000.00" || b.Debit != "0.00" || b.Balance != "1000.00") {
				t.Errorf("the bank holds what it was opened with: %+v", b)
			}
			if b.ID == cash && (b.Opening != "-1000.00" || b.Balance != "-1000.00") {
				t.Errorf("the cash box gave it up: %+v", b)
			}
		}
		// And through the day it moved: opened at nothing, 1,000.00 in, 1,000.00 held.
		rows, err = ledger.Balances(ctx, tx, org, day, day.AddDate(0, 0, 1))
		if err != nil {
			return err
		}
		for _, b := range rows {
			if b.ID == bank && (b.Opening != "0.00" || b.Debit != "1000.00" || b.Balance != "1000.00") {
				t.Errorf("through the day it moved: %+v", b)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Go refuses one that does not balance, or has a line that is neither or both.
	err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
		_, err := ledger.Post(ctx, tx, ledger.Entry{OrgID: org, Date: day, Memo: "x", SourceType: "test", SourceID: ids.New(),
			Lines: []ledger.Line{{AccountID: bank, Debit: 100}, {AccountID: cash, Credit: 99}}})
		return err
	})
	if err == nil {
		t.Fatal("an unbalanced entry must be refused")
	}

	// So does the database, even for somebody writing SQL directly.
	err = db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (id, organization_id, entry_date, memo, source_type, source_id) VALUES ($1, $2, $3, 'x', 'test', $4)`, id, org, day, ids.New()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO ledger_lines (entry_id, organization_id, line_no, account_id, debit) VALUES ($1, $2, 1, $3, 5)`, id, org, bank)
		return err
	})
	if err == nil {
		t.Fatal("the database must refuse a line with nothing against it")
	}

	// Entries cannot be edited or deleted.
	for _, q := range []string{
		`UPDATE ledger_lines SET debit = 1 WHERE entry_id = '` + entry.String() + `'`,
		`UPDATE ledger_entries SET memo = 'changed' WHERE id = '` + entry.String() + `'`,
		`DELETE FROM ledger_lines WHERE entry_id = '` + entry.String() + `'`,
		`DELETE FROM ledger_entries WHERE id = '` + entry.String() + `'`,
	} {
		if err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err }); err == nil {
			t.Fatalf("the journal must be append-only: %s", q)
		}
	}

	// A reversal mirrors the entry, once only, and the balances come back to nothing.
	if err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
		_, err := ledger.Reverse(ctx, tx, org, entry, uuid.Nil, day, "test")
		return err
	}); err != nil {
		t.Fatalf("reverse: %v", err)
	}
	if err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
		_, err := ledger.Reverse(ctx, tx, org, entry, uuid.Nil, day, "twice")
		return err
	}); err == nil {
		t.Fatal("an entry can be reversed only once")
	}
	if err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) error {
		rows, err := ledger.Balances(ctx, tx, org, day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
		if err != nil {
			return err
		}
		for _, b := range rows {
			if b.Balance != "0.00" {
				t.Errorf("%s should net to nothing after the reversal: %+v", b.Name, b)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
