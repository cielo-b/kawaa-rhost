// Package expenses records what the cooperative spends, and posts it to the ledger.
//
// Anybody holding expense.record records an expense, at a site or for the whole cooperative. If it is
// within the approval limit the director set it is approved at once; otherwise somebody else
// holding expense.approve decides, and never the person who recorded it. Only an approved expense is
// posted: it debits its category's account and credits the cash, bank or mobile money it was paid
// from, or "owed to suppliers" when it was bought on credit. A wrong one is cancelled with a reason,
// which reverses the entry instead of deleting anything.
package expenses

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

var seeing = []string{"expense.view", "expense.record", "expense.approve"}

func denied() error {
	return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
}

// holdsAt says the caller holds the permission at the site, or for the whole cooperative when the
// expense belongs to no site.
func holdsAt(p *authz.Principal, perm string, facility *uuid.UUID) bool {
	if facility == nil {
		return p.Grants.HasOrgWide(perm)
	}
	return p.Grants.HasAt(perm, *facility)
}

func canSee(p *authz.Principal, facility *uuid.UUID) bool {
	for _, perm := range seeing {
		if holdsAt(p, perm, facility) {
			return true
		}
	}
	return false
}

// --- Categories -------------------------------------------------------------------

type Category struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Treatment string    `json:"treatment"`
	AccountID uuid.UUID `json:"account_id"`
	Code      string    `json:"account_code"`
	Active    bool      `json:"active"`
}

const categoryColumns = `c.id, c.name, c.treatment, c.account_id, a.code, c.active`
const categoryFrom = ` FROM expense_categories c JOIN ledger_accounts a ON a.id = c.account_id`

func scanCategory(row pgx.Row) (c Category, err error) {
	err = row.Scan(&c.ID, &c.Name, &c.Treatment, &c.AccountID, &c.Code, &c.Active)
	return
}

