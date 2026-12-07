package stock

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// What each buyer owes, across every station.
//
// A sale carries the buyer's name as the storekeeper wrote it, so a buyer is taken to be everyone whose
// name is the same once capitals and the spaces round it are ignored. That is as far as it goes on
// purpose: two names that merely look alike are two buyers until somebody writes them the same, and the
// statement says exactly which sales it holds.

// BuyerSummary is one buyer's account: what was sold to them, what they have paid, and what is late.
type BuyerSummary struct {
	// ID is set for a buyer saved on the list (the one to edit or remove); null for a name that is only
	// written on sales or advances.
	ID      *uuid.UUID `json:"id"`
	Contact *string    `json:"contact"`
	Buyer   string     `json:"buyer"`
	// Sales are the priced sales to this buyer.
	Sales int    `json:"sales"`
	Sold  string `json:"sold"`
	Paid  string `json:"paid"`
	Owed  string `json:"owed"`
	// Overdue is what is owed on sales whose date has passed, in OverdueSales sales.
	Overdue      string `json:"overdue"`
	OverdueSales int    `json:"overdue_sales"`
	// NextDueOn is the earliest date by which something owed is to be paid.
	NextDueOn *string `json:"next_due_on"`
	// AdvancesHeld is what the buyer paid in advance that has not been applied to a sale or given back.
	AdvancesHeld string     `json:"advances_held"`
	LastSaleAt   *time.Time `json:"last_sale_at"`
	LastPaidAt   *time.Time `json:"last_paid_at"`
}

type StatementLine struct {
	Date string `json:"date"`
	// Kind is sale (what the buyer owes more), payment or advance_applied (what they owe less).
	Kind        string    `json:"kind"`
	Description string    `json:"description"`
	Reference   *string   `json:"reference"`
	SaleID      uuid.UUID `json:"sale_id"`
	Debit       string    `json:"debit"`
	Credit      string    `json:"credit"`
	// Balance is what the buyer owes after this line.
	Balance string `json:"balance"`
}

// BuyerStatement is everything between the cooperative and one buyer.
type BuyerStatement struct {
	Buyer        string          `json:"buyer"`
	Currency     string          `json:"currency"`
	Sold         string          `json:"sold"`
	Paid         string          `json:"paid"`
	Owed         string          `json:"owed"`
	Overdue      string          `json:"overdue"`
	AdvancesHeld string          `json:"advances_held"`
	Sales        []Receivable    `json:"sales"`
	Lines        []StatementLine `json:"lines"`
	Advances     []BuyerAdvance  `json:"advances"`
}

// everySale reads all the priced sales of the cooperative, and all its advances.
func everySale(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, buyerKey string) ([]Receivable, []BuyerAdvance, string, error) {
	var currency string
	if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, orgID).Scan(&currency); err != nil {
		return nil, nil, "", err
	}
	sales, _, err := loadReceivables(ctx, tx, orgID, currency, receivableQuery{
		from: time.Unix(0, 0), to: time.Now().AddDate(1, 0, 0), buyer: buyerKey, limit: 5000})
	if err != nil {
		return nil, nil, "", err
	}
	rows, err := tx.Query(ctx, `SELECT `+advanceColumns+advanceFrom+` WHERE a.organization_id = $1 ORDER BY a.received_at DESC, a.id DESC LIMIT 5000`, orgID)
	if err != nil {
		return nil, nil, "", err
	}
	var advances []BuyerAdvance
	for rows.Next() {
		a, err := scanAdvance(rows)
		if err != nil {
			rows.Close()
			return nil, nil, "", err
		}
		if buyerKey == "" || foldBuyer(a.Buyer) == buyerKey {
			advances = append(advances, a)
		}
	}
	rows.Close()
	return sales, advances, currency, rows.Err()
}

func cents(v string) int64 {
	c, _ := money.ParseAmount(strings.TrimPrefix(v, "-"))
	return int64(c)
}

