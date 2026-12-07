package stock

import (
	"context"
	"errors"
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

// Advances from buyers: money a buyer pays before there is a priced sale to put it against.
//
// Until a sale exists the cooperative owes the buyer either the coffee or the money back, so an advance
// is a debt ("Advances from buyers"), not income. When a sale is priced it is applied to it, as a payment
// with method "advance" (see PaySale), which moves the money from that debt to what the buyer owes. What
// is left can be refunded. An advance is cancelled with a reason only while nothing has been taken from
// it; nothing is ever edited or deleted.

func canRecordAdvances(p *authz.Principal) bool { return p.Grants.HasOrgWide("stock.payment.record") }
func canSeeAdvances(p *authz.Principal) bool {
	return canRecordAdvances(p) || p.Grants.HasOrgWide("ledger.view")
}

type AdvanceUse struct {
	PaymentID uuid.UUID `json:"payment_id"`
	SaleID    uuid.UUID `json:"sale_id"`
	Buyer     string    `json:"buyer"`
	Amount    string    `json:"amount"`
	At        time.Time `json:"at"`
}

type AdvanceRefund struct {
	ID         uuid.UUID `json:"id"`
	Amount     string    `json:"amount"`
	Method     string    `json:"method"`
	Reference  *string   `json:"reference"`
	Reason     string    `json:"reason"`
	RefundedAt time.Time `json:"refunded_at"`
	RecordedBy *string   `json:"recorded_by"`
}

type BuyerAdvance struct {
	ID         uuid.UUID `json:"id"`
	Buyer      string    `json:"buyer"`
	Amount     string    `json:"amount"`
	Currency   string    `json:"currency"`
	Method     string    `json:"method"`
	Reference  *string   `json:"reference"`
	Note       *string   `json:"note"`
	ReceivedAt time.Time `json:"received_at"`
	RecordedBy *string   `json:"recorded_by"`
	// Applied is what has been taken from it for sales, Refunded what was given back, and Balance what
	// is still held for the buyer.
	Applied  string `json:"applied"`
	Refunded string `json:"refunded"`
	Balance  string `json:"balance"`
	// Status is open (something is still held), used (nothing is left) or cancelled.
	Status     string          `json:"status"`
	VoidedAt   *time.Time      `json:"voided_at"`
	VoidedBy   *string         `json:"voided_by"`
	VoidReason *string         `json:"void_reason"`
	Uses       []AdvanceUse    `json:"uses"`
	Refunds    []AdvanceRefund `json:"refunds"`
}

const advanceColumns = `a.id, a.buyer, a.amount::text, o.default_currency, a.method, a.reference, a.note, a.received_at, ru.full_name,
	COALESCE((SELECT sum(round(p.amount * 100)) FROM stock_sale_payments p WHERE p.advance_id = a.id AND p.voided_at IS NULL), 0)::bigint,
	COALESCE((SELECT sum(round(r.amount * 100)) FROM buyer_advance_refunds r WHERE r.advance_id = a.id), 0)::bigint,
	round(a.amount * 100)::bigint, a.voided_at, vu.full_name, a.void_reason`
const advanceFrom = ` FROM buyer_advances a JOIN organizations o ON o.id = a.organization_id
	LEFT JOIN users ru ON ru.id = a.recorded_by LEFT JOIN users vu ON vu.id = a.voided_by`

func scanAdvance(row pgx.Row) (BuyerAdvance, error) {
	var a BuyerAdvance
	var applied, refunded, total int64
	if err := row.Scan(&a.ID, &a.Buyer, &a.Amount, &a.Currency, &a.Method, &a.Reference, &a.Note, &a.ReceivedAt, &a.RecordedBy,
		&applied, &refunded, &total, &a.VoidedAt, &a.VoidedBy, &a.VoidReason); err != nil {
		return a, err
	}
	left := total - applied - refunded
	a.Applied, a.Refunded, a.Balance = money.Cents(applied).String(), money.Cents(refunded).String(), money.Cents(left).String()
	switch {
	case a.VoidedAt != nil:
		a.Status, a.Balance = "cancelled", "0.00"
	case left <= 0:
		a.Status = "used"
	default:
		a.Status = "open"
	}
	a.Uses, a.Refunds = []AdvanceUse{}, []AdvanceRefund{}
	return a, nil
}

// attachDetails adds where each advance was used and what was refunded.
func attachDetails(ctx context.Context, tx pgx.Tx, advances []BuyerAdvance) error {
	if len(advances) == 0 {
		return nil
	}
	at := map[uuid.UUID]int{}
	list := make([]uuid.UUID, len(advances))
	for i, a := range advances {
		at[a.ID], list[i] = i, a.ID
	}
	uses, err := tx.Query(ctx,
		`SELECT p.advance_id, p.id, p.request_id, COALESCE(r.destination_other, ''), p.amount::text, p.received_at
		   FROM stock_sale_payments p JOIN stock_out_requests r ON r.id = p.request_id
		  WHERE p.advance_id = ANY($1) AND p.voided_at IS NULL ORDER BY p.received_at`, list)
	if err != nil {
		return err
	}
	for uses.Next() {
		var adv uuid.UUID
		var u AdvanceUse
		if err := uses.Scan(&adv, &u.PaymentID, &u.SaleID, &u.Buyer, &u.Amount, &u.At); err != nil {
			uses.Close()
			return err
		}
		advances[at[adv]].Uses = append(advances[at[adv]].Uses, u)
	}
	uses.Close()
	if err := uses.Err(); err != nil {
		return err
	}
	refunds, err := tx.Query(ctx,
		`SELECT r.advance_id, r.id, r.amount::text, r.method, r.reference, r.reason, r.refunded_at, u.full_name
		   FROM buyer_advance_refunds r LEFT JOIN users u ON u.id = r.recorded_by WHERE r.advance_id = ANY($1) ORDER BY r.refunded_at`, list)
	if err != nil {
		return err
	}
	defer refunds.Close()
	for refunds.Next() {
		var adv uuid.UUID
		var r AdvanceRefund
		if err := refunds.Scan(&adv, &r.ID, &r.Amount, &r.Method, &r.Reference, &r.Reason, &r.RefundedAt, &r.RecordedBy); err != nil {
			return err
		}
		advances[at[adv]].Refunds = append(advances[at[adv]].Refunds, r)
	}
	return refunds.Err()
}

func loadAdvance(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (BuyerAdvance, error) {
	a, err := scanAdvance(tx.QueryRow(ctx, `SELECT `+advanceColumns+advanceFrom+` WHERE a.id = $1 AND a.organization_id = $2`, id, orgID))
	if err != nil {
		return a, err
	}
	one := []BuyerAdvance{a}
	err = attachDetails(ctx, tx, one)
	return one[0], err
}

// Advances lists advances, newest first. status is open, used or cancelled; buyer matches part of a name.
func (s *Service) Advances(ctx context.Context, p *authz.Principal, status, buyer string) ([]BuyerAdvance, error) {
	if !canSeeAdvances(p) {
		return nil, httpx.Forbidden("permission_denied", "You do not have permission to see advances from buyers.")
	}
	out := []BuyerAdvance{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+advanceColumns+advanceFrom+`
			WHERE a.organization_id = $1 AND ($2 = '' OR a.buyer ILIKE '%' || $2 || '%')
			ORDER BY a.received_at DESC, a.id DESC LIMIT 500`, p.OrgID, strings.TrimSpace(buyer))
		if err != nil {
			return err
		}
		for rows.Next() {
			a, err := scanAdvance(rows)
			if err != nil {
				rows.Close()
				return err
			}
			if status == "" || a.Status == status {
				out = append(out, a)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return attachDetails(ctx, tx, out)
	})
	return out, err
}

type AdvanceInput struct {
	ID         *uuid.UUID `json:"id"`
	Buyer      string     `json:"buyer" binding:"required,max=120"`
	Amount     string     `json:"amount" binding:"required"`
	Method     string     `json:"method" binding:"required,oneof=cash mobile_money bank_transfer cheque"`
	Reference  string     `json:"reference" binding:"omitempty,max=60"`
	Note       string     `json:"note" binding:"omitempty,max=300"`
	ReceivedAt *time.Time `json:"received_at"`
}

// RecordAdvance records money a buyer paid before there is a sale to put it against. It comes into
// cash, bank or mobile money, and the cooperative owes it to the buyer until it is applied to a sale or
// given back. Sending the same id again returns the advance already recorded.
func (s *Service) RecordAdvance(ctx context.Context, p *authz.Principal, in AdvanceInput, m Meta) (BuyerAdvance, bool, error) {
	if !canRecordAdvances(p) {
		return BuyerAdvance{}, false, httpx.Forbidden("permission_denied", "You do not have permission to record what a buyer paid.")
	}
	buyer := strings.TrimSpace(in.Buyer)
	if buyer == "" {
		return BuyerAdvance{}, false, httpx.FieldErr("buyer", "say who paid.")
	}
	cents, err := money.ParseAmount(in.Amount)
	if err != nil {
		return BuyerAdvance{}, false, httpx.FieldErr("amount", err.Error())
	}
	if cents <= 0 {
		return BuyerAdvance{}, false, httpx.FieldErr("amount", "must be more than zero.")
	}
	at := time.Now()
	if in.ReceivedAt != nil {
		at = *in.ReceivedAt
	}
	if at.After(time.Now().Add(5 * time.Minute)) {
		return BuyerAdvance{}, false, httpx.FieldErr("received_at", "cannot be in the future.")
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var out BuyerAdvance
	repeat := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if existing, err := loadAdvance(ctx, tx, p.OrgID, id); err == nil {
			out, repeat = existing, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO buyer_advances (id, organization_id, buyer, amount, method, reference, note, received_at, recorded_by)
			 VALUES ($1, $2, $3, ($4::numeric / 100), $5, $6, $7, $8, $9)`,
			id, p.OrgID, buyer, int64(cents), in.Method, db.NullString(strings.TrimSpace(in.Reference)), db.NullString(strings.TrimSpace(in.Note)), at, p.UserID); err != nil {
			return err
		}
		// Somebody who has paid in advance is a buyer: they must be on the list a sale is made from.
		if err := rememberBuyer(ctx, tx, p.OrgID, p.UserID, buyer, ""); err != nil {
			return err
		}
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, Date: at.UTC().Truncate(24 * time.Hour), Memo: "Advance from " + buyer,
			SourceType: "buyer_advance", SourceID: id, ActorID: p.UserID}, receiptAccount(in.Method), ledger.BuyerAdvance, cents); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "buyer_advance.record", EntityType: "buyer_advance", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"buyer": buyer, "amount": cents.String(), "method": in.Method}}); err != nil {
			return err
		}
		var err error
		out, err = loadAdvance(ctx, tx, p.OrgID, id)
		return err
	})
	return out, repeat, err
}

// lockAdvance reads an advance under a lock, so two payments cannot both take the same money.
func lockAdvance(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID) (total, applied, refunded int64, voided bool, err error) {
	var v *time.Time
	err = tx.QueryRow(ctx, `SELECT round(amount * 100)::bigint, voided_at FROM buyer_advances WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).Scan(&total, &v)
	if err != nil {
		return
	}
	voided = v != nil
	err = tx.QueryRow(ctx,
		`SELECT COALESCE((SELECT sum(round(amount * 100)) FROM stock_sale_payments WHERE advance_id = $1 AND voided_at IS NULL), 0)::bigint,
		        COALESCE((SELECT sum(round(amount * 100)) FROM buyer_advance_refunds WHERE advance_id = $1), 0)::bigint`, id).Scan(&applied, &refunded)
	return
}

// spendable checks an advance can give this much to a sale, taking its lock.
func spendable(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID, amount money.Cents) error {
	total, applied, refunded, voided, err := lockAdvance(ctx, tx, p, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr("advance_id", "No such advance.")
	}
	if err != nil {
		return err
	}
	if voided {
		return httpx.Conflict("advance_cancelled", "This advance was cancelled.")
	}
	if left := total - applied - refunded; int64(amount) > left {
		return httpx.Conflict("not_enough_advance", "This advance has only "+money.Cents(max(left, 0)).String()+" left.")
	}
	return nil
}

type AdvanceVoidInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

// VoidAdvance cancels an advance recorded by mistake, while nothing has been taken from it or given back.
// The entry is reversed, so the books show both.
func (s *Service) VoidAdvance(ctx context.Context, p *authz.Principal, id uuid.UUID, in AdvanceVoidInput, m Meta) (BuyerAdvance, error) {
	if !canRecordAdvances(p) {
		return BuyerAdvance{}, httpx.Forbidden("permission_denied", "You do not have permission to cancel what a buyer paid.")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return BuyerAdvance{}, httpx.FieldErr("reason", "say why it is cancelled.")
	}
	var out BuyerAdvance
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		_, applied, refunded, voided, err := lockAdvance(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if voided {
			return httpx.Conflict("already_cancelled", "This advance has already been cancelled.")
		}
		if applied > 0 || refunded > 0 {
			return httpx.Conflict("advance_in_use", "Part of this advance has been applied to a sale or refunded, so it cannot be cancelled. Cancel those first, or refund what is left.")
		}
		if _, err := tx.Exec(ctx, `UPDATE buyer_advances SET voided_at = now(), voided_by = $2, void_reason = $3 WHERE id = $1`, id, p.UserID, reason); err != nil {
			return err
		}
		if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "buyer_advance", id, today(), reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "buyer_advance.void", EntityType: "buyer_advance", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"reason": reason}}); err != nil {
			return err
		}
		out, err = loadAdvance(ctx, tx, p.OrgID, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

type AdvanceRefundInput struct {
	ID         *uuid.UUID `json:"id"`
	Amount     string     `json:"amount" binding:"required"`
	Method     string     `json:"method" binding:"required,oneof=cash mobile_money bank_transfer cheque"`
	Reference  string     `json:"reference" binding:"omitempty,max=60"`
	Reason     string     `json:"reason" binding:"required,max=300"`
	RefundedAt *time.Time `json:"refunded_at"`
}

// RefundAdvance gives some or all of what is left of an advance back to the buyer. It cannot be more
// than is left. The money leaves cash, bank or mobile money, and the cooperative owes the buyer that much
// less.
func (s *Service) RefundAdvance(ctx context.Context, p *authz.Principal, id uuid.UUID, in AdvanceRefundInput, m Meta) (BuyerAdvance, error) {
	if !canRecordAdvances(p) {
		return BuyerAdvance{}, httpx.Forbidden("permission_denied", "You do not have permission to refund a buyer.")
	}
	cents, err := money.ParseAmount(in.Amount)
	if err != nil {
		return BuyerAdvance{}, httpx.FieldErr("amount", err.Error())
	}
	if cents <= 0 {
		return BuyerAdvance{}, httpx.FieldErr("amount", "must be more than zero.")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return BuyerAdvance{}, httpx.FieldErr("reason", "say why it is refunded.")
	}
	at := time.Now()
	if in.RefundedAt != nil {
		at = *in.RefundedAt
	}
	if at.After(time.Now().Add(5 * time.Minute)) {
		return BuyerAdvance{}, httpx.FieldErr("refunded_at", "cannot be in the future.")
	}
	refund := ids.New()
	if in.ID != nil {
		refund = *in.ID
	}
	var out BuyerAdvance
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		total, applied, refunded, voided, err := lockAdvance(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if voided {
			return httpx.Conflict("advance_cancelled", "This advance was cancelled.")
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM buyer_advance_refunds WHERE id = $1)`, refund).Scan(&taken); err != nil {
			return err
		}
		if !taken {
			if left := total - applied - refunded; int64(cents) > left {
				return httpx.Conflict("more_than_held", "Only "+money.Cents(max(left, 0)).String()+" of this advance is left to refund.")
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO buyer_advance_refunds (id, organization_id, advance_id, amount, method, reference, reason, refunded_at, recorded_by)
				 VALUES ($1, $2, $3, ($4::numeric / 100), $5, $6, $7, $8, $9)`,
				refund, p.OrgID, id, int64(cents), in.Method, db.NullString(strings.TrimSpace(in.Reference)), reason, at, p.UserID); err != nil {
				return err
			}
			if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, Date: at.UTC().Truncate(24 * time.Hour), Memo: "Advance refunded: " + reason,
				SourceType: "buyer_advance_refund", SourceID: refund, ActorID: p.UserID}, ledger.BuyerAdvance, receiptAccount(in.Method), cents); err != nil {
				return err
			}
			if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "buyer_advance.refund", EntityType: "buyer_advance", EntityID: id,
				RequestID: m.RequestID, Data: map[string]any{"refund_id": refund, "amount": cents.String(), "method": in.Method, "reason": reason}}); err != nil {
				return err
			}
		}
		out, err = loadAdvance(ctx, tx, p.OrgID, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}
