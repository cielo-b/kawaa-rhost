// Package loans is the cooperative's loan register: what it borrowed, from whom, on what terms, and
// what it has paid back. Money moves post to the books as they are recorded, so the register and the
// loans account say the same.
package loans

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

const (
	permView   = "loan.view"
	permRecord = "loan.record"
)

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Repayment struct {
	ID         uuid.UUID  `json:"id"`
	Principal  string     `json:"principal"`
	Interest   string     `json:"interest"`
	Method     string     `json:"method"`
	PaidOn     string     `json:"paid_on"`
	Reference  *string    `json:"reference"`
	VoidedAt   *time.Time `json:"voided_at"`
	VoidReason *string    `json:"void_reason"`
}

type Loan struct {
	ID              uuid.UUID `json:"id"`
	Lender          string    `json:"lender"`
	Reference       *string   `json:"reference"`
	Principal       string    `json:"principal"`
	Currency        string    `json:"currency"`
	InterestPercent *string   `json:"interest_percent"`
	ReceivedOn      string    `json:"received_on"`
	DueOn           *string   `json:"due_on"`
	MoneyAccount    *string   `json:"money_account"`
	Notes           *string   `json:"notes"`
	// Repaid and InterestPaid leave out cancelled repayments; Outstanding is the principal still owed.
	Repaid       string `json:"repaid"`
	InterestPaid string `json:"interest_paid"`
	Outstanding  string `json:"outstanding"`
	// Status is open, overdue, repaid or cancelled.
	Status       string      `json:"status"`
	CancelReason *string     `json:"cancel_reason"`
	Repayments   []Repayment `json:"repayments"`
}

type LoanInput struct {
	ID              uuid.UUID `json:"id" binding:"required"`
	Lender          string    `json:"lender" binding:"required,max=200"`
	Reference       string    `json:"reference" binding:"max=100"`
	Principal       string    `json:"principal" binding:"required,max=20"`
	InterestPercent string    `json:"interest_percent" binding:"max=10"`
	ReceivedOn      string    `json:"received_on" binding:"required"`
	DueOn           string    `json:"due_on"`
	// MoneyAccount is where the money came in; empty for a loan whose money is already in the books.
	MoneyAccount string `json:"money_account" binding:"omitempty,oneof=cash bank mobile_money"`
	Notes        string `json:"notes" binding:"max=500"`
}

type RepaymentInput struct {
	ID        uuid.UUID `json:"id" binding:"required"`
	Principal string    `json:"principal" binding:"max=20"`
	Interest  string    `json:"interest" binding:"max=20"`
	Method    string    `json:"method" binding:"required,oneof=cash bank mobile_money"`
	PaidOn    string    `json:"paid_on" binding:"required"`
	Reference string    `json:"reference" binding:"max=60"`
}

type ReasonInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

func optional(s string) *string {
	if t := strings.TrimSpace(s); t != "" {
		return &t
	}
	return nil
}

func day(field, value string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", value)
	if err != nil {
		return d, httpx.FieldErr(field, "give a date, like 2026-03-01.")
	}
	return d, nil
}

func may(p *authz.Principal, perm string) error {
	if !p.Grants.HasOrgWide(perm) {
		return httpx.Forbidden("permission_denied", "You do not have permission to do this.")
	}
	return nil
}

