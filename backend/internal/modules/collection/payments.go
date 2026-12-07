package collection

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/agentcash"
	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// Farmer cash payments: the agent took the coffee without paying (a paid_now
// delivery, no cash at the scale) and pays the farmer in cash later, in full
// or in part. A payment goes to the listed deliveries oldest first, never more
// than what is still owed on each (its server total minus earlier payments).

type PayFarmerInput struct {
	// ID is the client transaction id; sending it again returns the stored payment.
	ID          *uuid.UUID  `json:"id"`
	FacilityID  *uuid.UUID  `json:"facility_id" binding:"required"`
	DeliveryIDs []uuid.UUID `json:"delivery_ids" binding:"required,min=1,max=100"`
	CashSource  string      `json:"cash_source" binding:"required,oneof=cooperative_float agent_own"`
	// Amount paid now. Empty pays everything still owed on the listed deliveries.
	Amount       string     `json:"amount" binding:"max=20"`
	DeviceAmount string     `json:"device_amount" binding:"max=20"`
	PaidAt       *time.Time `json:"paid_at"`
}

type FarmerCashPaymentItem struct {
	DeliveryID    uuid.UUID `json:"delivery_id"`
	ReceiptNumber string    `json:"receipt_number"`
	Amount        string    `json:"amount"`
}

type FarmerCashPayment struct {
	ID         uuid.UUID               `json:"id"`
	FarmerID   uuid.UUID               `json:"farmer_id"`
	FacilityID uuid.UUID               `json:"facility_id"`
	CashSource string                  `json:"cash_source"`
	Currency   string                  `json:"currency"`
	Amount     string                  `json:"amount"`
	PaidAt     time.Time               `json:"paid_at"`
	Items      []FarmerCashPaymentItem `json:"items"`
}

// owedDelivery is a delivery a payment can go to, with what is still owed on it.
type owedDelivery struct {
	id         uuid.UUID
	recordedAt time.Time
	receipt    string
	owed       money.Cents
}

