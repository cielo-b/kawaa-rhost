package stock

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/money"
)

// BuyerLine is one buyer in the buyer book.
type BuyerLine struct {
	// Buyer is empty on the totals, and where the reader may not see names.
	Buyer string `json:"buyer"`
	// Kg, Sold and Paid are of the sales approved in the dates; Paid is what has come in against them.
	Kg   string `json:"kg"`
	Sold string `json:"sold"`
	Paid string `json:"paid"`
	// Owed, Overdue and AdvancesHeld are as things stand today, whatever the dates.
	Owed         string `json:"owed"`
	Overdue      string `json:"overdue"`
	AdvancesHeld string `json:"advances_held"`
}

// BuyerBook is what was sold to each buyer and what each still owes.
type BuyerBook struct {
	Total        BuyerLine   `json:"total"`
	Buyers       int         `json:"buyers"`
	OverdueSales int         `json:"overdue_sales"`
	Items        []BuyerLine `json:"items"`
}

// ReadBuyerBook adds up the priced sales of the cooperative by buyer, the most owed first. from and to
// bound the sales counted as activity; to is exclusive. The caller checks who may read it.
func ReadBuyerBook(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, from, to time.Time) (BuyerBook, error) {
	sales, advances, _, err := everySale(ctx, tx, orgID, "")
	if err != nil {
		return BuyerBook{}, err
	}
	type sum struct {
		name                                string
		grams, sold, paid, owed, late, held int64
	}
	by := map[string]*sum{}
	var order []string
	get := func(name string) *sum {
		k := foldBuyer(name)
		if by[k] == nil {
			by[k] = &sum{name: name}
			order = append(order, k)
		}
		return by[k]
	}
	book := BuyerBook{Items: []BuyerLine{}}
	var total sum
	for _, r := range sales {
		inDates := !r.At.Before(from) && r.At.Before(to)
		due := max(r.cents-r.paid, 0)
		if !inDates && due == 0 {
			continue
		}
		b := get(r.Buyer)
		if inDates {
			g, err := money.ParseWeight(r.TotalKg)
			if err != nil {
				return book, err
			}
			b.grams, b.sold, b.paid = b.grams+int64(g), b.sold+r.cents, b.paid+r.paid
		}
		b.owed += due
		if r.Overdue {
			b.late += due
			book.OverdueSales++
		}
	}
	for _, a := range advances {
		if a.Status == "open" {
			get(a.Buyer).held += cents(a.Balance)
		}
	}
	line := func(s sum) BuyerLine {
		return BuyerLine{Buyer: s.name, Kg: money.Grams(s.grams).String(), Sold: money.Cents(s.sold).String(),
			Paid: money.Cents(s.paid).String(), Owed: money.Cents(s.owed).String(),
			Overdue: money.Cents(s.late).String(), AdvancesHeld: money.Cents(s.held).String()}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := by[order[i]], by[order[j]]
		if a.owed != b.owed {
			return a.owed > b.owed
		}
		return a.sold > b.sold
	})
	for _, k := range order {
		b := *by[k]
		total.grams, total.sold, total.paid = total.grams+b.grams, total.sold+b.sold, total.paid+b.paid
		total.owed, total.late, total.held = total.owed+b.owed, total.late+b.late, total.held+b.held
		book.Items = append(book.Items, line(b))
	}
	book.Total, book.Buyers = line(total), len(order)
	return book, nil
}