func (s *Service) Categories(ctx context.Context, p *authz.Principal) ([]Category, error) {
	if !p.Grants.Has("expense.view") && !p.Grants.Has("expense.record") && !p.Grants.Has("expense.approve") && !p.Grants.Has("expense.manage") {
		return nil, denied()
	}
	out := []Category{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+categoryColumns+categoryFrom+` WHERE c.organization_id = $1 ORDER BY c.active DESC, c.name`, p.OrgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanCategory(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

type CategoryInput struct {
	Name      string `json:"name" binding:"required,max=80"`
	Treatment string `json:"treatment" binding:"required,oneof=overhead cost_of_coffee"`
}

// insertCategory adds a kind of expense with its own ledger account, and audits it. The caller has
// checked the name is not taken. A hand-made category and the starter set both come through here.
func insertCategory(ctx context.Context, tx pgx.Tx, p *authz.Principal, name, treatment string, m Meta) (uuid.UUID, error) {
	base, kind := 6000, "expense"
	if treatment == "cost_of_coffee" {
		base, kind = 5100, "cost"
	}
	account, err := ledger.NewAccount(ctx, tx, p.OrgID, base, name, kind)
	if err != nil {
		return uuid.Nil, err
	}
	id := ids.New()
	if _, err := tx.Exec(ctx, `INSERT INTO expense_categories (id, organization_id, name, treatment, account_id) VALUES ($1, $2, $3, $4, $5)`,
		id, p.OrgID, name, treatment, account); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense.category.create", EntityType: "expense_category", EntityID: id,
		RequestID: m.RequestID, Data: map[string]any{"name": name, "treatment": treatment}})
}

// CreateCategory adds a kind of expense with its own ledger account: an expense account for an
// overhead, a cost account for what goes into the cost of the coffee.
func (s *Service) CreateCategory(ctx context.Context, p *authz.Principal, in CategoryInput, m Meta) (Category, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Category{}, httpx.FieldErr("name", "is required.")
	}
	var out Category
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM expense_categories WHERE organization_id = $1 AND lower(name) = lower($2))`, p.OrgID, name).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return httpx.Conflict("category_exists", "There is already a category with this name.")
		}
		id, err := insertCategory(ctx, tx, p, name, in.Treatment, m)
		if err != nil {
			return err
		}
		out, err = scanCategory(tx.QueryRow(ctx, `SELECT `+categoryColumns+categoryFrom+` WHERE c.id = $1`, id))
		return err
	})
	return out, err
}

type CategoryPatch struct {
	Name   *string `json:"name" binding:"omitempty,max=80"`
	Active *bool   `json:"active"`
}

// UpdateCategory renames a category or retires it. A retired one can no longer be chosen, but the
// expenses already recorded against it stay as they were.
func (s *Service) UpdateCategory(ctx context.Context, p *authz.Principal, id uuid.UUID, in CategoryPatch, m Meta) (Category, error) {
	var out Category
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" {
				return httpx.FieldErr("name", "cannot be empty.")
			}
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM expense_categories WHERE organization_id = $1 AND lower(name) = lower($2) AND id <> $3)`, p.OrgID, name, id).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return httpx.Conflict("category_exists", "There is already a category with this name.")
			}
			if _, err := tx.Exec(ctx, `UPDATE expense_categories SET name = $2 WHERE id = $1 AND organization_id = $3`, id, name, p.OrgID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE ledger_accounts SET name = $2 WHERE id = (SELECT account_id FROM expense_categories WHERE id = $1)`, id, name); err != nil {
				return err
			}
		}
		if in.Active != nil {
			if _, err := tx.Exec(ctx, `UPDATE expense_categories SET active = $2 WHERE id = $1 AND organization_id = $3`, id, *in.Active, p.OrgID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE ledger_accounts SET active = $2 WHERE id = (SELECT account_id FROM expense_categories WHERE id = $1)`, id, *in.Active); err != nil {
				return err
			}
		}
		c, err := scanCategory(tx.QueryRow(ctx, `SELECT `+categoryColumns+categoryFrom+` WHERE c.id = $1 AND c.organization_id = $2`, id, p.OrgID))
		if err != nil {
			return err
		}
		out = c
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense.category.update", EntityType: "expense_category", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"name": c.Name, "active": c.Active}})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// --- The approval limit -----------------------------------------------------------

type Settings struct {
	// ApprovalLimit is the most an expense may be without approval; null means every one needs it.
	ApprovalLimit *string `json:"approval_limit"`
	Currency      string  `json:"currency"`
}

func (s *Service) GetSettings(ctx context.Context, p *authz.Principal) (Settings, error) {
	if !p.Grants.Has("expense.view") && !p.Grants.Has("expense.record") && !p.Grants.Has("expense.approve") && !p.Grants.Has("expense.manage") {
		return Settings{}, denied()
	}
	var out Settings
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT expense_approval_limit::text, default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&out.ApprovalLimit, &out.Currency)
	})
	return out, err
}

type SettingsInput struct {
	// ApprovalLimit is an amount, or null so that every expense needs approval.
	ApprovalLimit *string `json:"approval_limit"`
	Reason        string  `json:"reason" binding:"required,max=300"`
}