// Read lists the cooperative's loans, newest first, or the one named. The caller must have checked
// who may see them; it runs in whatever scope the transaction has.
func Read(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, only *uuid.UUID) ([]Loan, error) {
	rows, err := tx.Query(ctx,
		`SELECT l.id, l.lender, l.reference, l.principal::text, l.currency, l.interest_percent::text, l.received_on::text, l.due_on::text,
		        l.money_account, l.notes, r.principal::numeric(16, 2)::text, r.interest::numeric(16, 2)::text, (l.principal - r.principal)::numeric(16, 2)::text,
		        CASE WHEN l.cancelled_at IS NOT NULL THEN 'cancelled' WHEN l.principal <= r.principal THEN 'repaid'
		             WHEN l.due_on < current_date THEN 'overdue' ELSE 'open' END,
		        l.cancel_reason
		   FROM loans l
		   CROSS JOIN LATERAL (SELECT COALESCE(sum(principal), 0) AS principal, COALESCE(sum(interest), 0) AS interest
		                         FROM loan_repayments WHERE loan_id = l.id AND voided_at IS NULL) r
		  WHERE l.organization_id = $1 AND ($2::uuid IS NULL OR l.id = $2)
		  ORDER BY l.received_on DESC, l.id DESC LIMIT 500`, orgID, only)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Loan, error) {
		l := Loan{Repayments: []Repayment{}}
		return l, r.Scan(&l.ID, &l.Lender, &l.Reference, &l.Principal, &l.Currency, &l.InterestPercent, &l.ReceivedOn, &l.DueOn,
			&l.MoneyAccount, &l.Notes, &l.Repaid, &l.InterestPaid, &l.Outstanding, &l.Status, &l.CancelReason)
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []Loan{}
	}
	at := map[uuid.UUID]int{}
	list := make([]uuid.UUID, len(out))
	for i, l := range out {
		at[l.ID], list[i] = i, l.ID
	}
	paid, err := tx.Query(ctx, `SELECT loan_id, id, principal::text, interest::text, method, paid_on::text, reference, voided_at, void_reason
		FROM loan_repayments WHERE loan_id = ANY ($1) ORDER BY paid_on, id`, list)
	if err != nil {
		return nil, err
	}
	var loan uuid.UUID
	var x Repayment
	_, err = pgx.ForEachRow(paid, []any{&loan, &x.ID, &x.Principal, &x.Interest, &x.Method, &x.PaidOn, &x.Reference, &x.VoidedAt, &x.VoidReason}, func() error {
		out[at[loan]].Repayments = append(out[at[loan]].Repayments, x)
		return nil
	})
	return out, err
}

func (s *Service) List(ctx context.Context, p *authz.Principal) ([]Loan, error) {
	if err := may(p, permView); err != nil {
		return nil, err
	}
	var out []Loan
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = Read(ctx, tx, p.OrgID, nil)
		return err
	})
	return out, err
}

// change runs work for somebody who records loans, one change at a time for the cooperative, and
// answers with the loan as it then stands.
func (s *Service) change(ctx context.Context, p *authz.Principal, loan uuid.UUID, work func(pgx.Tx) error) (*Loan, error) {
	if err := may(p, permRecord); err != nil {
		return nil, err
	}
	var out Loan
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('loans' || $1::text))`, p.OrgID); err != nil {
			return err
		}
		if err := work(tx); err != nil {
			return err
		}
		list, err := Read(ctx, tx, p.OrgID, &loan)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return httpx.NotFound("loan_not_found", "No such loan.")
		}
		out = list[0]
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func found(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*Loan, error) {
	list, err := Read(ctx, tx, orgID, &id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, httpx.NotFound("loan_not_found", "No such loan.")
	}
	return &list[0], nil
}

func log(ctx context.Context, tx pgx.Tx, p *authz.Principal, action string, id uuid.UUID, data any, requestID string) error {
	return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action, EntityType: "loan", EntityID: id, Data: data, RequestID: requestID})
}

// Record adds a loan. Where its money account is given, the money comes into it and is owed.
func (s *Service) Record(ctx context.Context, p *authz.Principal, in LoanInput, requestID string) (*Loan, error) {
	principal, err := money.ParseAmount(in.Principal)
	if err != nil || principal <= 0 {
		return nil, httpx.FieldErr("principal", "must be a positive amount")
	}
	var rate *string
	if t := strings.TrimSpace(in.InterestPercent); t != "" {
		basis, err := money.ParsePercent(t)
		if err != nil || basis < 0 {
			return nil, httpx.FieldErr("interest_percent", "give a percentage, like 12 or 12.5.")
		}
		rate = &t
	}
	received, err := day("received_on", in.ReceivedOn)
	if err != nil {
		return nil, err
	}
	if received.After(time.Now().Add(24 * time.Hour)) {
		return nil, httpx.FieldErr("received_on", "cannot be in the future.")
	}
	var due *time.Time
	if in.DueOn != "" {
		d, err := day("due_on", in.DueOn)
		if err != nil {
			return nil, err
		}
		if d.Before(received) {
			return nil, httpx.FieldErr("due_on", "cannot be before the money was received.")
		}
		due = &d
	}
	if strings.TrimSpace(in.Lender) == "" {
		return nil, httpx.FieldErr("lender", "name who lent it.")
	}
	return s.change(ctx, p, in.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO loans (id, organization_id, lender, reference, principal, currency, interest_percent, received_on, due_on, money_account, notes, recorded_by)
			 SELECT $1, o.id, $3, $4, $5::numeric / 100, o.default_currency, $6::numeric, $7, $8, $9, $10, $11 FROM organizations o WHERE o.id = $2
			 ON CONFLICT (id) DO NOTHING`,
			in.ID, p.OrgID, strings.TrimSpace(in.Lender), optional(in.Reference), int64(principal), rate, received, due, optional(in.MoneyAccount), optional(in.Notes), p.UserID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if in.MoneyAccount != "" {
			if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, Date: received, Memo: "Loan from " + strings.TrimSpace(in.Lender),
				SourceType: "loan", SourceID: in.ID, ActorID: p.UserID}, ledger.MethodAccount(in.MoneyAccount), ledger.Loans, principal); err != nil {
				return err
			}
		}
		return log(ctx, tx, p, "loan.record", in.ID, in, requestID)
	})
}

