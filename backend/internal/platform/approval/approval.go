// Package approval implements the four-eyes workflow shared by versioned,
// approvable records (coffee prices, transport rates): a proposal is pending
// until someone other than its proposer approves or rejects it, or the
// proposer withdraws it. Approved records take effect at the later of their
// requested effective time and the approval time, never retroactively.
package approval

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

const (
	Approve  = "approve"
	Reject   = "reject"
	Withdraw = "withdraw"
)

// Input is a decision on one or more pending records.
type Input struct {
	IDs                   []uuid.UUID `json:"ids" binding:"required,min=1,max=500"`
	Reason                string      `json:"reason" binding:"max=1000"`
	ConfirmBelowReference bool        `json:"confirm_below_reference"`
}

// Table describes an approvable table. It must have id, organization_id,
// session_id, status, created_by, decided_by, decided_at, decision_reason and
// effective_from columns.
type Table struct {
	Name string
	// BelowReferenceColumn is the column flagging prices below the regulator's
	// reference price ("" if the table has none).
	BelowReferenceColumn string
	// VoteOwner, when set, lets this table need more than one approver: each approval is kept as a vote
	// under this owner type, and the record is approved when the votes reach the required number.
	VoteOwner string
}

// Decide applies action to every id in one transaction, or to none.
// required is how many different people other than the proposer must approve (1 is the usual four-eyes).
func Decide(ctx context.Context, tx pgx.Tx, t Table, orgID, actor uuid.UUID, action string, in Input, required int) error {
	if action == Reject && in.Reason == "" {
		return httpx.FieldErr("reason", "is required when rejecting")
	}
	below := "false"
	if t.BelowReferenceColumn != "" {
		below = "t." + t.BelowReferenceColumn
	}
	rows, err := tx.Query(ctx, fmt.Sprintf(
		`SELECT t.id, t.created_by, t.status, s.status, %s
		   FROM %s t JOIN coffee_sessions s ON s.id = t.session_id
		  WHERE t.organization_id = $1 AND t.id = ANY ($2::uuid[])
		  ORDER BY t.id FOR UPDATE OF t`, below, t.Name), orgID, db.UUIDStrings(in.IDs))
	if err != nil {
		return err
	}
	type row struct {
		id             uuid.UUID
		createdBy      *uuid.UUID
		status         string
		sessionStatus  string
		belowReference bool
	}
	found := map[uuid.UUID]row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.createdBy, &r.status, &r.sessionStatus, &r.belowReference); err != nil {
			rows.Close()
			return err
		}
		found[r.id] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	var below_ []uuid.UUID
	for _, id := range in.IDs {
		r, ok := found[id]
		if !ok {
			return httpx.NotFound("not_found", "Record "+id.String()+" was not found.")
		}
		if r.status != "pending_approval" {
			return httpx.Conflict("not_pending", "Record "+id.String()+" is "+r.status+", not pending approval.")
		}
		proposer := r.createdBy != nil && *r.createdBy == actor
		switch action {
		case Approve, Reject:
			if proposer {
				return httpx.Forbidden("four_eyes_required", "Someone other than the proposer must approve or reject.")
			}
			if action == Approve && r.sessionStatus != "draft" && r.sessionStatus != "open" && r.sessionStatus != "closing_pending" {
				return httpx.Conflict("session_closed", "The session is "+r.sessionStatus+"; its prices can no longer change.")
			}
			if action == Approve && r.belowReference && !in.ConfirmBelowReference {
				below_ = append(below_, id)
			}
		case Withdraw:
			if !proposer {
				return httpx.Forbidden("only_proposer_can_withdraw", "Only the person who proposed it can withdraw a proposal.")
			}
		}
	}
	if len(below_) > 0 {
		return &httpx.Error{Status: 409, Code: "confirm_below_reference_required",
			Detail:  "Some prices are below the reference price. Resend with confirm_below_reference=true to approve them.",
			Details: map[string]any{"ids": below_}}
	}

	// With more than one approver needed, an approval is a vote; only the records that now have enough
	// votes are approved, the rest stay pending for the next person.
	approveIDs := in.IDs
	if action == Approve && required > 1 && t.VoteOwner != "" {
		approveIDs = nil
		for _, id := range in.IDs {
			tag, err := tx.Exec(ctx,
				`INSERT INTO approval_votes (id, organization_id, owner_type, owner_id, user_id, reason) VALUES ($1, $2, $3, $4, $5, $6)
				 ON CONFLICT (owner_type, owner_id, user_id) DO NOTHING`, ids.New(), orgID, t.VoteOwner, id, actor, db.NullString(in.Reason))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return httpx.Conflict("already_approved", "You have already approved this; it needs somebody else as well.")
			}
			var votes int
			if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM approval_votes WHERE organization_id = $1 AND owner_type = $2 AND owner_id = $3`,
				orgID, t.VoteOwner, id).Scan(&votes); err != nil {
				return err
			}
			if votes >= required {
				approveIDs = append(approveIDs, id)
			}
		}
		if len(approveIDs) == 0 {
			return nil
		}
	}

	var q string
	switch action {
	case Approve:
		q = `UPDATE %s SET status = 'approved', decided_by = $2, decided_at = now(), decision_reason = $3,
		       effective_from = GREATEST(effective_from, now()) WHERE id = ANY ($1::uuid[])`
	case Reject:
		q = `UPDATE %s SET status = 'rejected', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = ANY ($1::uuid[])`
	case Withdraw:
		q = `UPDATE %s SET status = 'withdrawn', decided_by = $2, decided_at = now(), decision_reason = $3 WHERE id = ANY ($1::uuid[])`
	default:
		return fmt.Errorf("approval: unknown action %q", action)
	}
	reason := any(nil)
	if in.Reason != "" {
		reason = in.Reason
	}
	_, err = tx.Exec(ctx, fmt.Sprintf(q, t.Name), db.UUIDStrings(approveIDs), actor, reason)
	return err
}
