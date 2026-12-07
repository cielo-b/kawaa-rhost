package stock

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// What buyers paid for the coffee a station sold.
//
// A sale is an approved send-out with purpose "sale", priced afterwards. The accountant records each
// payment that reaches the cooperative against it; a sale may be paid in parts. Payments are never
// edited or deleted: a wrong one is voided with a reason and stops counting.

type SalePayment struct {
	ID     uuid.UUID `json:"id"`
	Amount string    `json:"amount"`
	Method string    `json:"method"`
	// AdvanceID is set when the payment is an advance from the buyer applied to this sale.
	AdvanceID  *uuid.UUID `json:"advance_id"`
	Reference  *string    `json:"reference"`
	Note       *string    `json:"note"`
	ReceivedAt time.Time  `json:"received_at"`
	RecordedBy *string    `json:"recorded_by"`
	VoidedAt   *time.Time `json:"voided_at"`
	VoidedBy   *string    `json:"voided_by"`
	VoidReason *string    `json:"void_reason"`
}

// Receivable is one priced sale with what has been paid against it.
type Receivable struct {
	ID         uuid.UUID `json:"id"`
	FacilityID uuid.UUID `json:"facility_id"`
	// At is when the sale was approved and the coffee went out.
	At        time.Time `json:"at"`
	Buyer     string    `json:"buyer"`
	Reference *string   `json:"reference"`
	TotalKg   string    `json:"total_kg"`
	Currency  string    `json:"currency"`
	Amount    string    `json:"amount"`
	// Paid counts only payments that have not been voided.
	Paid        string `json:"paid"`
	Outstanding string `json:"outstanding"`
	// Status is unpaid, partly_paid or paid.
	Status string `json:"status"`
	// DueOn is the date the buyer is to have paid by, or empty when none was agreed. A sale is Overdue
	// when something is still owed after it, and OverdueDays says for how long.
	DueOn       *string       `json:"due_on"`
	Overdue     bool          `json:"overdue"`
	OverdueDays int           `json:"overdue_days"`
	LastPaidAt  *time.Time    `json:"last_paid_at"`
	Payments    []SalePayment `json:"payments"`
	cents, paid int64
}

type Receivables struct {
	FacilityID       uuid.UUID    `json:"facility_id"`
	Currency         string       `json:"currency"`
	Items            []Receivable `json:"items"`
	TotalAmount      string       `json:"total_amount"`
	TotalPaid        string       `json:"total_paid"`
	TotalOutstanding string       `json:"total_outstanding"`
	// TotalOverdue is what is owed on sales whose due date has passed, in OverdueSales sales. NoDueDate is
	// what is owed on sales with no date agreed, which are never counted as late.
	TotalOverdue string `json:"total_overdue"`
	OverdueSales int    `json:"overdue_sales"`
	NoDueDate    string `json:"owed_without_due_date"`
	// UnpricedSales are approved sales still waiting for a price, so they have no amount to collect.
	UnpricedSales int `json:"unpriced_sales"`
}

func canSeeReceipts(p *authz.Principal, facility uuid.UUID) bool {
	return canSeePrice(p, facility) || p.Grants.HasAt("stock.payment.record", facility)
}

func saleStatus(amount, paid int64) string {
	switch {
	case paid >= amount:
		return "paid"
	case paid > 0:
		return "partly_paid"
	default:
		return "unpaid"
	}
}

// receivableQuery says which sales to read: those of one station or of every station, approved in the
// dates, or just one, or only those to one buyer (by the name folded with foldBuyer).
type receivableQuery struct {
	facility *uuid.UUID
	from, to time.Time
	only     *uuid.UUID
	buyer    string
	// owing keeps the sales that may still have something owed on them, so that the limit is not used up
	// by paid ones. It lets a few more through than that, since the amount is rounded line by line: the
	// caller checks what is owed.
	owing bool
	limit int
}