// SetSettings changes the limit. The change is audited with what it replaced, since it decides which
// spending somebody other than the recorder looks at.
func (s *Service) SetSettings(ctx context.Context, p *authz.Principal, in SettingsInput, m Meta) (Settings, error) {
	var limit any
	if in.ApprovalLimit != nil {
		c, err := money.ParseAmount(*in.ApprovalLimit)
		if err != nil {
			return Settings{}, httpx.FieldErr("approval_limit", err.Error())
		}
		limit = int64(c)
	}
	if strings.TrimSpace(in.Reason) == "" {
		return Settings{}, httpx.FieldErr("reason", "is required.")
	}
	var out Settings
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var before *string
		if err := tx.QueryRow(ctx, `SELECT expense_approval_limit::text FROM organizations WHERE id = $1 FOR UPDATE`, p.OrgID).Scan(&before); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE organizations SET expense_approval_limit = ($2::numeric / 100) WHERE id = $1 RETURNING expense_approval_limit::text, default_currency`,
			p.OrgID, limit).Scan(&out.ApprovalLimit, &out.Currency); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense.limit.change", EntityType: "organization", EntityID: p.OrgID,
			RequestID: m.RequestID, Data: map[string]any{"before": before, "after": out.ApprovalLimit, "reason": strings.TrimSpace(in.Reason)}})
	})
	return out, err
}

// --- Expenses ---------------------------------------------------------------------

type Expense struct {
	ID           uuid.UUID  `json:"id"`
	FacilityID   *uuid.UUID `json:"facility_id"`
	SessionID    *uuid.UUID `json:"session_id"`
	CategoryID   uuid.UUID  `json:"category_id"`
	CategoryName string     `json:"category_name"`
	Treatment    string     `json:"treatment"`
	Amount       string     `json:"amount"`
	Currency     string     `json:"currency"`
	IncurredOn   string     `json:"incurred_on"`
	PaidFrom     string     `json:"paid_from"`
	Supplier     *string    `json:"supplier"`
	ReceiptNo    *string    `json:"receipt_no"`
	Note         *string    `json:"note"`
	// Status is pending, approved, rejected or cancelled.
	Status         string     `json:"status"`
	RecordedBy     *string    `json:"recorded_by"`
	RecordedAt     time.Time  `json:"recorded_at"`
	DecidedBy      *string    `json:"decided_by"`
	DecidedAt      *time.Time `json:"decided_at"`
	DecisionReason *string    `json:"decision_reason"`
	RecordedByID   uuid.UUID  `json:"recorded_by_id"`
	// Approval says how many approvals a waiting expense needs, who has given theirs and who may; it is
	// null once decided.
	Approval *approvals.Progress `json:"approval"`
}

// withProgress fills in how a waiting expense stands against the rule for its amount.
func withProgress(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, x *Expense) error {
	if x.Status != "pending" {
		return nil
	}
	cents, err := money.ParseAmount(x.Amount)
	if err != nil {
		return err
	}
	x.Approval, err = approvals.ProgressFor(ctx, tx, orgID, approvals.Expense, "expense", x.ID, int64(cents), x.RecordedByID)
	return err
}

const expenseColumns = `e.id, e.facility_id, e.session_id, e.category_id, c.name, c.treatment, e.amount::text, o.default_currency,
	to_char(e.incurred_on, 'YYYY-MM-DD'), e.paid_from, e.supplier, e.receipt_no, e.note, e.status,
	ru.full_name, e.recorded_at, du.full_name, e.decided_at, e.decision_reason, e.recorded_by`
const expenseFrom = ` FROM expenses e
	JOIN expense_categories c ON c.id = e.category_id
	JOIN organizations o ON o.id = e.organization_id
	LEFT JOIN users ru ON ru.id = e.recorded_by
	LEFT JOIN users du ON du.id = e.decided_by`

func scanExpense(row pgx.Row) (x Expense, err error) {
	err = row.Scan(&x.ID, &x.FacilityID, &x.SessionID, &x.CategoryID, &x.CategoryName, &x.Treatment, &x.Amount, &x.Currency,
		&x.IncurredOn, &x.PaidFrom, &x.Supplier, &x.ReceiptNo, &x.Note, &x.Status,
		&x.RecordedBy, &x.RecordedAt, &x.DecidedBy, &x.DecidedAt, &x.DecisionReason, &x.RecordedByID)
	return
}

type ListFilter struct {
	FacilityID *uuid.UUID
	Status     string
	From, To   time.Time
	CategoryID *uuid.UUID
}

// List returns the expenses the caller may see, newest first. Somebody limited to some sites sees
// those sites' expenses and not the cooperative's own.
func (s *Service) List(ctx context.Context, p *authz.Principal, f ListFilter) ([]Expense, error) {
	all, sites := p.Grants.FacilityScopeAny(seeing...)
	if !all && len(sites) == 0 {
		return nil, denied()
	}
	if f.FacilityID != nil && !canSee(p, f.FacilityID) {
		return nil, denied()
	}
	out := []Expense{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT `+expenseColumns+expenseFrom+`
			  WHERE e.organization_id = $1 AND e.incurred_on >= $2 AND e.incurred_on < $3
			    AND ($4::uuid IS NULL OR e.facility_id = $4)
			    AND ($5 = '' OR e.status = $5)
			    AND ($6::uuid IS NULL OR e.category_id = $6)
			    AND ($7 OR e.facility_id = ANY($8))
			  ORDER BY (e.status = 'pending') DESC, e.incurred_on DESC, e.recorded_at DESC LIMIT 1000`,
			p.OrgID, f.From, f.To, f.FacilityID, f.Status, f.CategoryID, all, sites)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := scanExpense(rows)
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

