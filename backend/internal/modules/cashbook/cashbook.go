// Package cashbook is the accountant's single place to record cash in and cash out, with the reason.
//
// It covers everything that has no workflow of its own: a grant or a loan coming in, a deposit to the
// bank, a purchase paid in cash, a supplier being paid. Each entry moves money between one of the
// cooperative's money accounts (cash box, bank, mobile money) and the account it was for, and posts
// to the ledger like everything else.
//
// What an entry may be for is deliberately narrow. Accounts that a workflow owns (what buyers owe, what
// farmers and agents are owed, the float, coffee stock, sales, labour, commission, transport) cannot be
// chosen, because posting to them here would put the books out of step with the screens that keep them.
// The cash book statement still shows those movements as they happen.
package cashbook

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/approvals"
	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

type Meta struct{ RequestID string }

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func denied() error {
	return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
}

func canRecord(p *authz.Principal) bool { return p.Grants.HasOrgWide("cashbook.record") }
func canView(p *authz.Principal) bool {
	return p.Grants.HasOrgWide("cashbook.view") || canRecord(p)
}

// The money accounts, by the name an entry uses for them.
var moneyKeys = map[string]string{"cash": ledger.Cash, "bank": ledger.Bank, "mobile_money": ledger.MobileMoney}

// Accounts a workflow owns: the cash book never posts to them.
var owned = map[string]bool{
	ledger.OwedByBuyers: true, ledger.OwedFarmers: true, ledger.OwedAgents: true, ledger.AgentFloat: true,
	ledger.CoffeeStock: true, ledger.Sales: true, ledger.Labour: true, ledger.Commission: true, ledger.Transport: true, ledger.FarmerSecond: true, ledger.BuyerAdvance: true, ledger.OwedByMilling: true, ledger.MillingIncome: true,
}

// chooseable says whether an account may be what an entry was for.
func chooseable(kind string, key *string, active bool) bool {
	if !active {
		return false
	}
	if key != nil {
		return !owned[*key]
	}
	return kind == "income" || kind == "expense" || kind == "cost" || kind == "liability" || kind == "equity"
}

// --- What an entry can be for ---------------------------------------------------------

type Purpose struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	// MoneyAccount is set for the cash box, bank and mobile money, so moving money between them is
	// one entry: out of one, into the other.
	MoneyAccount *string `json:"money_account"`
}