// foldBuyer is how two spellings of a buyer's name are taken to be the same: capitals and the spaces
// round the edges do not count.
func foldBuyer(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// loadReceivables reads the priced sales that match the query, each with its payments, newest first.
// It also says how many approved sales in them are still waiting for a price.
func loadReceivables(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, currency string, q receivableQuery) ([]Receivable, int, error) {
	if q.limit == 0 {
		q.limit = 500
	}
	rows, err := tx.Query(ctx,
		`SELECT r.id, r.facility_id, r.decided_at, COALESCE(r.destination_other, ''), r.reference, to_char(r.payment_due_on, 'YYYY-MM-DD'),
		        COALESCE(sum(round(l.kg * 1000)::bigint), 0)::bigint,
		        bool_and(l.unit_price IS NOT NULL)
		   FROM stock_out_requests r JOIN stock_out_request_lines l ON l.request_id = r.id
		  WHERE r.organization_id = $1 AND ($2::uuid IS NULL OR r.facility_id = $2) AND r.purpose = 'sale' AND r.status = 'approved'
		    AND (($3::uuid IS NOT NULL AND r.id = $3) OR ($3::uuid IS NULL AND r.decided_at >= $4 AND r.decided_at < $5))
		    AND ($6 = '' OR lower(btrim(COALESCE(r.destination_other, ''))) = $6)
		  GROUP BY r.id
		 HAVING NOT $7::boolean OR (bool_and(l.unit_price IS NOT NULL) AND sum(l.kg * l.unit_price) + count(*) >
		        (SELECT COALESCE(sum(p.amount), 0) FROM stock_sale_payments p WHERE p.request_id = r.id AND p.voided_at IS NULL))
		  ORDER BY r.decided_at DESC, r.id DESC LIMIT $8`, orgID, q.facility, q.only, q.from, q.to, q.buyer, q.owing, q.limit)
	if err != nil {
		return nil, 0, err
	}
	var out []Receivable
	unpriced := 0
	order := map[uuid.UUID]int{}
	for rows.Next() {
		var r Receivable
		var grams int64
		var priced bool
		if err := rows.Scan(&r.ID, &r.FacilityID, &r.At, &r.Buyer, &r.Reference, &r.DueOn, &grams, &priced); err != nil {
			rows.Close()
			return nil, 0, err
		}
		if !priced {
			unpriced++
			continue
		}
		r.Currency, r.TotalKg, r.Payments = currency, money.Grams(grams).String(), []SalePayment{}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	// The amount is worked out line by line, as the sales figures do, so the two always agree.
	for i := range out {
		order[out[i].ID] = i
	}
	lines, err := tx.Query(ctx,
		`SELECT l.request_id, round(l.kg * 1000)::bigint, round(l.unit_price * 100)::bigint
		   FROM stock_out_request_lines l WHERE l.request_id = ANY($1) AND l.unit_price IS NOT NULL`, idsOf(out))
	if err != nil {
		return nil, 0, err
	}
	for lines.Next() {
		var id uuid.UUID
		var grams, price int64
		if err := lines.Scan(&id, &grams, &price); err != nil {
			lines.Close()
			return nil, 0, err
		}
		out[order[id]].cents += int64(money.PerKg(money.Cents(price), money.Grams(grams), currency))
	}
	lines.Close()
	if err := lines.Err(); err != nil {
		return nil, 0, err
	}
	pays, err := tx.Query(ctx,
		`SELECT p.request_id, p.id, p.amount::text, p.method, p.advance_id, p.reference, p.note, p.received_at, ru.full_name,
		        p.voided_at, vu.full_name, p.void_reason
		   FROM stock_sale_payments p
		   LEFT JOIN users ru ON ru.id = p.recorded_by LEFT JOIN users vu ON vu.id = p.voided_by
		  WHERE p.request_id = ANY($1) ORDER BY p.received_at, p.recorded_at`, idsOf(out))
	if err != nil {
		return nil, 0, err
	}
	for pays.Next() {
		var id uuid.UUID
		var sp SalePayment
		if err := pays.Scan(&id, &sp.ID, &sp.Amount, &sp.Method, &sp.AdvanceID, &sp.Reference, &sp.Note, &sp.ReceivedAt, &sp.RecordedBy, &sp.VoidedAt, &sp.VoidedBy, &sp.VoidReason); err != nil {
			pays.Close()
			return nil, 0, err
		}
		r := &out[order[id]]
		r.Payments = append(r.Payments, sp)
		if sp.VoidedAt == nil {
			c, _ := money.ParseAmount(sp.Amount)
			r.paid += int64(c)
			if r.LastPaidAt == nil || sp.ReceivedAt.After(*r.LastPaidAt) {
				t := sp.ReceivedAt
				r.LastPaidAt = &t
			}
		}
	}
	pays.Close()
	if err := pays.Err(); err != nil {
		return nil, 0, err
	}
	for i := range out {
		r := &out[i]
		r.Amount, r.Paid, r.Outstanding = money.Cents(r.cents).String(), money.Cents(r.paid).String(), money.Cents(max(r.cents-r.paid, 0)).String()
		r.Status = saleStatus(r.cents, r.paid)
		if r.DueOn != nil && r.cents > r.paid {
			if due, err := time.Parse("2006-01-02", *r.DueOn); err == nil && due.Before(today()) {
				r.Overdue, r.OverdueDays = true, int(today().Sub(due).Hours()/24)
			}
		}
	}
	return out, unpriced, nil
}

func idsOf(rs []Receivable) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.ID
	}
	return out
}