// Repay records money paid back: part of what was borrowed, interest, or both.
func (s *Service) Repay(ctx context.Context, p *authz.Principal, loan uuid.UUID, in RepaymentInput, requestID string) (*Loan, error) {
	parse := func(field, v string) (money.Cents, error) {
		if strings.TrimSpace(v) == "" {
			return 0, nil
		}
		c, err := money.ParseAmount(v)
		if err != nil || c < 0 {
			return 0, httpx.FieldErr(field, "must be an amount")
		}
		return c, nil
	}
	principal, err := parse("principal", in.Principal)
	if err != nil {
		return nil, err
	}
	interest, err := parse("interest", in.Interest)
	if err != nil {
		return nil, err
	}
	if principal+interest <= 0 {
		return nil, httpx.FieldErr("principal", "give what was paid, of the loan or of interest.")
	}
	paidOn, err := day("paid_on", in.PaidOn)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, p, loan, func(tx pgx.Tx) error {
		l, err := found(ctx, tx, p.OrgID, loan)
		if err != nil {
			return err
		}
		for _, done := range l.Repayments {
			if done.ID == in.ID {
				return nil
			}
		}
		if l.Status == "cancelled" {
			return httpx.Conflict("loan_cancelled", "This loan was cancelled.")
		}
		owed, err := money.ParseAmount(strings.TrimPrefix(l.Outstanding, "-"))
		if err != nil {
			return err
		}
		if principal > owed {
			return httpx.FieldErr("principal", "is more than is still owed: "+l.Outstanding+".")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO loan_repayments (id, organization_id, loan_id, principal, interest, method, paid_on, reference, recorded_by)
			VALUES ($1, $2, $3, $4::numeric / 100, $5::numeric / 100, $6, $7, $8, $9)`,
			in.ID, p.OrgID, loan, int64(principal), int64(interest), in.Method, paidOn, optional(in.Reference), p.UserID); err != nil {
			return err
		}
		account := ledger.MethodAccount(in.Method)
		var lines []ledger.Line
		for _, part := range []struct {
			key    string
			amount money.Cents
		}{{ledger.Loans, principal}, {ledger.LoanInterest, interest}} {
			if part.amount > 0 {
				id, err := ledger.Account(ctx, tx, p.OrgID, part.key)
				if err != nil {
					return err
				}
				lines = append(lines, ledger.Line{AccountID: id, Debit: part.amount})
			}
		}
		from, err := ledger.Account(ctx, tx, p.OrgID, account)
		if err != nil {
			return err
		}
		lines = append(lines, ledger.Line{AccountID: from, Credit: principal + interest})
		if _, err := ledger.Post(ctx, tx, ledger.Entry{OrgID: p.OrgID, Date: paidOn, Memo: "Loan repayment to " + l.Lender,
			SourceType: "loan_repayment", SourceID: in.ID, ActorID: p.UserID, Lines: lines}); err != nil {
			return err
		}
		return log(ctx, tx, p, "loan.repay", loan, in, requestID)
	})
}

func reasonOf(in ReasonInput) (string, error) {
	r := strings.TrimSpace(in.Reason)
	if r == "" {
		return "", httpx.FieldErr("reason", "say why.")
	}
	return r, nil
}

// Cancel takes a loan recorded wrongly out of the register and the books. Repayments go first.
func (s *Service) Cancel(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, requestID string) (*Loan, error) {
	reason, err := reasonOf(in)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, p, id, func(tx pgx.Tx) error {
		l, err := found(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if l.Status == "cancelled" {
			return httpx.Conflict("already_cancelled", "This loan has already been cancelled.")
		}
		for _, r := range l.Repayments {
			if r.VoidedAt == nil {
				return httpx.Conflict("loan_has_repayments", "Cancel its repayments first.")
			}
		}
		if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "loan", id, time.Now().UTC().Truncate(24*time.Hour), reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE loans SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, p.UserID, reason); err != nil {
			return err
		}
		return log(ctx, tx, p, "loan.cancel", id, in, requestID)
	})
}

// VoidRepayment cancels a repayment recorded wrongly; the money is owed again.
func (s *Service) VoidRepayment(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, requestID string) (*Loan, error) {
	reason, err := reasonOf(in)
	if err != nil {
		return nil, err
	}
	var loan uuid.UUID
	if err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT loan_id FROM loan_repayments WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&loan)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("repayment_not_found", "No such repayment.")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return s.change(ctx, p, loan, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE loan_repayments SET voided_at = now(), voided_by = $2, void_reason = $3 WHERE id = $1 AND voided_at IS NULL`, id, p.UserID, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Conflict("already_cancelled", "This repayment has already been cancelled.")
		}
		if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "loan_repayment", id, time.Now().UTC().Truncate(24*time.Hour), reason); err != nil {
			return err
		}
		return log(ctx, tx, p, "loan.repayment.void", loan, in, requestID)
	})
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/loans", httpx.Handle(func(c *gin.Context) error {
		res, err := h.svc.List(c.Request.Context(), authz.From(c))
		if err != nil {
			return err
		}
		c.JSON(http.StatusOK, gin.H{"items": res})
		return nil
	}))
	r.POST("/loans", httpx.Handle(func(c *gin.Context) error {
		var in LoanInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		return reply(c, http.StatusCreated)(h.svc.Record(c.Request.Context(), authz.From(c), in, httpx.RequestID(c)))
	}))
	r.POST("/loans/:id/repayments", httpx.Handle(func(c *gin.Context) error {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return err
		}
		var in RepaymentInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		return reply(c, http.StatusCreated)(h.svc.Repay(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c)))
	}))
	cancel := func(run func(context.Context, *authz.Principal, uuid.UUID, ReasonInput, string) (*Loan, error)) gin.HandlerFunc {
		return httpx.Handle(func(c *gin.Context) error {
			id, err := httpx.ParamUUID(c, "id")
			if err != nil {
				return err
			}
			var in ReasonInput
			if err := httpx.BindJSON(c, &in); err != nil {
				return err
			}
			return reply(c, http.StatusOK)(run(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c)))
		})
	}
	r.POST("/loans/:id/cancel", cancel(h.svc.Cancel))
	r.POST("/loan-repayments/:id/void", cancel(h.svc.VoidRepayment))
}

func reply(c *gin.Context, status int) func(*Loan, error) error {
	return func(l *Loan, err error) error {
		if err != nil {
			return err
		}
		c.JSON(status, l)
		return nil
	}
}