func (s *Service) Purposes(ctx context.Context, p *authz.Principal) ([]Purpose, error) {
	if !canView(p) {
		return nil, denied()
	}
	out := []Purpose{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, p.OrgID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, code, name, kind, system_key, active FROM ledger_accounts WHERE organization_id = $1 ORDER BY code`, p.OrgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x Purpose
			var key *string
			var active bool
			if err := rows.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &key, &active); err != nil {
				return err
			}
			if key != nil {
				for name, k := range moneyKeys {
					if k == *key {
						n := name
						x.MoneyAccount = &n
					}
				}
			}
			if x.MoneyAccount != nil || chooseable(x.Kind, key, active) {
				out = append(out, x)
			}
		}
		return rows.Err()
	})
	return out, err
}

// --- Entries --------------------------------------------------------------------------

type Entry struct {
	ID             uuid.UUID  `json:"id"`
	FacilityID     *uuid.UUID `json:"facility_id"`
	Direction      string     `json:"direction"`
	MoneyAccount   string     `json:"money_account"`
	PurposeID      uuid.UUID  `json:"purpose_id"`
	PurposeName    string     `json:"purpose_name"`
	Amount         string     `json:"amount"`
	Currency       string     `json:"currency"`
	EntryOn        string     `json:"entry_on"`
	Reason         string     `json:"reason"`
	Reference      *string    `json:"reference"`
	Status         string     `json:"status"`
	RecordedBy     *string    `json:"recorded_by"`
	RecordedByID   uuid.UUID  `json:"recorded_by_id"`
	RecordedAt     time.Time  `json:"recorded_at"`
	DecidedBy      *string    `json:"decided_by"`
	DecidedAt      *time.Time `json:"decided_at"`
	DecisionReason *string    `json:"decision_reason"`
	// Approval says how many approvals waiting cash out needs, who has given theirs and who may; it is
	// null once decided.
	Approval *approvals.Progress `json:"approval"`
}

// withProgress fills in how waiting cash out stands against the rule for its amount.
func withProgress(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, x *Entry) error {
	if x.Status != "pending" {
		return nil
	}
	cents, err := money.ParseAmount(x.Amount)
	if err != nil {
		return err
	}
	x.Approval, err = approvals.ProgressFor(ctx, tx, orgID, approvals.CashOut, "cash_book_entry", x.ID, int64(cents), x.RecordedByID)
	return err
}

// reload reads an entry back, with how its approval stands.
func reload(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, out *Entry) error {
	x, err := scanEntry(tx.QueryRow(ctx, `SELECT `+entryColumns+entryFrom+` WHERE e.id = $1`, id))
	if err != nil {
		return err
	}
	*out = x
	return withProgress(ctx, tx, orgID, out)
}

const entryColumns = `e.id, e.facility_id, e.direction, e.money_account, e.counter_account, a.name, e.amount::text, o.default_currency,
	to_char(e.entry_on, 'YYYY-MM-DD'), e.reason, e.reference, e.status, ru.full_name, e.recorded_by, e.recorded_at,
	du.full_name, e.decided_at, e.decision_reason`
const entryFrom = ` FROM cash_book_entries e
	JOIN ledger_accounts a ON a.id = e.counter_account
	JOIN organizations o ON o.id = e.organization_id
	LEFT JOIN users ru ON ru.id = e.recorded_by
	LEFT JOIN users du ON du.id = e.decided_by`

func scanEntry(row pgx.Row) (x Entry, err error) {
	err = row.Scan(&x.ID, &x.FacilityID, &x.Direction, &x.MoneyAccount, &x.PurposeID, &x.PurposeName, &x.Amount, &x.Currency,
		&x.EntryOn, &x.Reason, &x.Reference, &x.Status, &x.RecordedBy, &x.RecordedByID, &x.RecordedAt,
		&x.DecidedBy, &x.DecidedAt, &x.DecisionReason)
	return
}

type RecordInput struct {
	ID           *uuid.UUID `json:"id"`
	FacilityID   *uuid.UUID `json:"facility_id"`
	Direction    string     `json:"direction" binding:"required,oneof=in out"`
	MoneyAccount string     `json:"money_account" binding:"required,oneof=cash bank mobile_money"`
	PurposeID    uuid.UUID  `json:"purpose_id" binding:"required"`
	Amount       string     `json:"amount" binding:"required"`
	EntryOn      string     `json:"entry_on" binding:"required"`
	Reason       string     `json:"reason" binding:"required,max=300"`
	Reference    string     `json:"reference" binding:"omitempty,max=60"`
}

func entryDay(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

// post writes the entry to the ledger: cash in debits the money account, cash out credits it.
func post(ctx context.Context, tx pgx.Tx, orgID, actor, id uuid.UUID, facility *uuid.UUID, direction, moneyAccount string, counter uuid.UUID, cents money.Cents, day time.Time, reason string) (uuid.UUID, error) {
	money, err := ledger.Account(ctx, tx, orgID, moneyKeys[moneyAccount])
	if err != nil {
		return uuid.Nil, err
	}
	e := ledger.Entry{OrgID: orgID, Date: day, Memo: reason, SourceType: "cash_book", SourceID: id, ActorID: actor}
	if facility != nil {
		e.FacilityID = *facility
	}
	if direction == "in" {
		e.Lines = []ledger.Line{{AccountID: money, Debit: cents}, {AccountID: counter, Credit: cents}}
	} else {
		e.Lines = []ledger.Line{{AccountID: counter, Debit: cents}, {AccountID: money, Credit: cents}}
	}
	return ledger.Post(ctx, tx, e)
}

// Record records cash in or out. Cash in, and cash out within the approval limit, is posted at once;
// larger cash out waits for somebody else. Sending the same id again returns the entry already made.
func (s *Service) Record(ctx context.Context, p *authz.Principal, in RecordInput, m Meta) (Entry, bool, error) {
	if !canRecord(p) {
		return Entry{}, false, denied()
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Entry{}, false, httpx.FieldErr("reason", "say what the money was for.")
	}
	cents, err := money.ParseAmount(in.Amount)
	if err != nil {
		return Entry{}, false, httpx.FieldErr("amount", err.Error())
	}
	if cents <= 0 {
		return Entry{}, false, httpx.FieldErr("amount", "must be more than zero.")
	}
	day, err := time.Parse("2006-01-02", in.EntryOn)
	if err != nil {
		return Entry{}, false, httpx.FieldErr("entry_on", "must be a date such as 2026-11-26.")
	}
	if day.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return Entry{}, false, httpx.FieldErr("entry_on", "cannot be in the future.")
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var out Entry
	repeat := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if existing, err := scanEntry(tx.QueryRow(ctx, `SELECT `+entryColumns+entryFrom+` WHERE e.id = $1 AND e.organization_id = $2`, id, p.OrgID)); err == nil {
			out, repeat = existing, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := ledger.EnsureChart(ctx, tx, p.OrgID); err != nil {
			return err
		}
		var kind string
		var key *string
		var active bool
		if err := tx.QueryRow(ctx, `SELECT kind, system_key, active FROM ledger_accounts WHERE id = $1 AND organization_id = $2`, in.PurposeID, p.OrgID).Scan(&kind, &key, &active); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.FieldErr("purpose_id", "No such account.")
			}
			return err
		}
		isMoney := false
		if key != nil {
			for _, k := range moneyKeys {
				if k == *key {
					isMoney = true
				}
			}
		}
		switch {
		case key != nil && *key == moneyKeys[in.MoneyAccount]:
			return httpx.FieldErr("purpose_id", "Money cannot move to the account it came from.")
		case !isMoney && !chooseable(kind, key, active):
			return httpx.FieldErr("purpose_id", "This account is kept by another part of the system and cannot be chosen here.")
		}
		if in.FacilityID != nil {
			var one int
			if err := tx.QueryRow(ctx, `SELECT 1 FROM facilities WHERE id = $1 AND organization_id = $2`, *in.FacilityID, p.OrgID).Scan(&one); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return httpx.FieldErr("facility_id", "No such site.")
				}
				return err
			}
		}
		var limit *string
		if err := tx.QueryRow(ctx, `SELECT expense_approval_limit::text FROM organizations WHERE id = $1`, p.OrgID).Scan(&limit); err != nil {
			return err
		}
		auto := in.Direction == "in"
		if !auto && limit != nil {
			if l, err := money.ParseAmount(*limit); err == nil && cents <= l {
				auto = true
			}
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO cash_book_entries (id, organization_id, facility_id, direction, money_account, counter_account, amount, entry_on, reason, reference, recorded_by)
			 VALUES ($1, $2, $3, $4, $5, $6, ($7::numeric / 100), $8, $9, $10, $11)`,
			id, p.OrgID, in.FacilityID, in.Direction, in.MoneyAccount, in.PurposeID, int64(cents), day, reason,
			db.NullString(strings.TrimSpace(in.Reference)), p.UserID); err != nil {
			return err
		}
		if auto {
			entry, err := post(ctx, tx, p.OrgID, p.UserID, id, in.FacilityID, in.Direction, in.MoneyAccount, in.PurposeID, cents, day, reason)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE cash_book_entries SET status = 'approved', decided_at = now(), ledger_entry_id = $2,
				decision_reason = $3 WHERE id = $1`, id, entry, map[bool]string{true: "Cash in", false: "Within the approval limit"}[in.Direction == "in"]); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "cashbook.record", EntityType: "cash_book_entry", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"direction": in.Direction, "amount": cents.String(), "money_account": in.MoneyAccount,
				"purpose_id": in.PurposeID, "reason": reason, "auto_posted": auto}}); err != nil {
			return err
		}
		return reload(ctx, tx, p.OrgID, id, &out)
	})
	return out, repeat, err
}

type held struct {
	facility     *uuid.UUID
	direction    string
	moneyAccount string
	counter      uuid.UUID
	cents        money.Cents
	day          time.Time
	reason       string
	status       string
	recorder     uuid.UUID
	ledgerEntry  *uuid.UUID
}

func lock(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID) (held, error) {
	var h held
	var cents int64
	if err := tx.QueryRow(ctx,
		`SELECT facility_id, direction, money_account, counter_account, round(amount * 100)::bigint, entry_on, reason, status, recorded_by, ledger_entry_id
		   FROM cash_book_entries WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).
		Scan(&h.facility, &h.direction, &h.moneyAccount, &h.counter, &cents, &h.day, &h.reason, &h.status, &h.recorder, &h.ledgerEntry); err != nil {
		return h, err
	}
	h.cents = money.Cents(cents)
	if !p.Grants.HasOrgWide("expense.approve") {
		return h, denied()
	}
	return h, nil
}