// allTime is a span that takes in every sale.
func allTime() (time.Time, time.Time) { return time.Unix(0, 0), time.Now().AddDate(1, 0, 0) }

// withOlderDebts adds to the sales of some dates those outside them that are still owed on, keeping the
// newest first.
func withOlderDebts(inDates, owing []Receivable) []Receivable {
	listed := map[uuid.UUID]bool{}
	for _, r := range inDates {
		listed[r.ID] = true
	}
	out := inDates
	for _, r := range owing {
		if !listed[r.ID] {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b Receivable) int { return b.At.Compare(a.At) })
	return out
}

// Receivables lists what a station's sales came to and what has been paid, newest first: the sales of the
// dates, and every other sale still owed on, since a debt does not go away with age. What was sold and paid
// is that of the dates; what is owed and late is all of it. status narrows the lines to "open" (not fully
// paid), "overdue" or "paid".
func (s *Service) Receivables(ctx context.Context, p *authz.Principal, facility uuid.UUID, from, to time.Time, status string) (Receivables, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return Receivables{}, err
	}
	if !canSeeReceipts(p, facility) {
		return Receivables{}, httpx.Forbidden("permission_denied", "You do not have permission to see selling prices.")
	}
	if status != "" && status != "open" && status != "paid" && status != "overdue" {
		return Receivables{}, httpx.FieldErr("status", "must be open, paid or overdue.")
	}
	out := Receivables{FacilityID: facility, Items: []Receivable{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&out.Currency); err != nil {
			return err
		}
		inDates, unpriced, err := loadReceivables(ctx, tx, p.OrgID, out.Currency, receivableQuery{facility: &facility, from: from, to: to})
		if err != nil {
			return err
		}
		ever, until := allTime()
		owing, _, err := loadReceivables(ctx, tx, p.OrgID, out.Currency, receivableQuery{facility: &facility, from: ever, to: until, owing: true, limit: 5000})
		if err != nil {
			return err
		}
		out.UnpricedSales = unpriced
		var amount, paid, owed, late, undated int64
		for _, r := range inDates { // totals cover every sale, whatever the status filter
			amount, paid = amount+r.cents, paid+r.paid
		}
		for _, r := range owing {
			due := max(r.cents-r.paid, 0)
			owed += due
			switch {
			case r.Overdue:
				late += due
				out.OverdueSales++
			case r.DueOn == nil:
				undated += due
			}
		}
		items := withOlderDebts(inDates, slices.DeleteFunc(owing, func(r Receivable) bool { return r.Status == "paid" }))
		for _, r := range items {
			keep := true
			switch status {
			case "paid":
				keep = r.Status == "paid"
			case "open":
				keep = r.Status != "paid"
			case "overdue":
				keep = r.Overdue
			}
			if keep {
				out.Items = append(out.Items, r)
			}
		}
		out.TotalAmount, out.TotalPaid, out.TotalOutstanding = money.Cents(amount).String(), money.Cents(paid).String(), money.Cents(owed).String()
		out.TotalOverdue, out.NoDueDate = money.Cents(late).String(), money.Cents(undated).String()
		return nil
	})
	return out, err
}