type RecordInput struct {
	ID         *uuid.UUID `json:"id"`
	FacilityID *uuid.UUID `json:"facility_id"`
	SessionID  *uuid.UUID `json:"session_id"`
	CategoryID uuid.UUID  `json:"category_id" binding:"required"`
	Amount     string     `json:"amount" binding:"required"`
	IncurredOn string     `json:"incurred_on" binding:"required"`
	PaidFrom   string     `json:"paid_from" binding:"required,oneof=cash bank mobile_money on_credit"`
	Supplier   string     `json:"supplier" binding:"omitempty,max=120"`
	ReceiptNo  string     `json:"receipt_no" binding:"omitempty,max=60"`
	Note       string     `json:"note" binding:"omitempty,max=300"`
}

func paidFromKey(paidFrom string) string {
	switch paidFrom {
	case "bank":
		return ledger.Bank
	case "mobile_money":
		return ledger.MobileMoney
	case "on_credit":
		return ledger.OwedSupplier
	default:
		return ledger.Cash
	}
}

// post writes the expense to the ledger and returns the entry.
func post(ctx context.Context, tx pgx.Tx, orgID, actor uuid.UUID, id uuid.UUID, facility, session *uuid.UUID, categoryID uuid.UUID, cents money.Cents, on time.Time, paidFrom, memo string) (uuid.UUID, error) {
	var expenseAccount uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT account_id FROM expense_categories WHERE id = $1 AND organization_id = $2`, categoryID, orgID).Scan(&expenseAccount); err != nil {
		return uuid.Nil, err
	}
	from, err := ledger.Account(ctx, tx, orgID, paidFromKey(paidFrom))
	if err != nil {
		return uuid.Nil, err
	}
	e := ledger.Entry{OrgID: orgID, Date: on, Memo: memo, SourceType: "expense", SourceID: id, ActorID: actor,
		Lines: []ledger.Line{{AccountID: expenseAccount, Debit: cents}, {AccountID: from, Credit: cents}}}
	if facility != nil {
		e.FacilityID = *facility
	}
	if session != nil {
		e.SessionID = *session
	}
	return ledger.Post(ctx, tx, e)
}

// Record records an expense. Within the approval limit it is approved and posted at once; above it,
// it waits for somebody else. Sending the same id again returns the expense already recorded.
func (s *Service) Record(ctx context.Context, p *authz.Principal, in RecordInput, m Meta) (Expense, bool, error) {
	if !holdsAt(p, "expense.record", in.FacilityID) {
		return Expense{}, false, denied()
	}
	cents, err := money.ParseAmount(in.Amount)
	if err != nil {
		return Expense{}, false, httpx.FieldErr("amount", err.Error())
	}
	if cents <= 0 {
		return Expense{}, false, httpx.FieldErr("amount", "must be more than zero.")
	}
	day, err := time.Parse("2006-01-02", in.IncurredOn)
	if err != nil {
		return Expense{}, false, httpx.FieldErr("incurred_on", "must be a date such as 2026-11-26.")
	}
	if day.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return Expense{}, false, httpx.FieldErr("incurred_on", "cannot be in the future.")
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var out Expense
	repeat := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if existing, err := scanExpense(tx.QueryRow(ctx, `SELECT `+expenseColumns+expenseFrom+` WHERE e.id = $1 AND e.organization_id = $2`, id, p.OrgID)); err == nil {
			out, repeat = existing, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var active bool
		if err := tx.QueryRow(ctx, `SELECT active FROM expense_categories WHERE id = $1 AND organization_id = $2`, in.CategoryID, p.OrgID).Scan(&active); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.FieldErr("category_id", "No such category.")
			}
			return err
		}
		if !active {
			return httpx.FieldErr("category_id", "This category is no longer used.")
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
		auto := false
		if limit != nil {
			if l, err := money.ParseAmount(*limit); err == nil && cents <= l {
				auto = true
			}
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO expenses (id, organization_id, facility_id, session_id, category_id, amount, incurred_on, paid_from, supplier, receipt_no, note, recorded_by)
			 VALUES ($1, $2, $3, $4, $5, ($6::numeric / 100), $7, $8, $9, $10, $11, $12)`,
			id, p.OrgID, in.FacilityID, in.SessionID, in.CategoryID, int64(cents), day, in.PaidFrom,
			db.NullString(strings.TrimSpace(in.Supplier)), db.NullString(strings.TrimSpace(in.ReceiptNo)), db.NullString(strings.TrimSpace(in.Note)), p.UserID); err != nil {
			return err
		}
		if auto {
			entry, err := post(ctx, tx, p.OrgID, p.UserID, id, in.FacilityID, in.SessionID, in.CategoryID, cents, day, in.PaidFrom, expenseMemo(in.Supplier, in.Note))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE expenses SET status = 'approved', decided_at = now(), decision_reason = 'Within the approval limit', entry_id = $2 WHERE id = $1`, id, entry); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense.record", EntityType: "expense", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"amount": cents.String(), "category_id": in.CategoryID, "auto_approved": auto}}); err != nil {
			return err
		}
		out, err = scanExpense(tx.QueryRow(ctx, `SELECT `+expenseColumns+expenseFrom+` WHERE e.id = $1`, id))
		if err != nil {
			return err
		}
		return withProgress(ctx, tx, p.OrgID, &out)
	})
	return out, repeat, err
}

func expenseMemo(supplier, note string) string {
	parts := []string{"Expense"}
	if s := strings.TrimSpace(supplier); s != "" {
		parts = append(parts, s)
	}
	if n := strings.TrimSpace(note); n != "" {
		parts = append(parts, n)
	}
	return strings.Join(parts, ": ")
}

type DecisionInput struct {
	Decision string `json:"decision" binding:"required,oneof=approve reject"`
	Reason   string `json:"reason" binding:"omitempty,max=300"`
}

// held is the part of an expense the decisions need, read under a lock so two people cannot decide
// the same one at once.
type held struct {
	facility, session *uuid.UUID
	category          uuid.UUID
	cents             money.Cents
	day               time.Time
	paidFrom, status  string
	recorder          uuid.UUID
	entry             *uuid.UUID
	memo              string
}

func lock(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID) (held, error) {
	var h held
	var supplier, note string
	var cents int64
	if err := tx.QueryRow(ctx,
		`SELECT facility_id, session_id, category_id, round(amount * 100)::bigint, incurred_on, paid_from, status, recorded_by, entry_id,
		        COALESCE(supplier, ''), COALESCE(note, '')
		   FROM expenses WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).
		Scan(&h.facility, &h.session, &h.category, &cents, &h.day, &h.paidFrom, &h.status, &h.recorder, &h.entry, &supplier, &note); err != nil {
		return h, err
	}
	h.cents, h.memo = money.Cents(cents), expenseMemo(supplier, note)
	if !holdsAt(p, "expense.approve", h.facility) {
		return h, denied()
	}
	return h, nil
}

