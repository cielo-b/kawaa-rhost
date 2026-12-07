package collection

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// A phone's receipts, the farmers its agent still owes and each farmer's history
// come from the deliveries stored on it, and those go when somebody else logs in
// or the app is reinstalled. The debts do not go with them, so an agent's phone
// can ask for their own deliveries back, with every payment made on them.

type HistoryPayment struct {
	ID         uuid.UUID `json:"id"`
	Amount     string    `json:"amount"` // the part of the payment that went to this delivery
	CashSource string    `json:"cash_source"`
	PaidAt     time.Time `json:"paid_at"`
}

type HistoryDelivery struct {
	Delivery
	Payments []HistoryPayment `json:"payments"`
}

// History is the caller's own deliveries that still matter: those of seasons
// being bought in, and from any season those the farmer is still owed for.
// Reversed and voided ones are left out: nobody is owed for them.
func (s *Service) History(ctx context.Context, p *authz.Principal, page httpx.Page) (httpx.List[HistoryDelivery], error) {
	var items []HistoryDelivery
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, deliverySelect+`
		  WHERE d.organization_id = $1 AND d.recorded_by_member_id = $2
		    AND d.status NOT IN ('reversed', 'voided')
		    AND (EXISTS (SELECT 1 FROM coffee_sessions cs
		                  WHERE cs.id = d.session_id AND cs.status IN ('open', 'closing_pending'))
		         OR (d.payment_terms = 'paid_now' AND NOT d.cash_paid_at_delivery
		             AND d.total_amount > (SELECT COALESCE(sum(i.amount), 0) FROM farmer_cash_payment_items i
		                                    WHERE i.delivery_id = d.id AND i.organization_id = d.organization_id)))
		    AND ($3::uuid IS NULL OR d.id < $3)
		  ORDER BY d.id DESC LIMIT $4`, p.OrgID, p.MemberID, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		deliveries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Delivery, error) { return scanDelivery(r) })
		if err != nil {
			return err
		}
		if err := attachLines(ctx, tx, deliveries); err != nil {
			return err
		}
		items = make([]HistoryDelivery, len(deliveries))
		at := map[uuid.UUID]int{}
		ids := make([]uuid.UUID, len(deliveries))
		for i, d := range deliveries {
			items[i] = HistoryDelivery{Delivery: d, Payments: []HistoryPayment{}}
			at[d.ID], ids[i] = i, d.ID
		}
		// Whoever paid them: what another phone paid is no longer owed.
		paid, err := tx.Query(ctx,
			`SELECT i.delivery_id, pay.id, i.amount::text, pay.cash_source, pay.paid_at
			   FROM farmer_cash_payment_items i
			   JOIN farmer_cash_payments pay ON pay.id = i.payment_id AND pay.organization_id = i.organization_id
			  WHERE i.organization_id = $1 AND i.delivery_id = ANY ($2::uuid[])
			  ORDER BY pay.paid_at, pay.id`, p.OrgID, db.UUIDStrings(ids))
		if err != nil {
			return err
		}
		defer paid.Close()
		for paid.Next() {
			var delivery uuid.UUID
			var v HistoryPayment
			if err := paid.Scan(&delivery, &v.ID, &v.Amount, &v.CashSource, &v.PaidAt); err != nil {
				return err
			}
			items[at[delivery]].Payments = append(items[at[delivery]].Payments, v)
		}
		return paid.Err()
	})
	return httpx.NewList(items, page.Limit, func(d HistoryDelivery) uuid.UUID { return d.ID }), err
}