type SalePaymentInput struct {
	ID     *uuid.UUID `json:"id"`
	Amount string     `json:"amount" binding:"required"`
	Method string     `json:"method" binding:"required,oneof=cash mobile_money bank_transfer cheque advance"`
	// AdvanceID says which of the buyer's advances is applied, when the method is "advance": no money
	// comes in, what the cooperative holds for the buyer settles the sale. It is needed for that method
	// and for no other.
	AdvanceID *uuid.UUID `json:"advance_id"`
	// Reference is the transaction, cheque or slip number.
	Reference  string     `json:"reference" binding:"omitempty,max=60"`
	Note       string     `json:"note" binding:"omitempty,max=300"`
	ReceivedAt *time.Time `json:"received_at"`
}

// loadOne reads one sale of the organization as a receivable.
func loadOne(ctx context.Context, tx pgx.Tx, orgID, facility, id uuid.UUID) (Receivable, error) {
	var currency string
	if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, orgID).Scan(&currency); err != nil {
		return Receivable{}, err
	}
	items, _, err := loadReceivables(ctx, tx, orgID, currency, receivableQuery{facility: &facility, only: &id})
	if err != nil {
		return Receivable{}, err
	}
	if len(items) == 0 {
		return Receivable{}, httpx.Conflict("not_priced", "A sale can be paid for once it has been priced.")
	}
	return items[0], nil
}

// notBelowPaid refuses new prices that bring a sale under what the buyer has already paid for it: the
// difference would be money owed back to them that neither the sale nor the buyer's account shows. It is
// called inside the pricing transaction, after the new prices are written, so refusing undoes them.
func notBelowPaid(ctx context.Context, tx pgx.Tx, orgID, facility, id uuid.UUID) error {
	sale, err := loadOne(ctx, tx, orgID, facility, id)
	if err != nil {
		return err
	}
	if sale.paid > sale.cents {
		return httpx.Conflict("below_paid", "The buyer has already paid "+sale.Paid+" "+sale.Currency+", more than the "+sale.Amount+
			" these prices come to. Cancel a payment on the sale first, correct the price, then record what the sale now comes to and keep the rest as an advance from the buyer.")
	}
	return nil
}