// PayFarmer records cash paid to a farmer for earlier deliveries that are not fully paid.
// created=false means the payment id already existed (a retry).
func (s *Service) PayFarmer(ctx context.Context, p *authz.Principal, in PayFarmerInput, src Source, m Meta) (*FarmerCashPayment, bool, error) {
	if in.ID == nil {
		return nil, false, httpx.FieldErr("id", "is required")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.DeliveryIDs {
		if seen[id] {
			return nil, false, httpx.FieldErr("delivery_ids", "must not repeat a delivery")
		}
		seen[id] = true
	}
	if !p.Grants.HasAt("collection.create", *in.FacilityID) {
		return nil, false, httpx.Forbidden("not_assigned_to_site", "You are not allowed to pay farmers at this site.")
	}

	var out *FarmerCashPayment
	created := false
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		existing, err := loadPayment(ctx, tx, p.OrgID, *in.ID)
		if err == nil {
			out = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		var farmerID uuid.UUID
		var currency string
		var stillOwed money.Cents
		deliveries := make([]owedDelivery, 0, len(in.DeliveryIDs))
		sessions := map[uuid.UUID]bool{} // the seasons whose books count this payment
		for i, id := range in.DeliveryIDs {
			var dFarmer, dFacility uuid.UUID
			var terms, status, dCurrency, totalText, paidText, receipt string
			var cashAtDelivery bool
			var recordedAt time.Time
			var dSession uuid.UUID
			// Locking the delivery serializes payments for it, so its parts never add up to more than its total.
			err := tx.QueryRow(ctx,
				`SELECT d.session_id, d.farmer_id, d.facility_id, d.payment_terms, d.cash_paid_at_delivery, d.status, d.currency,
				        d.total_amount::text, d.receipt_number, d.device_recorded_at,
				        (SELECT (COALESCE((SELECT sum(i.amount) FROM farmer_cash_payment_items i WHERE i.delivery_id = d.id), 0)
				          + COALESCE((SELECT sum(i.amount) FROM farmer_payment_items i WHERE i.delivery_id = d.id), 0))::text)
				   FROM deliveries d
				  WHERE d.id = $1 AND d.organization_id = $2
				    FOR UPDATE`, id, p.OrgID).
				Scan(&dSession, &dFarmer, &dFacility, &terms, &cashAtDelivery, &status, &dCurrency, &totalText, &receipt, &recordedAt, &paidText)
			details := map[string]any{"delivery_id": id}
			if errors.Is(err, pgx.ErrNoRows) {
				return &httpx.Error{Status: 422, Code: "delivery_not_found", Detail: "The delivery does not exist (was it rejected?).", Details: details}
			}
			if err != nil {
				return err
			}
			details["receipt_number"] = receipt
			switch {
			case !p.Grants.HasAt("collection.create", dFacility):
				return httpx.Forbidden("not_assigned_to_site", "You are not allowed to pay for deliveries at this site.")
			case i == 0:
				farmerID, currency = dFarmer, dCurrency
			case dFarmer != farmerID:
				return &httpx.Error{Status: 422, Code: "mixed_farmers", Detail: "A payment can only cover one farmer's deliveries.", Details: details}
			case dCurrency != currency:
				return &httpx.Error{Status: 422, Code: "mixed_currencies", Detail: "A payment can only cover deliveries in one currency.", Details: details}
			}
			total, _ := money.ParseAmount(totalText)
			paid, _ := money.ParseAmount(paidText)
			if cashAtDelivery || paid >= total {
				return &httpx.Error{Status: 409, Code: "already_paid", Detail: "Delivery " + receipt + " is already paid.", Details: details}
			}
			if terms != "paid_now" {
				return &httpx.Error{Status: 422, Code: "deferred_delivery", Detail: "Delivery " + receipt + " is deferred: the cooperative pays it on its due date.", Details: details}
			}
			if status == "reversed" || status == "voided" {
				return &httpx.Error{Status: 422, Code: "delivery_cancelled", Detail: "Delivery " + receipt + " was cancelled and must not be paid.", Details: details}
			}
			sessions[dSession] = true
			deliveries = append(deliveries, owedDelivery{id: id, recordedAt: recordedAt, receipt: receipt, owed: total - paid})
			stillOwed += total - paid
		}

		// How much is paid now: everything still owed, or the part the agent gave.
		amount := stillOwed
		if strings.TrimSpace(in.Amount) != "" {
			a, err := money.ParseAmount(in.Amount)
			if err != nil {
				return httpx.FieldErr("amount", err.Error())
			}
			if a <= 0 || money.Round(a, currency) != a {
				return httpx.FieldErr("amount", "must be more than zero, in whole "+currency)
			}
			if a > stillOwed {
				return &httpx.Error{Status: 422, Code: "amount_too_high", Detail: "The amount is more than what is still owed on these deliveries.",
					Details: map[string]any{"still_owed": stillOwed.String()}}
			}
			amount = a
		}
		parts := allocate(deliveries, amount)

		var deviceAmount *string
		if strings.TrimSpace(in.DeviceAmount) != "" {
			da, err := money.ParseAmount(in.DeviceAmount)
			if err != nil {
				return httpx.FieldErr("device_amount", err.Error())
			}
			v := da.String()
			deviceAmount = &v
		}
		if in.CashSource == agentcash.CooperativeFloat {
			for session := range sessions {
				if err := agentcash.RequireFloat(ctx, tx, p.OrgID, p.MemberID, session, currency, amount); err != nil {
					return err
				}
			}
		}
		paidAt := time.Now()
		if in.PaidAt != nil {
			paidAt = *in.PaidAt
		}
		var deviceID *uuid.UUID
		if src.Device != nil {
			deviceID = &src.Device.ID
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO farmer_cash_payments (id, organization_id, farmer_id, facility_id, paid_by_member_id, device_id,
			   cash_source, currency, amount, device_amount, paid_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11)`,
			*in.ID, p.OrgID, farmerID, *in.FacilityID, p.MemberID, deviceID, in.CashSource, currency, amount.String(), deviceAmount, paidAt); err != nil {
			return err
		}
		for i, d := range deliveries {
			if parts[i] == 0 {
				continue // the money ran out before this delivery
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO farmer_cash_payment_items (payment_id, organization_id, delivery_id, amount) VALUES ($1, $2, $3, $4::numeric)`,
				*in.ID, p.OrgID, d.id, parts[i].String()); err != nil {
				return err
			}
		}
		if err := postFarmerPayment(ctx, tx, p, *in.ID, *in.FacilityID, amount, in.CashSource, paidAt); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_payment.create",
			EntityType: "farmer_cash_payment", EntityID: *in.ID, RequestID: m.RequestID,
			Data: map[string]any{"farmer_id": farmerID, "amount": amount.Format(currency), "still_owed_before": stillOwed.Format(currency),
				"deliveries": len(in.DeliveryIDs), "cash_source": in.CashSource, "device_id": deviceID}}); err != nil {
			return err
		}
		out, err = loadPayment(ctx, tx, p.OrgID, *in.ID)
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// allocate spreads amount over the deliveries, oldest first, each up to what is
// still owed on it. It sorts deliveries in place; parts[i] belongs to deliveries[i].
func allocate(deliveries []owedDelivery, amount money.Cents) []money.Cents {
	sort.SliceStable(deliveries, func(a, b int) bool {
		if !deliveries[a].recordedAt.Equal(deliveries[b].recordedAt) {
			return deliveries[a].recordedAt.Before(deliveries[b].recordedAt)
		}
		return deliveries[a].receipt < deliveries[b].receipt
	})
	parts := make([]money.Cents, len(deliveries))
	left := amount
	for i, d := range deliveries {
		parts[i] = min(left, d.owed)
		left -= parts[i]
	}
	return parts
}

func loadPayment(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*FarmerCashPayment, error) {
	var out FarmerCashPayment
	if err := tx.QueryRow(ctx,
		`SELECT id, farmer_id, facility_id, cash_source, currency, amount::text, paid_at
		   FROM farmer_cash_payments WHERE id = $1 AND organization_id = $2`, id, orgID).
		Scan(&out.ID, &out.FarmerID, &out.FacilityID, &out.CashSource, &out.Currency, &out.Amount, &out.PaidAt); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx,
		`SELECT i.delivery_id, d.receipt_number, i.amount::text
		   FROM farmer_cash_payment_items i JOIN deliveries d ON d.id = i.delivery_id
		  WHERE i.payment_id = $1 ORDER BY d.device_recorded_at, d.receipt_number`, id)
	if err != nil {
		return nil, err
	}
	out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (FarmerCashPaymentItem, error) {
		var it FarmerCashPaymentItem
		err := r.Scan(&it.DeliveryID, &it.ReceiptNumber, &it.Amount)
		return it, err
	})
	return &out, err
}