// Buyers lists what each buyer owes, the most owed first. search matches part of a name.
func (s *Service) Buyers(ctx context.Context, p *authz.Principal, search string) ([]BuyerSummary, error) {
	if !canSeeAdvances(p) {
		return nil, httpx.Forbidden("permission_denied", "You do not have permission to see what buyers owe.")
	}
	out := []BuyerSummary{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		sales, advances, _, err := everySale(ctx, tx, p.OrgID, "")
		if err != nil {
			return err
		}
		type sum struct {
			BuyerSummary
			sold, paid, owed, late, held int64
		}
		by := map[string]*sum{}
		var order []string
		get := func(name string) *sum {
			k := foldBuyer(name)
			if by[k] == nil {
				by[k] = &sum{BuyerSummary: BuyerSummary{Buyer: strings.TrimSpace(name)}}
				order = append(order, k)
			}
			return by[k]
		}
		for _, r := range sales { // newest first, so the first spelling met is the latest
			b := get(r.Buyer)
			b.Sales++
			b.sold, b.paid = b.sold+r.cents, b.paid+r.paid
			due := max(r.cents-r.paid, 0)
			b.owed += due
			if r.Overdue {
				b.late += due
				b.OverdueSales++
			}
			if due > 0 && r.DueOn != nil && (b.NextDueOn == nil || *r.DueOn < *b.NextDueOn) {
				d := *r.DueOn
				b.NextDueOn = &d
			}
			if b.LastSaleAt == nil || r.At.After(*b.LastSaleAt) {
				t := r.At
				b.LastSaleAt = &t
			}
			if r.LastPaidAt != nil && (b.LastPaidAt == nil || r.LastPaidAt.After(*b.LastPaidAt)) {
				t := *r.LastPaidAt
				b.LastPaidAt = &t
			}
		}
		for _, a := range advances {
			if a.Status == "open" {
				get(a.Buyer).held += cents(a.Balance)
			}
		}
		// A buyer saved with no sale and no advance yet is on the list too, owing nothing.
		saved, err := tx.Query(ctx, `SELECT id, name, contact FROM buyers WHERE organization_id = $1`, p.OrgID)
		if err != nil {
			return err
		}
		for saved.Next() {
			var id uuid.UUID
			var name string
			var contact *string
			if err := saved.Scan(&id, &name, &contact); err != nil {
				saved.Close()
				return err
			}
			b := get(name)
			b.ID, b.Contact = &id, contact
		}
		saved.Close()
		if err := saved.Err(); err != nil {
			return err
		}
		needle := foldBuyer(search)
		for _, k := range order {
			b := by[k]
			if needle != "" && !strings.Contains(k, needle) {
				continue
			}
			b.Sold, b.Paid, b.Owed = money.Cents(b.sold).String(), money.Cents(b.paid).String(), money.Cents(b.owed).String()
			b.Overdue, b.AdvancesHeld = money.Cents(b.late).String(), money.Cents(b.held).String()
			out = append(out, b.BuyerSummary)
		}
		sort.SliceStable(out, func(i, j int) bool {
			if a, b := cents(out[i].Owed), cents(out[j].Owed); a != b {
				return a > b
			}
			if a, b := cents(out[i].AdvancesHeld), cents(out[j].AdvancesHeld); a != b {
				return a > b
			}
			return strings.ToLower(out[i].Buyer) < strings.ToLower(out[j].Buyer)
		})
		return nil
	})
	return out, err
}