// lockSale finds the sale, takes its lock so two payments cannot both fit, and checks the caller.
func lockSale(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID) (uuid.UUID, error) {
	var facility uuid.UUID
	var purpose, status string
	if err := tx.QueryRow(ctx, `SELECT facility_id, purpose, status FROM stock_out_requests WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).
		Scan(&facility, &purpose, &status); err != nil {
		return uuid.Nil, err
	}
	if err := need(p, "stock.payment.record", facility); err != nil {
		return uuid.Nil, err
	}
	if purpose != "sale" {
		return uuid.Nil, httpx.Conflict("not_a_sale", "Only a sale is paid for.")
	}
	if status != "approved" {
		return uuid.Nil, httpx.Conflict("not_approved", "A sale is paid for once it has been approved and the coffee has gone out.")
	}
	return facility, nil
}

// PaySale records money a buyer paid for a sale. It cannot be more than is still owed. Sending the
// same id again returns the sale as it then stands, without recording the payment twice.
func (s *Service) PaySale(ctx context.Context, p *authz.Principal, saleID uuid.UUID, in SalePaymentInput, m Meta) (Receivable, bool, error) {
	amount, err := money.ParseAmount(in.Amount)
	if err != nil {
		return Receivable{}, false, httpx.FieldErr("amount", err.Error())
	}
	if amount <= 0 {
		return Receivable{}, false, httpx.FieldErr("amount", "must be more than zero.")
	}
	switch {
	case in.Method == "advance" && in.AdvanceID == nil:
		return Receivable{}, false, httpx.FieldErr("advance_id", "choose which advance is being applied.")
	case in.Method != "advance" && in.AdvanceID != nil:
		return Receivable{}, false, httpx.FieldErr("advance_id", "is only for a payment made from an advance.")
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var out Receivable
	repeat := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		facility, err := lockSale(ctx, tx, p, saleID)
		if err != nil {
			return err
		}
		var existing uuid.UUID
		switch err := tx.QueryRow(ctx, `SELECT request_id FROM stock_sale_payments WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&existing); {
		case err == nil:
			if existing != saleID {
				return httpx.Conflict("id_in_use", "This payment id belongs to another sale.")
			}
			repeat = true
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if !repeat {
			sale, err := loadOne(ctx, tx, p.OrgID, facility, saleID)
			if err != nil {
				return err
			}
			if int64(amount) > sale.cents-sale.paid {
				return httpx.Conflict("overpaid", "This is more than is still owed on the sale ("+money.Cents(max(sale.cents-sale.paid, 0)).String()+").")
			}
			at := time.Now()
			if in.ReceivedAt != nil {
				at = *in.ReceivedAt
			}
			if at.After(time.Now().Add(5 * time.Minute)) {
				return httpx.FieldErr("received_at", "cannot be in the future.")
			}
			if in.AdvanceID != nil {
				// Taking from an advance: it is locked, so two sales cannot both spend the same money.
				if err := spendable(ctx, tx, p, *in.AdvanceID, amount); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO stock_sale_payments (id, organization_id, facility_id, request_id, amount, method, advance_id, reference, note, received_at, recorded_by)
				 VALUES ($1, $2, $3, $4, ($5::numeric / 100), $6, $7, $8, $9, $10, $11)`,
				id, p.OrgID, facility, saleID, int64(amount), in.Method, in.AdvanceID, db.NullString(strings.TrimSpace(in.Reference)), db.NullString(strings.TrimSpace(in.Note)), at, p.UserID); err != nil {
				return err
			}
			if err := postReceipt(ctx, tx, p, id, facility, amount, in.Method, at, sale.Buyer); err != nil {
				return err
			}
			if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.sale.payment", EntityType: "stock_out_request", EntityID: saleID,
				RequestID: m.RequestID, Data: map[string]any{"payment_id": id, "amount": amount.String(), "method": in.Method}}); err != nil {
				return err
			}
		}
		out, err = loadOne(ctx, tx, p.OrgID, facility, saleID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, false, httpx.ErrNotFound
	}
	return out, repeat, err
}

type VoidInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

// VoidPayment cancels a payment recorded by mistake. It stays on the sale, marked, and no longer counts.
func (s *Service) VoidPayment(ctx context.Context, p *authz.Principal, id uuid.UUID, in VoidInput, m Meta) (Receivable, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Receivable{}, httpx.FieldErr("reason", "say why the payment is cancelled.")
	}
	var out Receivable
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var saleID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT request_id FROM stock_sale_payments WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&saleID); err != nil {
			return err
		}
		facility, err := lockSale(ctx, tx, p, saleID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_sale_payments SET voided_at = now(), voided_by = $2, void_reason = $3 WHERE id = $1 AND voided_at IS NULL`, id, p.UserID, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Conflict("already_voided", "This payment has already been cancelled.")
		}
		if entry, ok, err := ledger.ActiveEntry(ctx, tx, p.OrgID, "stock_sale_payment", id); err != nil {
			return err
		} else if ok {
			if _, err := ledger.Reverse(ctx, tx, p.OrgID, entry, p.UserID, today(), reason); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.sale.payment.void", EntityType: "stock_out_request", EntityID: saleID,
			RequestID: m.RequestID, Data: map[string]any{"payment_id": id, "reason": reason}}); err != nil {
			return err
		}
		out, err = loadOne(ctx, tx, p.OrgID, facility, saleID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// --- The books ------------------------------------------------------------------------

func today() time.Time { return time.Now().UTC().Truncate(24 * time.Hour) }

// postSale records what a priced sale came to: the buyer owes it, and it is income. A later price
// correction reverses the old entry and posts the new amount, so the books show both.
func postSale(ctx context.Context, tx pgx.Tx, p *authz.Principal, id, facility uuid.UUID) error {
	var currency, buyer string
	if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&currency); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(destination_other, '') FROM stock_out_requests WHERE id = $1`, id).Scan(&buyer); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT round(kg * 1000)::bigint, round(unit_price * 100)::bigint FROM stock_out_request_lines WHERE request_id = $1 AND unit_price IS NOT NULL`, id)
	if err != nil {
		return err
	}
	var amount money.Cents
	for rows.Next() {
		var grams, price int64
		if err := rows.Scan(&grams, &price); err != nil {
			rows.Close()
			return err
		}
		amount += money.PerKg(money.Cents(price), money.Grams(grams), currency)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if old, ok, err := ledger.ActiveEntry(ctx, tx, p.OrgID, "stock_sale", id); err != nil {
		return err
	} else if ok {
		if _, err := ledger.Reverse(ctx, tx, p.OrgID, old, p.UserID, today(), "price corrected"); err != nil {
			return err
		}
	}
	if amount <= 0 {
		return nil
	}
	owed, err := ledger.Account(ctx, tx, p.OrgID, ledger.OwedByBuyers)
	if err != nil {
		return err
	}
	sales, err := ledger.Account(ctx, tx, p.OrgID, ledger.Sales)
	if err != nil {
		return err
	}
	_, err = ledger.Post(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: facility, Date: today(), Memo: strings.TrimSpace("Sale to " + buyer),
		SourceType: "stock_sale", SourceID: id, ActorID: p.UserID,
		Lines: []ledger.Line{{AccountID: owed, Debit: amount}, {AccountID: sales, Credit: amount}}})
	return err
}

// receiptAccount is where a buyer's money went: a cheque and a transfer both land in the bank.
func receiptAccount(method string) string {
	switch method {
	case "mobile_money":
		return ledger.MobileMoney
	case "bank_transfer", "cheque":
		return ledger.Bank
	default:
		return ledger.Cash
	}
}

// postReceipt records money a buyer paid: it comes into cash, bank or mobile money, and the buyer
// owes that much less.
func postReceipt(ctx context.Context, tx pgx.Tx, p *authz.Principal, payment, facility uuid.UUID, amount money.Cents, method string, at time.Time, buyer string) error {
	if method == "advance" {
		// No money comes in: what the cooperative holds for the buyer settles what they owe.
		_, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: facility, Date: at.UTC().Truncate(24 * time.Hour),
			Memo: strings.TrimSpace("Advance applied: " + buyer), SourceType: "stock_sale_payment", SourceID: payment, ActorID: p.UserID},
			ledger.BuyerAdvance, ledger.OwedByBuyers, amount)
		return err
	}
	into, err := ledger.Account(ctx, tx, p.OrgID, receiptAccount(method))
	if err != nil {
		return err
	}
	owed, err := ledger.Account(ctx, tx, p.OrgID, ledger.OwedByBuyers)
	if err != nil {
		return err
	}
	_, err = ledger.Post(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: facility, Date: at.UTC().Truncate(24 * time.Hour), Memo: strings.TrimSpace("Paid by " + buyer),
		SourceType: "stock_sale_payment", SourceID: payment, ActorID: p.UserID,
		Lines: []ledger.Line{{AccountID: into, Debit: amount}, {AccountID: owed, Credit: amount}}})
	return err
}