// Decide approves or rejects an expense that is waiting. Approving posts it. Nobody decides an
// expense they recorded themselves.
func (s *Service) Decide(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (Expense, error) {
	reason := strings.TrimSpace(in.Reason)
	if in.Decision == "reject" && reason == "" {
		return Expense{}, httpx.FieldErr("reason", "say why it is rejected.")
	}
	var out Expense
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		h, err := lock(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if h.status != "pending" {
			return httpx.Conflict("not_pending", "This expense has already been decided.")
		}
		if h.recorder == p.UserID {
			return httpx.Conflict("own_expense", "Somebody other than the person who recorded an expense must decide it.")
		}
		rule, err := approvals.RuleFor(ctx, tx, p.OrgID, approvals.Expense, int64(h.cents))
		if err != nil {
			return err
		}
		if in.Decision == "approve" {
			// Each approver's yes is kept; the expense is posted when enough people have given theirs.
			have, needed, err := approvals.Vote(ctx, tx, p.OrgID, "expense", id, p.UserID, h.recorder, rule, reason)
			if err != nil {
				return err
			}
			if have < needed {
				if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense.vote", EntityType: "expense", EntityID: id,
					RequestID: m.RequestID, Data: map[string]any{"amount": h.cents.String(), "have": have, "needed": needed}}); err != nil {
					return err
				}
				return reload(ctx, tx, p, id, &out)
			}
			entry, err := post(ctx, tx, p.OrgID, p.UserID, id, h.facility, h.session, h.category, h.cents, h.day, h.paidFrom, h.memo)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE expenses SET status = 'approved', decided_by = $2, decided_at = now(), decision_reason = $3, entry_id = $4 WHERE id = $1`,
				id, p.UserID, db.NullString(reason), entry); err != nil {
				return err
			}
		} else {
			if err := approvals.MayReject(rule, p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE expenses SET status = 'rejected', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = $1`,
				id, p.UserID, reason); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense." + in.Decision, EntityType: "expense", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"amount": h.cents.String(), "reason": reason}}); err != nil {
			return err
		}
		return reload(ctx, tx, p, id, &out)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// reload reads an expense back, with how its approval stands.