// Statement is one buyer's account in full: every sale as what they owe more, every payment, and every
// advance applied to a sale as what they owe less, in date order with what they owe after each, then the
// sales with their dates, and the advances held for them.
func (s *Service) Statement(ctx context.Context, p *authz.Principal, buyer string) (BuyerStatement, error) {
	if !canSeeAdvances(p) {
		return BuyerStatement{}, httpx.Forbidden("permission_denied", "You do not have permission to see what buyers owe.")
	}
	key := foldBuyer(buyer)
	if key == "" {
		return BuyerStatement{}, httpx.FieldErr("buyer", "is required.")
	}
	var out BuyerStatement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		sales, advances, currency, err := everySale(ctx, tx, p.OrgID, key)
		if err != nil {
			return err
		}
		out = BuyerStatement{Buyer: strings.TrimSpace(buyer), Currency: currency, Sales: sales, Lines: []StatementLine{}, Advances: advances}
		switch {
		case len(sales) > 0:
			out.Buyer = sales[0].Buyer
		case len(advances) > 0:
			out.Buyer = advances[0].Buyer
		default:
			// Nothing sold or paid yet: still a buyer if they were saved on the list, with an empty account.
			err := tx.QueryRow(ctx, `SELECT name FROM buyers WHERE organization_id = $1 AND name_key = $2`, p.OrgID, key).Scan(&out.Buyer)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		if out.Sales == nil {
			out.Sales = []Receivable{}
		}
		if out.Advances == nil {
			out.Advances = []BuyerAdvance{}
		}
		type line struct {
			StatementLine
			at    time.Time
			order int
			d, c  int64
		}
		var lines []line
		var sold, paid, owed, late, held int64
		for _, r := range sales {
			sold, paid = sold+r.cents, paid+r.paid
			due := max(r.cents-r.paid, 0)
			owed += due
			if r.Overdue {
				late += due
			}
			ref := r.Reference
			lines = append(lines, line{StatementLine: StatementLine{Date: r.At.UTC().Format("2006-01-02"), Kind: "sale", Description: "Sale of " + r.TotalKg + " kg",
				Reference: ref, SaleID: r.ID}, at: r.At, order: 0, d: r.cents})
			for _, pay := range r.Payments {
				if pay.VoidedAt != nil {
					continue
				}
				kind, what := "payment", map[string]string{"cash": "Paid in cash", "mobile_money": "Paid by mobile money", "bank_transfer": "Paid by bank transfer", "cheque": "Paid by cheque"}[pay.Method]
				if pay.Method == "advance" {
					kind, what = "advance_applied", "Advance applied"
				}
				lines = append(lines, line{StatementLine: StatementLine{Date: pay.ReceivedAt.UTC().Format("2006-01-02"), Kind: kind, Description: what,
					Reference: pay.Reference, SaleID: r.ID}, at: pay.ReceivedAt, order: 1, c: cents(pay.Amount)})
			}
		}
		for _, a := range advances {
			if a.Status == "open" {
				held += cents(a.Balance)
			}
		}
		sort.SliceStable(lines, func(i, j int) bool {
			if lines[i].Date != lines[j].Date {
				return lines[i].Date < lines[j].Date
			}
			if lines[i].order != lines[j].order {
				return lines[i].order < lines[j].order
			}
			return lines[i].at.Before(lines[j].at)
		})
		var running int64
		for _, l := range lines {
			running += l.d - l.c
			l.Debit, l.Credit, l.Balance = money.Cents(l.d).String(), money.Cents(l.c).String(), money.Cents(running).String()
			out.Lines = append(out.Lines, l.StatementLine)
		}
		out.Sold, out.Paid, out.Owed = money.Cents(sold).String(), money.Cents(paid).String(), money.Cents(owed).String()
		out.Overdue, out.AdvancesHeld = money.Cents(late).String(), money.Cents(held).String()
		return nil
	})
	return out, err
}

// StationBuyer is a buyer a station can choose, with how to reach them.
type StationBuyer struct {
	Name    string  `json:"name"`
	Contact *string `json:"contact"`
}

// rememberBuyer saves a buyer the first time they are typed, and keeps the latest contact given. A
// name that is already there (whatever its capitals and spaces) is left as first written.
func rememberBuyer(ctx context.Context, tx pgx.Tx, orgID, userID uuid.UUID, name, contact string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO buyers (id, organization_id, name, name_key, contact, created_by)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (organization_id, name_key) DO UPDATE SET contact = COALESCE(EXCLUDED.contact, buyers.contact)`,
		uuid.New(), orgID, name, foldBuyer(name), db.NullString(strings.TrimSpace(contact)), userID)
	return err
}

// StationBuyers lists the buyers coffee is sold to, by name, with the latest contact given. It is for
// whoever records a sale (stock.read at the station), so it holds names and contacts only: what a
// buyer owes stays with the people who may see it (see Buyers).
func (s *Service) StationBuyers(ctx context.Context, p *authz.Principal, facility uuid.UUID) ([]StationBuyer, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return nil, err
	}
	out := []StationBuyer{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT name, contact FROM buyers WHERE organization_id = $1 ORDER BY lower(name) LIMIT 2000`, p.OrgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b StationBuyer
			if err := rows.Scan(&b.Name, &b.Contact); err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

// BuyerInput is a buyer saved on their own, before there is any sale to them.
type BuyerInput struct {
	FacilityID uuid.UUID `json:"facility_id" binding:"required"`
	Name       string    `json:"name" binding:"required,max=120"`
	Contact    string    `json:"contact" binding:"omitempty,max=120"`
}

// SaveBuyer adds a buyer to the list, or updates the contact of one already there. Whoever may record
// a sale at the station may do it.
func (s *Service) SaveBuyer(ctx context.Context, p *authz.Principal, in BuyerInput) (StationBuyer, error) {
	if err := need(p, "stock.move", in.FacilityID); err != nil {
		return StationBuyer{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return StationBuyer{}, httpx.FieldErr("name", "name the buyer.")
	}
	var out StationBuyer
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, in.FacilityID, false); err != nil {
			return err
		}
		if err := rememberBuyer(ctx, tx, p.OrgID, p.UserID, name, in.Contact); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT name, contact FROM buyers WHERE organization_id = $1 AND name_key = $2`, p.OrgID, foldBuyer(name)).Scan(&out.Name, &out.Contact)
	})
	return out, err
}

// SavedBuyer is a buyer on the list, as the buyers screen edits it.
type SavedBuyer struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Contact *string   `json:"contact"`
}

// buyerUsed says whether anything was sold to, or paid in advance by, a buyer under this name.
func buyerUsed(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, key string) (bool, error) {
	var used bool
	err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM stock_out_requests WHERE organization_id = $1 AND purpose = 'sale' AND lower(btrim(COALESCE(destination_other, ''))) = $2)
		     OR EXISTS (SELECT 1 FROM buyer_advances WHERE organization_id = $1 AND lower(btrim(buyer)) = $2)`, orgID, key).Scan(&used)
	return used, err
}