// setDueDate sets, changes or clears the date a sale is to be paid by, and audits what it replaced. An
// empty date clears it. A sale cannot fall due before it was made. It returns the date before and after.
func setDueDate(ctx context.Context, tx pgx.Tx, p *authz.Principal, sale uuid.UUID, raw *string, m Meta) (before, after *string, err error) {
	var made *string
	if err = tx.QueryRow(ctx, `SELECT to_char(payment_due_on, 'YYYY-MM-DD'), to_char(decided_at, 'YYYY-MM-DD') FROM stock_out_requests WHERE id = $1 AND organization_id = $2`,
		sale, p.OrgID).Scan(&before, &made); err != nil {
		return nil, nil, err
	}
	var value any
	if raw != nil && strings.TrimSpace(*raw) != "" {
		day, perr := time.Parse("2006-01-02", strings.TrimSpace(*raw))
		if perr != nil {
			return nil, nil, httpx.FieldErr("due_on", "must be a date such as 2026-12-31.")
		}
		if made != nil && day.Format("2006-01-02") < *made {
			return nil, nil, httpx.FieldErr("due_on", "cannot be before the sale was made ("+*made+").")
		}
		d := day.Format("2006-01-02")
		after, value = &d, d
	}
	if _, err = tx.Exec(ctx, `UPDATE stock_out_requests SET payment_due_on = $2::date WHERE id = $1`, sale, value); err != nil {
		return nil, nil, err
	}
	if (before == nil) != (after == nil) || (before != nil && after != nil && *before != *after) {
		err = audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.sale.due_date", EntityType: "stock_out_request", EntityID: sale,
			RequestID: m.RequestID, Data: map[string]any{"before": before, "after": after}})
	}
	return before, after, err
}

