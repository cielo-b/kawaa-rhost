// Package ledger is the cooperative's journal: an append-only record of money, in double entry.
//
// Every entry has lines that debit and credit accounts and must balance (the database refuses one
// that does not). Nothing is edited or deleted: a mistake is reversed by a second entry that mirrors
// the first, so the books always show what happened. Modules post inside their own transaction, so an
// action and its entry commit or roll back together.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

// The accounts the system posts to by name. Everything else is chosen by the accountant.
const (
	Cash          = "cash"
	Bank          = "bank"
	MobileMoney   = "mobile_money"
	OwedSupplier  = "owed_to_suppliers"
	OwedByBuyers  = "owed_by_buyers"
	BuyerAdvance  = "buyer_advances"
	Sales         = "sales"
	Labour        = "labour"
	CoffeeStock   = "coffee_stock"
	AgentFloat    = "agent_float"
	OwedFarmers   = "owed_to_farmers"
	OwedAgents    = "owed_to_agents"
	Commission    = "agent_commission"
	Transport     = "transport"
	FarmerSecond  = "farmer_second"
	Capital       = "capital"
	Loans         = "loans"
	Grants        = "grants"
	OtherIncome   = "other_income"
	LoanInterest  = "loan_interest"
	OwedByMilling = "owed_by_milling_clients"
	MillingIncome = "milling_service_income"
)

type seed struct{ code, name, kind, key string }

var chart = []seed{
	{"1000", "Cash box", "asset", Cash},
	{"1010", "Bank", "asset", Bank},
	{"1020", "Mobile money", "asset", MobileMoney},
	{"1100", "Owed by buyers", "asset", OwedByBuyers},
	{"1150", "Owed by milling clients", "asset", OwedByMilling},
	{"1200", "Coffee stock", "asset", CoffeeStock},
	{"1300", "Cash held by agents", "asset", AgentFloat},
	{"2000", "Owed to farmers", "liability", OwedFarmers},
	{"2100", "Owed to suppliers", "liability", OwedSupplier},
	{"2200", "Owed to agents", "liability", OwedAgents},
	{"2300", "Loans", "liability", Loans},
	{"2400", "Advances from buyers", "liability", BuyerAdvance},
	{"3000", "Members' contributions and capital", "equity", Capital},
	{"4100", "Grants and donations", "income", Grants},
	{"4900", "Other income", "income", OtherIncome},
	{"4000", "Sales of coffee", "income", Sales},
	{"4200", "Milling service income", "income", MillingIncome},
	// Costs of the coffee that the system posts itself sit below 5100, where the accountant's own
	// categories start.
	{"5000", "Daily labour", "cost", Labour},
	{"5010", "Agent commission", "cost", Commission},
	{"5020", "Transport", "cost", Transport},
	{"5030", "Second payments to farmers", "cost", FarmerSecond},
	{"5040", "Loan interest", "cost", LoanInterest},
}

// Kinds that carry a debit balance; the others carry a credit balance.
func debitNormal(kind string) bool { return kind == "asset" || kind == "cost" || kind == "expense" }

// EnsureChart gives the organization its standard accounts the first time they are needed.
func EnsureChart(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	for _, s := range chart {
		if _, err := tx.Exec(ctx,
			`INSERT INTO ledger_accounts (id, organization_id, code, name, kind, system_key) VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT DO NOTHING`, ids.New(), orgID, s.code, s.name, s.kind, s.key); err != nil {
			return err
		}
	}
	return nil
}