func reload(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID, out *Expense) error {
	x, err := scanExpense(tx.QueryRow(ctx, `SELECT `+expenseColumns+expenseFrom+` WHERE e.id = $1`, id))
	if err != nil {
		return err
	}
	*out = x
	return withProgress(ctx, tx, p.OrgID, out)
}

type CancelInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

// Cancel withdraws an expense recorded by mistake. If it was already posted, the entry is reversed so
// the books show both; nothing is deleted.
func (s *Service) Cancel(ctx context.Context, p *authz.Principal, id uuid.UUID, in CancelInput, m Meta) (Expense, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Expense{}, httpx.FieldErr("reason", "say why it is cancelled.")
	}
	var out Expense
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		h, err := lock(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if h.status != "pending" && h.status != "approved" {
			return httpx.Conflict("not_cancellable", "This expense is already "+h.status+".")
		}
		if h.entry != nil {
			if _, err := ledger.Reverse(ctx, tx, p.OrgID, *h.entry, p.UserID, time.Now().UTC().Truncate(24*time.Hour), reason); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE expenses SET status = 'cancelled', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = $1`, id, p.UserID, reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "expense.cancel", EntityType: "expense", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"amount": h.cents.String(), "reason": reason, "was": h.status}}); err != nil {
			return err
		}
		out, err = scanExpense(tx.QueryRow(ctx, `SELECT `+expenseColumns+expenseFrom+` WHERE e.id = $1`, id))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// TrialBalance reads every account with its balance for a period.
func (s *Service) TrialBalance(ctx context.Context, p *authz.Principal, from, to time.Time) ([]ledger.Balance, error) {
	if !p.Grants.HasOrgWide("ledger.view") {
		return nil, denied()
	}
	var out []ledger.Balance
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = ledger.Balances(ctx, tx, p.OrgID, from, to)
		return err
	})
	return out, err
}