type DecisionInput struct {
	Decision string `json:"decision" binding:"required,oneof=approve reject"`
	Reason   string `json:"reason" binding:"omitempty,max=300"`
}

// Decide approves or rejects cash out that is waiting. Approving posts it. Nobody decides their own.
func (s *Service) Decide(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (Entry, error) {
	reason := strings.TrimSpace(in.Reason)
	if in.Decision == "reject" && reason == "" {
		return Entry{}, httpx.FieldErr("reason", "say why it is rejected.")
	}
	var out Entry
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		h, err := lock(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if h.status != "pending" {
			return httpx.Conflict("not_pending", "This entry has already been decided.")
		}
		if h.recorder == p.UserID {
			return httpx.Conflict("own_entry", "Somebody other than the person who recorded an entry must decide it.")
		}
		rule, err := approvals.RuleFor(ctx, tx, p.OrgID, approvals.CashOut, int64(h.cents))
		if err != nil {
			return err
		}
		if in.Decision == "approve" {
			// Each approver's yes is kept; the entry is posted when enough people have given theirs.
			have, needed, err := approvals.Vote(ctx, tx, p.OrgID, "cash_book_entry", id, p.UserID, h.recorder, rule, reason)
			if err != nil {
				return err
			}
			if have < needed {
				if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "cashbook.vote", EntityType: "cash_book_entry", EntityID: id,
					RequestID: m.RequestID, Data: map[string]any{"amount": h.cents.String(), "have": have, "needed": needed}}); err != nil {
					return err
				}
				return reload(ctx, tx, p.OrgID, id, &out)
			}
			entry, err := post(ctx, tx, p.OrgID, p.UserID, id, h.facility, h.direction, h.moneyAccount, h.counter, h.cents, h.day, h.reason)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE cash_book_entries SET status = 'approved', decided_by = $2, decided_at = now(), decision_reason = $3, ledger_entry_id = $4 WHERE id = $1`,
				id, p.UserID, db.NullString(reason), entry); err != nil {
				return err
			}
		} else {
			if err := approvals.MayReject(rule, p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE cash_book_entries SET status = 'rejected', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = $1`, id, p.UserID, reason); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "cashbook." + in.Decision, EntityType: "cash_book_entry", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"amount": h.cents.String(), "reason": reason}}); err != nil {
			return err
		}
		return reload(ctx, tx, p.OrgID, id, &out)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

type CancelInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

// Cancel withdraws an entry made by mistake. If it was posted, the ledger entry is reversed, so the
// books show both. Nothing is deleted.
func (s *Service) Cancel(ctx context.Context, p *authz.Principal, id uuid.UUID, in CancelInput, m Meta) (Entry, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Entry{}, httpx.FieldErr("reason", "say why it is cancelled.")
	}
	var out Entry
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		h, err := lock(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if h.status != "pending" && h.status != "approved" {
			return httpx.Conflict("not_cancellable", "This entry is already "+h.status+".")
		}
		if h.ledgerEntry != nil {
			if _, err := ledger.Reverse(ctx, tx, p.OrgID, *h.ledgerEntry, p.UserID, entryDay(time.Now()), reason); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE cash_book_entries SET status = 'cancelled', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = $1`, id, p.UserID, reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "cashbook.cancel", EntityType: "cash_book_entry", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"amount": h.cents.String(), "reason": reason, "was": h.status}}); err != nil {
			return err
		}
		out, err = scanEntry(tx.QueryRow(ctx, `SELECT `+entryColumns+entryFrom+` WHERE e.id = $1`, id))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// Entries lists what was recorded here, waiting ones first. Statuses narrow the list.
func (s *Service) Entries(ctx context.Context, p *authz.Principal, status string, from, to time.Time) ([]Entry, error) {
	if !canView(p) {
		return nil, denied()
	}
	out := []Entry{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+entryColumns+entryFrom+`
			WHERE e.organization_id = $1 AND e.entry_on >= $2 AND e.entry_on < $3 AND ($4 = '' OR e.status = $4)
			ORDER BY (e.status = 'pending') DESC, e.entry_on DESC, e.recorded_at DESC LIMIT 1000`, p.OrgID, from, to, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := scanEntry(rows)
			if err != nil {
				return err
			}
			out = append(out, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range out {
			if err := withProgress(ctx, tx, p.OrgID, &out[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// --- The statement --------------------------------------------------------------------

type Line struct {
	// MoneyAccount is the account the money moved through: cash, bank or mobile_money.
	MoneyAccount string `json:"money_account"`
	Date         string `json:"date"`
	Memo         string `json:"memo"`
	SourceType   string `json:"source_type"`
	// SourceID is the record the movement came from, such as the expense or the buyer's payment, so a
	// slip attached to that record can be shown beside it.
	SourceID uuid.UUID `json:"source_id"`
	EntryID  uuid.UUID `json:"entry_id"`
	In       string    `json:"in"`
	Out      string    `json:"out"`
	Balance  string    `json:"balance"`
}

type Balance struct {
	MoneyAccount string `json:"money_account"`
	Name         string `json:"name"`
	Balance      string `json:"balance"`
}

type Statement struct {
	MoneyAccount string `json:"money_account"`
	Currency     string `json:"currency"`
	Opening      string `json:"opening"`
	TotalIn      string `json:"total_in"`
	TotalOut     string `json:"total_out"`
	Closing      string `json:"closing"`
	Lines        []Line `json:"lines"`
	// Balances is where every money account stands at the end of the dates.
	Balances []Balance `json:"balances"`
}

// AllAccounts asks for the statement of the cash box, bank and mobile money together.
const AllAccounts = "all"

// Statement is every movement on a money account between two dates, with a running balance: what the
// accountant recorded here, and what arrived or left through the rest of the system. "all" puts the
// three together, in date order, each line saying which account it moved through; money moved from one
// to another shows twice, out of one and into the other, and nets to nothing.
func (s *Service) Statement(ctx context.Context, p *authz.Principal, moneyAccount string, from, to time.Time) (Statement, error) {
	if !canView(p) {
		return Statement{}, denied()
	}
	if _, ok := moneyKeys[moneyAccount]; !ok && moneyAccount != AllAccounts {
		return Statement{}, httpx.FieldErr("account", "must be cash, bank, mobile_money or all.")
	}
	out := Statement{MoneyAccount: moneyAccount, Lines: []Line{}, Balances: []Balance{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&out.Currency); err != nil {
			return err
		}
		// The accounts in view, by id, remembering which money account each is.
		byID := map[uuid.UUID]string{}
		var inView []uuid.UUID
		for _, name := range []string{"cash", "bank", "mobile_money"} {
			id, err := ledger.Account(ctx, tx, p.OrgID, moneyKeys[name])
			if err != nil {
				return err
			}
			byID[id] = name
			if moneyAccount == AllAccounts || moneyAccount == name {
				inView = append(inView, id)
			}
		}
		var opening int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(round((l.debit - l.credit) * 100)), 0)::bigint FROM ledger_lines l JOIN ledger_entries e ON e.id = l.entry_id
			  WHERE l.account_id = ANY($1) AND e.entry_date < $2`, inView, from).Scan(&opening); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT l.account_id, to_char(e.entry_date, 'YYYY-MM-DD'), e.memo, e.source_type, e.source_id, e.id, round(l.debit * 100)::bigint, round(l.credit * 100)::bigint
			   FROM ledger_lines l JOIN ledger_entries e ON e.id = l.entry_id
			  WHERE l.account_id = ANY($1) AND e.entry_date >= $2 AND e.entry_date < $3
			  ORDER BY e.entry_date, e.created_at, l.line_no`, inView, from, to)
		if err != nil {
			return err
		}
		running, in, outTotal := opening, int64(0), int64(0)
		for rows.Next() {
			var l Line
			var account uuid.UUID
			var d, c int64
			if err := rows.Scan(&account, &l.Date, &l.Memo, &l.SourceType, &l.SourceID, &l.EntryID, &d, &c); err != nil {
				rows.Close()
				return err
			}
			l.MoneyAccount = byID[account]
			running += d - c
			in, outTotal = in+d, outTotal+c
			l.In, l.Out, l.Balance = money.Cents(d).String(), money.Cents(c).String(), money.Cents(running).String()
			out.Lines = append(out.Lines, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		out.Opening, out.TotalIn, out.TotalOut, out.Closing = money.Cents(opening).String(), money.Cents(in).String(), money.Cents(outTotal).String(), money.Cents(running).String()
		for _, name := range []string{"cash", "bank", "mobile_money"} {
			var id uuid.UUID
			for k, v := range byID {
				if v == name {
					id = k
				}
			}
			var label string
			var bal int64
			if err := tx.QueryRow(ctx,
				`SELECT a.name, COALESCE(sum(round((l.debit - l.credit) * 100)), 0)::bigint FROM ledger_accounts a
				   LEFT JOIN (SELECT l.* FROM ledger_lines l JOIN ledger_entries e ON e.id = l.entry_id WHERE e.entry_date < $2) l ON l.account_id = a.id
				  WHERE a.id = $1 GROUP BY a.name`, id, to).Scan(&label, &bal); err != nil {
				return err
			}
			out.Balances = append(out.Balances, Balance{MoneyAccount: name, Name: label, Balance: money.Cents(bal).String()})
		}
		return nil
	})
	return out, err
}