// AddBuyer saves a buyer on the list with no sale to them yet, or updates the contact of one already
// there. The same people who record a buyer's payments may do it.
func (s *Service) AddBuyer(ctx context.Context, p *authz.Principal, name, contact string) (SavedBuyer, error) {
	if !canRecordAdvances(p) {
		return SavedBuyer{}, httpx.Forbidden("permission_denied", "You do not have permission to add buyers.")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return SavedBuyer{}, httpx.FieldErr("name", "name the buyer.")
	}
	var out SavedBuyer
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := rememberBuyer(ctx, tx, p.OrgID, p.UserID, name, contact); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id, name, contact FROM buyers WHERE organization_id = $1 AND name_key = $2`, p.OrgID, foldBuyer(name)).Scan(&out.ID, &out.Name, &out.Contact)
	})
	return out, err
}

// BuyerChange is what may be changed on a saved buyer. Left out, a field is not touched; an empty
// contact clears it.
type BuyerChange struct {
	Name    *string `json:"name" binding:"omitempty,max=120"`
	Contact *string `json:"contact" binding:"omitempty,max=120"`
}

// ChangeBuyer renames a saved buyer or changes how to reach them. A buyer with sales or advances
// under their name keeps it: the sales carry the name as written, so renaming would split what the
// buyer owes in two.
func (s *Service) ChangeBuyer(ctx context.Context, p *authz.Principal, id uuid.UUID, in BuyerChange) (SavedBuyer, error) {
	if !canRecordAdvances(p) {
		return SavedBuyer{}, httpx.Forbidden("permission_denied", "You do not have permission to change buyers.")
	}
	var out SavedBuyer
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var key string
		if err := tx.QueryRow(ctx, `SELECT name_key FROM buyers WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("not_found", "No such buyer.")
			}
			return err
		}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" {
				return httpx.FieldErr("name", "name the buyer.")
			}
			if newKey := foldBuyer(name); newKey != key {
				if used, err := buyerUsed(ctx, tx, p.OrgID, key); err != nil {
					return err
				} else if used {
					return httpx.Conflict("buyer_has_history", "Coffee has been sold to this buyer or they paid in advance under this name, so it cannot be changed. Change the contact instead.")
				}
				var taken bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM buyers WHERE organization_id = $1 AND name_key = $2)`, p.OrgID, newKey).Scan(&taken); err != nil {
					return err
				}
				if taken {
					return httpx.Conflict("buyer_exists", "A buyer with that name is already on the list.")
				}
				key = newKey
			}
			if _, err := tx.Exec(ctx, `UPDATE buyers SET name = $3, name_key = $4 WHERE id = $1 AND organization_id = $2`, id, p.OrgID, name, key); err != nil {
				return err
			}
		}
		if in.Contact != nil {
			if _, err := tx.Exec(ctx, `UPDATE buyers SET contact = $3 WHERE id = $1 AND organization_id = $2`, id, p.OrgID, db.NullString(strings.TrimSpace(*in.Contact))); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `SELECT id, name, contact FROM buyers WHERE id = $1`, id).Scan(&out.ID, &out.Name, &out.Contact)
	})
	return out, err
}

// RemoveBuyer takes a saved buyer off the list. One with sales or advances under their name stays:
// their account would lose its owner.
func (s *Service) RemoveBuyer(ctx context.Context, p *authz.Principal, id uuid.UUID) error {
	if !canRecordAdvances(p) {
		return httpx.Forbidden("permission_denied", "You do not have permission to remove buyers.")
	}
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var key string
		if err := tx.QueryRow(ctx, `SELECT name_key FROM buyers WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("not_found", "No such buyer.")
			}
			return err
		}
		if used, err := buyerUsed(ctx, tx, p.OrgID, key); err != nil {
			return err
		} else if used {
			return httpx.Conflict("buyer_has_history", "Coffee has been sold to this buyer or they paid in advance, so they stay on the list.")
		}
		_, err := tx.Exec(ctx, `DELETE FROM buyers WHERE id = $1 AND organization_id = $2`, id, p.OrgID)
		return err
	})
}
