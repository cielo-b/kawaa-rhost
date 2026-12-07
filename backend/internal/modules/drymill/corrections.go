package drymill

// Putting right a wrong record. Nothing is edited or deleted: it is cancelled, with a reason, by
// somebody other than whoever recorded it, and what it did to stock or to the books is undone.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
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

const permCorrect = "drymill.correct"

type ReasonInput struct {
	Reason string `json:"reason" binding:"required,max=300"`
}

func reasonOf(in ReasonInput) (string, error) {
	r := strings.TrimSpace(in.Reason)
	if r == "" {
		return "", httpx.FieldErr("reason", "say why.")
	}
	return r, nil
}

func ownRecord() error {
	return httpx.Forbidden("own_record", "Somebody other than the person who recorded it must cancel it.")
}

func today() time.Time { return time.Now().UTC().Truncate(24 * time.Hour) }

// CancelDocument cancels a receipt or a milling. The coffee it put into stock must still be there;
// what it did is reversed, and a cancelled receipt's transfer waits to be received again.
func (s *Service) CancelDocument(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, requestID string) (*Document, error) {
	reason, err := reasonOf(in)
	if err != nil {
		return nil, err
	}
	var out Mill
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility, by uuid.UUID
		var kind string
		var cancelled bool
		err := tx.QueryRow(ctx, `SELECT facility_id, recorded_by, kind, cancelled_at IS NOT NULL FROM dry_mill_documents
			WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&facility, &by, &kind, &cancelled)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("record_not_found", "No such record.")
		}
		if err != nil {
			return err
		}
		if err := check(ctx, tx, p, facility, permCorrect, true); err != nil {
			return err
		}
		if cancelled {
			return httpx.Conflict("already_cancelled", "This has already been cancelled.")
		}
		if by == p.UserID {
			return ownRecord()
		}
		// Coffee the record put in must still be there to take out, less what waits to be sold.
		var short *string
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(g.name, 'coffee') FROM stock_movements m LEFT JOIN coffee_grades g ON g.id = m.grade_id
			  WHERE m.organization_id = $1 AND m.document_id = $2 AND m.kg_delta > 0
			    AND m.kg_delta > (SELECT COALESCE(sum(x.kg_delta), 0) FROM stock_movements x
			                       WHERE x.organization_id = $1 AND x.facility_id = $3 AND x.coffee_form = m.coffee_form AND x.grade_id IS NOT DISTINCT FROM m.grade_id)
			                   - (SELECT COALESCE(sum(l.kg), 0) FROM stock_out_requests r JOIN stock_out_request_lines l ON l.request_id = r.id
			                       WHERE r.organization_id = $1 AND r.facility_id = $3 AND r.status = 'pending' AND l.coffee_form = m.coffee_form AND l.grade_id IS NOT DISTINCT FROM m.grade_id)
			  LIMIT 1`, p.OrgID, id, facility).Scan(&short); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if short != nil {
			return httpx.Conflict("coffee_already_used", fmt.Sprintf("Some of the %s it put into stock has since gone, so it cannot be cancelled.", *short))
		}
		rows, err := tx.Query(ctx, `SELECT grade_id, coffee_form, round(kg_delta * 1000)::bigint, sacks_delta FROM stock_movements
			WHERE organization_id = $1 AND document_id = $2 ORDER BY line_no`, p.OrgID, id)
		if err != nil {
			return err
		}
		moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (movement, error) {
			var m movement
			return m, r.Scan(&m.grade, &m.form, &m.grams, &m.sacks)
		})
		if err != nil {
			return err
		}
		// A receipt came 'in', which only adds; taking it back is an adjustment.
		undo := map[string]string{"receipt": "adjust", "milling": "convert"}[kind]
		for i, m := range moves {
			if _, err := tx.Exec(ctx,
				`INSERT INTO stock_movements (id, organization_id, facility_id, document_id, line_no, kind, grade_id, coffee_form, kg_delta, sacks_delta, note, moved_by)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric / 1000, $10, $11, $12)`,
				ids.New(), p.OrgID, facility, id, len(moves)+i+1, undo, m.grade, m.form, -m.grams, -m.sacks, "Cancelled: "+reason, p.UserID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE dry_mill_documents SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`,
			id, p.UserID, reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "drymill.cancel",
			EntityType: "dry_mill_document", EntityID: id, Data: map[string]any{"kind": kind, "reason": reason}, RequestID: requestID}); err != nil {
			return err
		}
		return documents(ctx, tx, p.OrgID, facility, &id, &out)
	})
	if err != nil {
		return nil, err
	}
	return &out.Documents[0], nil
}

// CancelLot cancels a client's lot that has not been collected, taking its bill off the books. Money
// received for it must be cancelled first.
func (s *Service) CancelLot(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, requestID string) (*Lot, error) {
	reason, err := reasonOf(in)
	if err != nil {
		return nil, err
	}
	return s.onLot(ctx, p, id, permCorrect, func(tx pgx.Tx, lot *Lot) error {
		switch lot.Status {
		case "cancelled":
			return httpx.Conflict("already_cancelled", "This lot has already been cancelled.")
		case "released":
			return httpx.Conflict("already_released", "The coffee has been collected, so the lot cannot be cancelled.")
		}
		var by uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT received_by FROM milling_lots WHERE id = $1`, id).Scan(&by); err != nil {
			return err
		}
		if by == p.UserID {
			return ownRecord()
		}
		paid, err := money.ParseAmount(lot.Paid)
		if err != nil {
			return err
		}
		if paid > 0 {
			return httpx.Conflict("lot_paid", "Money has been received for this lot. Cancel the payments first.")
		}
		if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "milling_lot", id, today(), reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE milling_lots SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`,
			id, p.UserID, reason); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.cancel",
			EntityType: "milling_lot", EntityID: id, Data: map[string]any{"reason": reason}, RequestID: requestID})
	})
}

// VoidPayment cancels a payment recorded wrongly; the money is owed again.
func (s *Service) VoidPayment(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, requestID string) (*Lot, error) {
	reason, err := reasonOf(in)
	if err != nil {
		return nil, err
	}
	var lot uuid.UUID
	if err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT lot_id FROM milling_payments WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&lot)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("payment_not_found", "No such payment.")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return s.onLot(ctx, p, lot, permPayment, func(tx pgx.Tx, _ *Lot) error {
		tag, err := tx.Exec(ctx, `UPDATE milling_payments SET voided_at = now(), voided_by = $2, void_reason = $3 WHERE id = $1 AND voided_at IS NULL`,
			id, p.UserID, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Conflict("already_cancelled", "This payment has already been cancelled.")
		}
		if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "milling_payment", id, today(), reason); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.payment.void",
			EntityType: "milling_payment", EntityID: id, Data: map[string]any{"reason": reason}, RequestID: requestID})
	})
}

func (h *Handler) registerCorrections(r gin.IRoutes) {
	cancel := func(run func(context.Context, *authz.Principal, uuid.UUID, ReasonInput, string) (any, error)) gin.HandlerFunc {
		return httpx.Handle(func(c *gin.Context) error {
			id, err := httpx.ParamUUID(c, "id")
			if err != nil {
				return err
			}
			var in ReasonInput
			if err := httpx.BindJSON(c, &in); err != nil {
				return err
			}
			res, err := run(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c))
			return answer(c, http.StatusOK, res, err)
		})
	}
	r.POST("/dry-mill/documents/:id/cancel", cancel(func(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, rid string) (any, error) {
		return s0(h.svc.CancelDocument(ctx, p, id, in, rid))
	}))
	r.POST("/dry-mill/lots/:id/cancel", cancel(func(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, rid string) (any, error) {
		return s0(h.svc.CancelLot(ctx, p, id, in, rid))
	}))
	r.POST("/dry-mill/payments/:id/void", cancel(func(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, rid string) (any, error) {
		return s0(h.svc.VoidPayment(ctx, p, id, in, rid))
	}))
}

// s0 hands a typed result on as any.
func s0[T any](v T, err error) (any, error) { return v, err }
