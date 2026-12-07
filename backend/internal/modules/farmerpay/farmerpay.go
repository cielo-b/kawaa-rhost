// Package farmerpay is the cooperative paying its farmers, in runs.
//
// A run pays many farmers at once. The accountant draws it up, somebody else approves it, and the
// accountant pays it out. There are two kinds:
//
//	owed     what the cooperative owes for coffee it has bought and not yet paid for. It never pays more
//	         than is still owed on a delivery, whoever else has paid some of it (an agent, an earlier run).
//	second   a top-up on coffee already bought: kilos x a rate per kg for each grade the accountant gives.
//	         It is a new debt to the farmers, booked when the run is approved and cleared when it is paid.
//	         A delivery line is in at most one live second payment, so the same coffee is never topped up
//	         twice.
//
// How much a second payment should be is the cooperative's decision, so the rates are an input and the
// system only does the multiplying, farmer by farmer. Drawing a run up reserves what it covers, so two
// runs cannot claim the same money; rejecting or cancelling frees it. Nothing is deleted.
package farmerpay

import (
	"context"
	"errors"
	"fmt"
	"sort"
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

var seeing = []string{"payment.create", "payment.approve", "payment.execute", "second_payment.approve"}

func denied() error {
	return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
}

// orgWide says the caller holds one of the permissions for the whole cooperative. Paying farmers is
// not a site matter, so a site-limited grant is not enough.
func orgWide(p *authz.Principal, perms ...string) bool {
	for _, perm := range perms {
		if p.Grants.HasOrgWide(perm) {
			return true
		}
	}
	return false
}

func today() time.Time { return time.Now().UTC().Truncate(24 * time.Hour) }

// --- What is owed -----------------------------------------------------------------------

type Owed struct {
	FarmerID     uuid.UUID `json:"farmer_id"`
	FarmerNumber string    `json:"farmer_number"`
	FullName     string    `json:"full_name"`
	Phone        *string   `json:"phone"`
	Deliveries   int       `json:"deliveries"`
	Owed         string    `json:"owed"`
}

type openDelivery struct {
	id        uuid.UUID
	farmer    uuid.UUID
	at        time.Time
	receipt   string
	remaining money.Cents
}

// openDeliveries are the deliveries that still have something owed on them: bought, not cancelled, not
// paid in cash at the scale, less whatever an agent or an earlier run has paid. What a live run has
// reserved is taken off too, unless it is the run being asked about.
func openDeliveries(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, session, facility *uuid.UUID, farmers []uuid.UUID, exceptRun *uuid.UUID) ([]openDelivery, error) {
	rows, err := tx.Query(ctx,
		`SELECT d.id, d.farmer_id, d.device_recorded_at, d.receipt_number,
		        round(d.total_amount * 100)::bigint
		          - COALESCE((SELECT sum(round(i.amount * 100)) FROM farmer_cash_payment_items i WHERE i.delivery_id = d.id), 0)::bigint
		          - COALESCE((SELECT sum(round(i.amount * 100)) FROM farmer_payment_items i WHERE i.delivery_id = d.id), 0)::bigint
		   FROM deliveries d
		  WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND NOT d.cash_paid_at_delivery
		    AND ($2::uuid IS NULL OR d.session_id = $2) AND ($3::uuid IS NULL OR d.facility_id = $3)
		    AND (COALESCE(cardinality($4::uuid[]), 0) = 0 OR d.farmer_id = ANY($4))
		  ORDER BY d.device_recorded_at, d.receipt_number`, orgID, session, facility, farmers)
	if err != nil {
		return nil, err
	}
	var all []openDelivery
	for rows.Next() {
		var d openDelivery
		var rem int64
		if err := rows.Scan(&d.id, &d.farmer, &d.at, &d.receipt, &rem); err != nil {
			rows.Close()
			return nil, err
		}
		d.remaining = money.Cents(rem)
		if d.remaining > 0 {
			all = append(all, d)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Money a live owed run has set aside is not available to another run, oldest delivery first.
	res, err := tx.Query(ctx,
		`SELECT l.farmer_id, round(l.amount * 100)::bigint FROM farmer_payment_run_lines l JOIN farmer_payment_runs r ON r.id = l.run_id
		  WHERE r.organization_id = $1 AND r.kind = 'owed' AND r.status IN ('pending_approval', 'approved')
		    AND ($2::uuid IS NULL OR r.id <> $2)`, orgID, exceptRun)
	if err != nil {
		return nil, err
	}
	reserved := map[uuid.UUID]int64{}
	for res.Next() {
		var f uuid.UUID
		var c int64
		if err := res.Scan(&f, &c); err != nil {
			res.Close()
			return nil, err
		}
		reserved[f] += c
	}
	res.Close()
	if err := res.Err(); err != nil {
		return nil, err
	}
	for i := range all {
		if r := reserved[all[i].farmer]; r > 0 {
			take := min(r, int64(all[i].remaining))
			all[i].remaining -= money.Cents(take)
			reserved[all[i].farmer] -= take
		}
	}
	out := all[:0]
	for _, d := range all {
		if d.remaining > 0 {
			out = append(out, d)
		}
	}
	return out, nil
}

// Owing lists the farmers the cooperative owes for coffee it has bought, most owed first.
func (s *Service) Owing(ctx context.Context, p *authz.Principal, session, facility *uuid.UUID, search string) ([]Owed, error) {
	if !orgWide(p, seeing...) {
		return nil, denied()
	}
	out := []Owed{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		open, err := openDeliveries(ctx, tx, p.OrgID, session, facility, nil, nil)
		if err != nil {
			return err
		}
		by := map[uuid.UUID]*Owed{}
		var order []uuid.UUID
		cents := map[uuid.UUID]int64{}
		for _, d := range open {
			if by[d.farmer] == nil {
				by[d.farmer] = &Owed{FarmerID: d.farmer}
				order = append(order, d.farmer)
			}
			by[d.farmer].Deliveries++
			cents[d.farmer] += int64(d.remaining)
		}
		if len(order) == 0 {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id, farmer_number, full_name, phone FROM farmers WHERE organization_id = $1 AND id = ANY($2)`, p.OrgID, order)
		if err != nil {
			return err
		}
		defer rows.Close()
		q := strings.ToLower(strings.TrimSpace(search))
		for rows.Next() {
			var id uuid.UUID
			var number, name string
			var phone *string
			if err := rows.Scan(&id, &number, &name, &phone); err != nil {
				return err
			}
			o := by[id]
			o.FarmerNumber, o.FullName, o.Phone, o.Owed = number, name, phone, money.Cents(cents[id]).String()
			if q == "" || strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(number), q) || (phone != nil && strings.Contains(*phone, q)) {
				out = append(out, *o)
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if a, b := cents[out[i].FarmerID], cents[out[j].FarmerID]; a != b {
				return a > b
			}
			return out[i].FullName < out[j].FullName
		})
		return rows.Err()
	})
	return out, err
}

// --- Runs -------------------------------------------------------------------------------

type RunLine struct {
	FarmerID     uuid.UUID `json:"farmer_id"`
	FarmerNumber string    `json:"farmer_number"`
	FullName     string    `json:"full_name"`
	Phone        *string   `json:"phone"`
	Kg           *string   `json:"kg"`
	Amount       string    `json:"amount"`
}

type Run struct {
	ID             uuid.UUID      `json:"id"`
	Kind           string         `json:"kind"`
	Status         string         `json:"status"`
	SessionID      *uuid.UUID     `json:"session_id"`
	FacilityID     *uuid.UUID     `json:"facility_id"`
	Note           *string        `json:"note"`
	Currency       string         `json:"currency"`
	TotalAmount    string         `json:"total_amount"`
	Farmers        int            `json:"farmers"`
	Params         map[string]any `json:"params"`
	CreatedBy      *string        `json:"created_by"`
	CreatedByID    uuid.UUID      `json:"created_by_id"`
	CreatedAt      time.Time      `json:"created_at"`
	DecidedBy      *string        `json:"decided_by"`
	DecidedAt      *time.Time     `json:"decided_at"`
	DecisionReason *string        `json:"decision_reason"`
	PaidAt         *time.Time     `json:"paid_at"`
	PayMethod      *string        `json:"pay_method"`
	PayReference   *string        `json:"pay_reference"`
	Lines          []RunLine      `json:"lines"` // detail only
	// Approval says how many approvals a waiting run needs, who has given theirs and who may; it is
	// null once decided.
	Approval *approvals.Progress `json:"approval"`
}

// approvalKind is the kind of approval rule a run falls under.
func approvalKind(runKind string) string {
	if runKind == "second" {
		return approvals.SecondPayment
	}
	return approvals.FarmerPayment
}

// withProgress fills in how a waiting run stands against the rule for its total.
func withProgress(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, r *Run) error {
	if r.Status != "pending_approval" {
		return nil
	}
	cents, err := money.ParseAmount(r.TotalAmount)
	if err != nil {
		return err
	}
	r.Approval, err = approvals.ProgressFor(ctx, tx, orgID, approvalKind(r.Kind), "farmer_run", r.ID, int64(cents), r.CreatedByID)
	return err
}

const runColumns = `r.id, r.kind, r.status, r.session_id, r.facility_id, r.note, r.currency, r.total_amount::text,
	(SELECT count(*)::int FROM farmer_payment_run_lines l WHERE l.run_id = r.id), r.params,
	cu.full_name, r.created_by, r.created_at, du.full_name, r.decided_at, r.decision_reason, r.paid_at, r.pay_method, r.pay_reference`
const runFrom = ` FROM farmer_payment_runs r LEFT JOIN users cu ON cu.id = r.created_by LEFT JOIN users du ON du.id = r.decided_by`

func scanRun(row pgx.Row) (r Run, err error) {
	err = row.Scan(&r.ID, &r.Kind, &r.Status, &r.SessionID, &r.FacilityID, &r.Note, &r.Currency, &r.TotalAmount, &r.Farmers, &r.Params,
		&r.CreatedBy, &r.CreatedByID, &r.CreatedAt, &r.DecidedBy, &r.DecidedAt, &r.DecisionReason, &r.PaidAt, &r.PayMethod, &r.PayReference)
	return
}

func loadRun(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, withLines bool) (Run, error) {
	r, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+runFrom+` WHERE r.id = $1 AND r.organization_id = $2`, id, orgID))
	if err != nil {
		return r, err
	}
	if err := withProgress(ctx, tx, orgID, &r); err != nil {
		return r, err
	}
	r.Lines = []RunLine{}
	if !withLines {
		return r, nil
	}
	rows, err := tx.Query(ctx,
		`SELECT l.farmer_id, f.farmer_number, f.full_name, f.phone, l.kg::text, l.amount::text
		   FROM farmer_payment_run_lines l JOIN farmers f ON f.id = l.farmer_id WHERE l.run_id = $1 ORDER BY f.full_name, f.farmer_number`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var l RunLine
		if err := rows.Scan(&l.FarmerID, &l.FarmerNumber, &l.FullName, &l.Phone, &l.Kg, &l.Amount); err != nil {
			return r, err
		}
		r.Lines = append(r.Lines, l)
	}
	return r, rows.Err()
}

type Rate struct {
	GradeID   uuid.UUID `json:"grade_id" binding:"required"`
	RatePerKg string    `json:"rate_per_kg" binding:"required"`
}

type CreateInput struct {
	ID         *uuid.UUID  `json:"id"`
	Kind       string      `json:"kind" binding:"required,oneof=owed second"`
	SessionID  *uuid.UUID  `json:"session_id"`
	FacilityID *uuid.UUID  `json:"facility_id"`
	FarmerIDs  []uuid.UUID `json:"farmer_ids" binding:"max=5000"`
	Note       string      `json:"note" binding:"max=300"`
	// A second payment's delivery dates (whole days, the last one included) and the rate for each grade.
	DeliveredFrom string `json:"delivered_from"`
	DeliveredTo   string `json:"delivered_to"`
	Rates         []Rate `json:"rates" binding:"max=50,dive"`
}

type draftLine struct {
	farmer uuid.UUID
	cents  money.Cents
	grams  int64
}

// Create draws a run up and reserves what it covers. Sending the same id again returns the run.
func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateInput, m Meta) (Run, bool, error) {
	if !p.Grants.HasOrgWide("payment.create") {
		return Run{}, false, denied()
	}
	if in.Kind == "second" && in.SessionID == nil {
		return Run{}, false, httpx.FieldErr("session_id", "choose the season a second payment is for.")
	}
	if in.Kind == "second" && len(in.Rates) == 0 {
		return Run{}, false, httpx.FieldErr("rates", "give a rate per kg for at least one grade.")
	}
	rates := map[uuid.UUID]money.Cents{}
	for i, r := range in.Rates {
		c, err := money.ParseAmount(r.RatePerKg)
		if err != nil {
			return Run{}, false, httpx.FieldErr(fmt.Sprintf("rates[%d].rate_per_kg", i), err.Error())
		}
		if c <= 0 {
			return Run{}, false, httpx.FieldErr(fmt.Sprintf("rates[%d].rate_per_kg", i), "must be more than zero.")
		}
		if _, dup := rates[r.GradeID]; dup {
			return Run{}, false, httpx.FieldErr(fmt.Sprintf("rates[%d].grade_id", i), "this grade is given twice.")
		}
		rates[r.GradeID] = c
	}
	var from, to *time.Time
	for name, v := range map[string]*string{"delivered_from": &in.DeliveredFrom, "delivered_to": &in.DeliveredTo} {
		if strings.TrimSpace(*v) == "" {
			continue
		}
		d, err := time.Parse("2006-01-02", *v)
		if err != nil {
			return Run{}, false, httpx.FieldErr(name, "must be a date such as 2026-11-26.")
		}
		if name == "delivered_to" {
			d = d.AddDate(0, 0, 1)
			to = &d
		} else {
			from = &d
		}
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var out Run
	repeat := false
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if existing, err := loadRun(ctx, tx, p.OrgID, id, true); err == nil {
			out, repeat = existing, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var currency string
		if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1 FOR UPDATE`, p.OrgID).Scan(&currency); err != nil {
			return err // the lock also serializes runs, so two cannot reserve the same money
		}
		var lines []draftLine
		type second struct {
			delivery uuid.UUID
			line     int
			cents    money.Cents
		}
		var items []second
		if in.Kind == "owed" {
			open, err := openDeliveries(ctx, tx, p.OrgID, in.SessionID, in.FacilityID, in.FarmerIDs, nil)
			if err != nil {
				return err
			}
			total := map[uuid.UUID]int64{}
			var order []uuid.UUID
			for _, d := range open {
				if _, ok := total[d.farmer]; !ok {
					order = append(order, d.farmer)
				}
				total[d.farmer] += int64(d.remaining)
			}
			for _, f := range order {
				lines = append(lines, draftLine{farmer: f, cents: money.Cents(total[f])})
			}
		} else {
			rows, err := tx.Query(ctx,
				`SELECT d.farmer_id, d.id, l.line_no, l.grade_id, round(l.net_kg * 1000)::bigint
				   FROM delivery_lines l JOIN deliveries d ON d.id = l.delivery_id
				  WHERE d.organization_id = $1 AND d.session_id = $2 AND d.status IN ('recorded', 'verified')
				    AND ($3::uuid IS NULL OR d.facility_id = $3)
				    AND ($4::timestamptz IS NULL OR d.device_recorded_at >= $4) AND ($5::timestamptz IS NULL OR d.device_recorded_at < $5)
				    AND (COALESCE(cardinality($6::uuid[]), 0) = 0 OR d.farmer_id = ANY($6))
				    AND NOT EXISTS (SELECT 1 FROM farmer_second_items x WHERE x.delivery_id = l.delivery_id AND x.line_no = l.line_no AND NOT x.voided)`,
				p.OrgID, in.SessionID, in.FacilityID, from, to, in.FarmerIDs)
			if err != nil {
				return err
			}
			byFarmer := map[uuid.UUID]*draftLine{}
			var order []uuid.UUID
			for rows.Next() {
				var farmer, delivery, grade uuid.UUID
				var line int
				var grams int64
				if err := rows.Scan(&farmer, &delivery, &line, &grade, &grams); err != nil {
					rows.Close()
					return err
				}
				rate, ok := rates[grade]
				if !ok {
					continue
				}
				c := money.PerKg(rate, money.Grams(grams), currency)
				if c <= 0 {
					continue
				}
				if byFarmer[farmer] == nil {
					byFarmer[farmer] = &draftLine{farmer: farmer}
					order = append(order, farmer)
				}
				byFarmer[farmer].cents += c
				byFarmer[farmer].grams += grams
				items = append(items, second{delivery, line, c})
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, f := range order {
				lines = append(lines, *byFarmer[f])
			}
		}
		if len(lines) == 0 {
			return httpx.Conflict("nothing_to_pay", "There is nothing to pay for these choices.")
		}
		sort.Slice(lines, func(i, j int) bool { return lines[i].farmer.String() < lines[j].farmer.String() })
		var total money.Cents
		for _, l := range lines {
			total += l.cents
		}
		params := map[string]any{}
		if from != nil {
			params["delivered_from"] = in.DeliveredFrom
		}
		if to != nil {
			params["delivered_to"] = in.DeliveredTo
		}
		if len(rates) > 0 {
			rs := map[string]string{}
			for g, c := range rates {
				rs[g.String()] = c.String()
			}
			params["rates"] = rs
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO farmer_payment_runs (id, organization_id, kind, session_id, facility_id, note, params, currency, total_amount, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, ($9::numeric / 100), $10)`,
			id, p.OrgID, in.Kind, in.SessionID, in.FacilityID, db.NullString(strings.TrimSpace(in.Note)), mustJSON(params), currency, int64(total), p.UserID); err != nil {
			return err
		}
		for _, l := range lines {
			var kg any
			if in.Kind == "second" {
				kg = fmt.Sprintf("%d.%03d", l.grams/1000, l.grams%1000)
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO farmer_payment_run_lines (run_id, organization_id, farmer_id, kg, amount) VALUES ($1, $2, $3, $4::numeric, ($5::numeric / 100))`,
				id, p.OrgID, l.farmer, kg, int64(l.cents)); err != nil {
				return err
			}
		}
		for _, it := range items {
			if _, err := tx.Exec(ctx,
				`INSERT INTO farmer_second_items (run_id, organization_id, delivery_id, line_no, amount) VALUES ($1, $2, $3, $4, ($5::numeric / 100))`,
				id, p.OrgID, it.delivery, it.line, int64(it.cents)); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_run.create", EntityType: "farmer_payment_run", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"kind": in.Kind, "farmers": len(lines), "total": total.String()}}); err != nil {
			return err
		}
		var err error
		out, err = loadRun(ctx, tx, p.OrgID, id, true)
		return err
	})
	return out, repeat, err
}

// Runs lists runs, newest first.
func (s *Service) Runs(ctx context.Context, p *authz.Principal, status string) ([]Run, error) {
	if !orgWide(p, seeing...) {
		return nil, denied()
	}
	out := []Run{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+runColumns+runFrom+` WHERE r.organization_id = $1 AND ($2 = '' OR r.status = $2)
			ORDER BY (r.status IN ('pending_approval', 'approved')) DESC, r.created_at DESC LIMIT 500`, p.OrgID, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRun(rows)
			if err != nil {
				return err
			}
			r.Lines = []RunLine{}
			out = append(out, r)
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

// Get reads one run with every farmer it pays.
func (s *Service) Get(ctx context.Context, p *authz.Principal, id uuid.UUID) (Run, error) {
	if !orgWide(p, seeing...) {
		return Run{}, denied()
	}
	var out Run
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = loadRun(ctx, tx, p.OrgID, id, true)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

func mustJSON(v map[string]any) string {
	// A map of strings cannot fail to encode.
	b, _ := jsonMarshal(v)
	return string(b)
}

// lockRun reads a run under a lock.
func lockRun(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID) (kind, status string, creator uuid.UUID, total money.Cents, err error) {
	var cents int64
	err = tx.QueryRow(ctx, `SELECT kind, status, created_by, round(total_amount * 100)::bigint FROM farmer_payment_runs WHERE id = $1 AND organization_id = $2 FOR UPDATE`,
		id, p.OrgID).Scan(&kind, &status, &creator, &cents)
	return kind, status, creator, money.Cents(cents), err
}

func approvePerm(kind string) string {
	if kind == "second" {
		return "second_payment.approve"
	}
	return "payment.approve"
}

type DecisionInput struct {
	Reason string `json:"reason" binding:"max=300"`
}

// release frees what a run had reserved so it can be drawn up again.
func release(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE farmer_second_items SET voided = true WHERE run_id = $1`, id)
	return err
}

// Approve lets a run be paid. A second payment is a new debt to the farmers, so it is booked now. The
// person who drew it up cannot approve it.
func (s *Service) Approve(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (Run, error) {
	return s.decide(ctx, p, id, "approved", in, m)
}

// Reject refuses a run and frees what it reserved.
func (s *Service) Reject(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (Run, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return Run{}, httpx.FieldErr("reason", "say why it is rejected.")
	}
	return s.decide(ctx, p, id, "rejected", in, m)
}

func (s *Service) decide(ctx context.Context, p *authz.Principal, id uuid.UUID, status string, in DecisionInput, m Meta) (Run, error) {
	var out Run
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		kind, was, creator, total, err := lockRun(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if !p.Grants.HasOrgWide(approvePerm(kind)) {
			return denied()
		}
		if was != "pending_approval" {
			return httpx.Conflict("invalid_status", "Only a run waiting for approval can be decided (this one is "+was+").")
		}
		if creator == p.UserID {
			return httpx.Conflict("own_run", "Somebody other than the person who drew a run up must decide it.")
		}
		rule, err := approvals.RuleFor(ctx, tx, p.OrgID, approvalKind(kind), int64(total))
		if err != nil {
			return err
		}
		if status == "approved" {
			// Each approver's yes is kept; the run is approved when enough people have given theirs.
			have, needed, err := approvals.Vote(ctx, tx, p.OrgID, "farmer_run", id, p.UserID, creator, rule, in.Reason)
			if err != nil {
				return err
			}
			if have < needed {
				if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_run.vote", EntityType: "farmer_payment_run", EntityID: id,
					RequestID: m.RequestID, Data: map[string]any{"kind": kind, "total": total.String(), "have": have, "needed": needed}}); err != nil {
					return err
				}
				out, err = loadRun(ctx, tx, p.OrgID, id, true)
				return err
			}
		} else if err := approvals.MayReject(rule, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE farmer_payment_runs SET status = $2, decided_by = $3, decided_at = now(), decision_reason = $4 WHERE id = $1`,
			id, status, p.UserID, db.NullString(strings.TrimSpace(in.Reason))); err != nil {
			return err
		}
		if status == "rejected" {
			if err := release(ctx, tx, id); err != nil {
				return err
			}
		} else if kind == "second" {
			if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, Date: today(), Memo: "Second payment to farmers approved",
				SourceType: "farmer_run_accrual", SourceID: id, ActorID: p.UserID}, ledger.FarmerSecond, ledger.OwedFarmers, total); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_run." + strings.TrimSuffix(status, "d"), EntityType: "farmer_payment_run", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"kind": kind, "total": total.String(), "reason": strings.TrimSpace(in.Reason)}}); err != nil {
			return err
		}
		out, err = loadRun(ctx, tx, p.OrgID, id, true)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

type CancelInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

// Cancel withdraws a run that has not been paid. If its second payment was already booked, the entry
// is reversed, so the books show both.
func (s *Service) Cancel(ctx context.Context, p *authz.Principal, id uuid.UUID, in CancelInput, m Meta) (Run, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Run{}, httpx.FieldErr("reason", "say why it is cancelled.")
	}
	var out Run
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		kind, was, _, total, err := lockRun(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if !p.Grants.HasOrgWide("payment.create") && !p.Grants.HasOrgWide(approvePerm(kind)) {
			return denied()
		}
		if was != "pending_approval" && was != "approved" {
			return httpx.Conflict("invalid_status", "A run that is "+was+" cannot be cancelled.")
		}
		if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "farmer_run_accrual", id, today(), reason); err != nil {
			return err
		}
		if err := release(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE farmer_payment_runs SET status = 'cancelled', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = $1`, id, p.UserID, reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_run.cancel", EntityType: "farmer_payment_run", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"kind": kind, "total": total.String(), "was": was, "reason": reason}}); err != nil {
			return err
		}
		out, err = loadRun(ctx, tx, p.OrgID, id, true)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

type PayInput struct {
	Method    string `json:"method" binding:"required,oneof=cash mobile_money bank_transfer"`
	Reference string `json:"reference" binding:"max=100"`
}

// Pay marks an approved run paid, the money having left cash, bank or mobile money. An owed run is
// spread over each farmer's deliveries, oldest first, so what was paid is recorded against the coffee
// it was for. If a farmer's balance has gone down since the run was drawn up (a delivery was reversed,
// an agent paid), the run is refused rather than overpaying; cancel it and draw it up again.
func (s *Service) Pay(ctx context.Context, p *authz.Principal, id uuid.UUID, in PayInput, m Meta) (Run, error) {
	if !p.Grants.HasOrgWide("payment.execute") {
		return Run{}, denied()
	}
	var out Run
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		kind, was, _, total, err := lockRun(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if was != "approved" {
			return httpx.Conflict("invalid_status", "Only an approved run can be paid (this one is "+was+").")
		}
		if kind == "owed" {
			var session, facility *uuid.UUID // what the run was drawn up for
			if err := tx.QueryRow(ctx, `SELECT session_id, facility_id FROM farmer_payment_runs WHERE id = $1`, id).Scan(&session, &facility); err != nil {
				return err
			}
			open, err := openDeliveries(ctx, tx, p.OrgID, session, facility, nil, &id)
			if err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT farmer_id, round(amount * 100)::bigint FROM farmer_payment_run_lines WHERE run_id = $1`, id)
			if err != nil {
				return err
			}
			want := map[uuid.UUID]int64{}
			for rows.Next() {
				var f uuid.UUID
				var c int64
				if err := rows.Scan(&f, &c); err != nil {
					rows.Close()
					return err
				}
				want[f] = c
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, d := range open { // oldest first, as the query orders them
				w := want[d.farmer]
				if w <= 0 {
					continue
				}
				part := min(w, int64(d.remaining))
				want[d.farmer] -= part
				if _, err := tx.Exec(ctx, `INSERT INTO farmer_payment_items (run_id, organization_id, farmer_id, delivery_id, amount) VALUES ($1, $2, $3, $4, ($5::numeric / 100))`,
					id, p.OrgID, d.farmer, d.id, part); err != nil {
					return err
				}
			}
			for f, left := range want {
				if left > 0 {
					return &httpx.Error{Status: 409, Code: "balance_changed", Detail: "What is owed to a farmer has gone down since this run was drawn up. Cancel it and draw it up again.",
						Details: map[string]any{"farmer_id": f, "short_by": money.Cents(left).String()}}
				}
			}
		}
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, Date: today(), Memo: "Farmers paid",
			SourceType: "farmer_run", SourceID: id, ActorID: p.UserID}, ledger.OwedFarmers, ledger.MethodAccount(in.Method), total); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE farmer_payment_runs SET status = 'paid', paid_by = $2, paid_at = now(), pay_method = $3, pay_reference = $4 WHERE id = $1`,
			id, p.UserID, in.Method, db.NullString(strings.TrimSpace(in.Reference))); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_run.paid", EntityType: "farmer_payment_run", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"kind": kind, "total": total.String(), "method": in.Method, "reference": in.Reference}}); err != nil {
			return err
		}
		out, err = loadRun(ctx, tx, p.OrgID, id, true)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}