type TermsInput struct {
	// DueOn is the date the buyer is to have paid by; empty or null clears it.
	DueOn *string `json:"due_on"`
}

// SetPaymentTerms sets or changes the date a sale is to be paid by. The sales manager agrees it with the
// buyer when pricing, and the accountant, who collects, may change it, so either may.
func (s *Service) SetPaymentTerms(ctx context.Context, p *authz.Principal, saleID uuid.UUID, in TermsInput, m Meta) (Receivable, error) {
	var out Receivable
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility uuid.UUID
		var purpose, status string
		if err := tx.QueryRow(ctx, `SELECT facility_id, purpose, status FROM stock_out_requests WHERE id = $1 AND organization_id = $2 FOR UPDATE`, saleID, p.OrgID).
			Scan(&facility, &purpose, &status); err != nil {
			return err
		}
		if !p.Grants.HasAt("stock.price.set", facility) && !canRecordAdvances(p) {
			return httpx.Forbidden("permission_denied", "You do not have permission to agree when a buyer pays.")
		}
		if purpose != "sale" {
			return httpx.Conflict("not_a_sale", "Only a sale has a date to be paid by.")
		}
		if status != "approved" {
			return httpx.Conflict("not_approved", "A sale has a date to be paid by once it has been approved.")
		}
		if _, _, err := setDueDate(ctx, tx, p, saleID, in.DueOn, m); err != nil {
			return err
		}
		var err error
		out, err = loadOne(ctx, tx, p.OrgID, facility, saleID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}