// Account finds a system account by its key, creating the standard chart if it is not there yet.
func Account(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, key string) (uuid.UUID, error) {
	if err := EnsureChart(ctx, tx, orgID); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM ledger_accounts WHERE organization_id = $1 AND system_key = $2`, orgID, key).Scan(&id)
	return id, err
}

// NewAccount adds an account in the code range from base to the end of its thousand (6000 to 6999
// for expenses), so the ranges of the account types never run into each other.
func NewAccount(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, base int, name, kind string) (uuid.UUID, error) {
	if err := EnsureChart(ctx, tx, orgID); err != nil {
		return uuid.Nil, err
	}
	// One at a time per organization, so two new accounts never take the same code.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM organizations WHERE id = $1 FOR UPDATE`, orgID); err != nil {
		return uuid.Nil, err
	}
	var next int
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(max(code::int), $2 - 1) + 1 FROM ledger_accounts
		  WHERE organization_id = $1 AND code ~ '^[0-9]+$' AND code::int BETWEEN $2 AND $2 - $2 % 1000 + 999`, orgID, base).Scan(&next); err != nil {
		return uuid.Nil, err
	}
	id := ids.New()
	_, err := tx.Exec(ctx, `INSERT INTO ledger_accounts (id, organization_id, code, name, kind) VALUES ($1, $2, $3, $4, $5)`,
		id, orgID, fmt.Sprint(next), name, kind)
	return id, err
}

type Line struct {
	AccountID     uuid.UUID
	Debit, Credit money.Cents
}

type Entry struct {
	OrgID      uuid.UUID
	FacilityID uuid.UUID // uuid.Nil for the whole cooperative
	SessionID  uuid.UUID
	Date       time.Time
	Memo       string
	SourceType string
	SourceID   uuid.UUID
	ActorID    uuid.UUID
	// ReversalOf is the entry this one cancels, set only by Reverse.
	ReversalOf uuid.UUID
	Lines      []Line
}

// Post writes a balanced entry and returns its id.
func Post(ctx context.Context, tx pgx.Tx, e Entry) (uuid.UUID, error) {
	var debit, credit money.Cents
	for _, l := range e.Lines {
		if (l.Debit > 0) == (l.Credit > 0) {
			return uuid.Nil, errors.New("ledger: each line is either a debit or a credit")
		}
		debit, credit = debit+l.Debit, credit+l.Credit
	}
	if len(e.Lines) < 2 || debit != credit {
		return uuid.Nil, errors.New("ledger: an entry must have two or more lines and balance")
	}
	id := ids.New()
	if _, err := tx.Exec(ctx,
		`INSERT INTO ledger_entries (id, organization_id, facility_id, session_id, entry_date, memo, source_type, source_id, created_by, reversal_of)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, e.OrgID, db.NullUUID(e.FacilityID), db.NullUUID(e.SessionID), e.Date, e.Memo, e.SourceType, e.SourceID, db.NullUUID(e.ActorID), db.NullUUID(e.ReversalOf)); err != nil {
		return uuid.Nil, err
	}
	for i, l := range e.Lines {
		if _, err := tx.Exec(ctx,
			`INSERT INTO ledger_lines (entry_id, organization_id, line_no, account_id, debit, credit)
			 VALUES ($1, $2, $3, $4, ($5::numeric / 100), ($6::numeric / 100))`,
			id, e.OrgID, i+1, l.AccountID, int64(l.Debit), int64(l.Credit)); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

// MethodAccount is the account money moves through for a way of paying: a cheque and a transfer both
// pass through the bank, and either mobile money service through the mobile money account.
func MethodAccount(method string) string {
	switch method {
	case "mobile_money", "mtn_momo", "airtel_money":
		return MobileMoney
	case "bank", "bank_transfer", "cheque":
		return Bank
	default:
		return Cash
	}
}

// PostKeys posts the common case: one amount out of one system account and into another. e carries
// everything but the lines. A zero amount posts nothing.
func PostKeys(ctx context.Context, tx pgx.Tx, e Entry, debitKey, creditKey string, amount money.Cents) (uuid.UUID, error) {
	if amount <= 0 {
		return uuid.Nil, nil
	}
	debit, err := Account(ctx, tx, e.OrgID, debitKey)
	if err != nil {
		return uuid.Nil, err
	}
	credit, err := Account(ctx, tx, e.OrgID, creditKey)
	if err != nil {
		return uuid.Nil, err
	}
	e.Lines = []Line{{AccountID: debit, Debit: amount}, {AccountID: credit, Credit: amount}}
	return Post(ctx, tx, e)
}

// ReverseActive reverses what a source last posted, if it posted anything that is still standing.
func ReverseActive(ctx context.Context, tx pgx.Tx, orgID, actor uuid.UUID, sourceType string, sourceID uuid.UUID, date time.Time, reason string) error {
	id, ok, err := ActiveEntry(ctx, tx, orgID, sourceType, sourceID)
	if err != nil || !ok {
		return err
	}
	_, err = Reverse(ctx, tx, orgID, id, actor, date, reason)
	return err
}

// ActiveEntry finds the entry a source last posted that has not been reversed, or false when there
// is none (for example because the source was recorded before the books were kept).
func ActiveEntry(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, sourceType string, sourceID uuid.UUID) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT e.id FROM ledger_entries e
		  WHERE e.organization_id = $1 AND e.source_type = $2 AND e.source_id = $3 AND e.reversal_of IS NULL
		    AND NOT EXISTS (SELECT 1 FROM ledger_entries r WHERE r.reversal_of = e.id)
		  ORDER BY e.created_at DESC LIMIT 1`, orgID, sourceType, sourceID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// Reverse writes the mirror image of an entry, so its effect is cancelled while both stay on the books.
func Reverse(ctx context.Context, tx pgx.Tx, orgID, entryID, actor uuid.UUID, date time.Time, reason string) (uuid.UUID, error) {
	var facility, session *uuid.UUID
	var memo, sourceType string
	var sourceID uuid.UUID
	if err := tx.QueryRow(ctx,
		`SELECT facility_id, session_id, memo, source_type, source_id FROM ledger_entries WHERE id = $1 AND organization_id = $2`,
		entryID, orgID).Scan(&facility, &session, &memo, &sourceType, &sourceID); err != nil {
		return uuid.Nil, err
	}
	rows, err := tx.Query(ctx,
		`SELECT account_id, round(debit * 100)::bigint, round(credit * 100)::bigint FROM ledger_lines WHERE entry_id = $1 ORDER BY line_no`, entryID)
	if err != nil {
		return uuid.Nil, err
	}
	var lines []Line
	for rows.Next() {
		var l Line
		var d, c int64
		if err := rows.Scan(&l.AccountID, &d, &c); err != nil {
			rows.Close()
			return uuid.Nil, err
		}
		l.Debit, l.Credit = money.Cents(c), money.Cents(d) // swapped
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return uuid.Nil, err
	}
	e := Entry{OrgID: orgID, Date: date, Memo: strings.TrimSpace("Reversal: " + memo + " (" + reason + ")"),
		SourceType: sourceType, SourceID: sourceID, ActorID: actor, ReversalOf: entryID, Lines: lines}
	if facility != nil {
		e.FacilityID = *facility
	}
	if session != nil {
		e.SessionID = *session
	}
	return Post(ctx, tx, e)
}

type Balance struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	// Opening is what the account held before the first day, on its normal side.
	Opening string `json:"opening"`
	// Debit and Credit are what moved in the dates.
	Debit  string `json:"debit"`
	Credit string `json:"credit"`
	// Balance is what the account holds at the end of the dates: Opening plus what moved. It is on the
	// account's normal side (debit for assets, costs and expenses; credit for the rest), and negative
	// when it sits on the other.
	Balance string `json:"balance"`
	Active  bool   `json:"active"`
}

// Balances is the trial balance: every account with what it held before [from, to), what was debited
// and credited in it, and what it holds at the end. The balance is the whole of the account's history up
// to the last day, not only the movement in the dates, so an account funded long ago still shows what
// it holds.
func Balances(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, from, to time.Time) ([]Balance, error) {
	if err := EnsureChart(ctx, tx, orgID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx,
		`SELECT a.id, a.code, a.name, a.kind, a.active,
		        COALESCE(sum(round(l.debit * 100)) FILTER (WHERE e.entry_date < $2), 0)::bigint,
		        COALESCE(sum(round(l.credit * 100)) FILTER (WHERE e.entry_date < $2), 0)::bigint,
		        COALESCE(sum(round(l.debit * 100)) FILTER (WHERE e.entry_date >= $2), 0)::bigint,
		        COALESCE(sum(round(l.credit * 100)) FILTER (WHERE e.entry_date >= $2), 0)::bigint
		   FROM ledger_accounts a
		   LEFT JOIN ledger_lines l ON l.account_id = a.id
		   LEFT JOIN ledger_entries e ON e.id = l.entry_id AND e.entry_date < $3
		  WHERE a.organization_id = $1 GROUP BY a.id ORDER BY a.code`, orgID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Balance{}
	for rows.Next() {
		var b Balance
		var od, oc, d, c int64
		if err := rows.Scan(&b.ID, &b.Code, &b.Name, &b.Kind, &b.Active, &od, &oc, &d, &c); err != nil {
			return nil, err
		}
		normal := func(debit, credit int64) int64 {
			if debitNormal(b.Kind) {
				return debit - credit
			}
			return credit - debit
		}
		b.Opening = money.Cents(normal(od, oc)).String()
		b.Debit, b.Credit = money.Cents(d).String(), money.Cents(c).String()
		b.Balance = money.Cents(normal(od+d, oc+c)).String()
		out = append(out, b)
	}
	return out, rows.Err()
}
