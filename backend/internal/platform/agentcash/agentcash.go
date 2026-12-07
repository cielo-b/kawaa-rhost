// Package agentcash adds up the cash a field agent has handed over, and refuses
// to let them spend more of the cooperative's money than they hold. It lives
// here because deliveries, farmer payments and transporter payments all spend
// from the same float.
package agentcash

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// Source of the cooperative's own money, as stored in cash_source.
const CooperativeFloat = "cooperative_float"

// Spent is what the member handed over in a season: out of the cooperative's
// float and out of their own pocket. Cash that has left their hands counts even
// if the delivery was later reversed: the notes are gone.
func Spent(ctx context.Context, tx pgx.Tx, orgID, memberID, sessionID uuid.UUID) (float, own money.Cents, err error) {
	var floatText, ownText string
	err = tx.QueryRow(ctx,
		`WITH paid AS (
		   -- to farmers at the scale
		   SELECT cash_source, total_amount AS amount FROM deliveries
		    WHERE organization_id = $1 AND recorded_by_member_id = $2 AND session_id = $3 AND cash_paid_at_delivery
		   UNION ALL
		   -- to transporters for carrying farmers' coffee in
		   SELECT cash_source, amount FROM transporter_payments
		    WHERE organization_id = $1 AND paid_by_member_id = $2 AND session_id = $3
		   UNION ALL
		   -- to farmers afterwards, for deliveries of this season
		   SELECT pay.cash_source, pay.amount FROM farmer_cash_payments pay
		    WHERE pay.organization_id = $1 AND pay.paid_by_member_id = $2
		      AND EXISTS (SELECT 1 FROM farmer_cash_payment_items i
		                    JOIN deliveries d ON d.id = i.delivery_id AND d.organization_id = i.organization_id
		                   WHERE i.payment_id = pay.id AND d.session_id = $3)
		 )
		 SELECT COALESCE(sum(amount) FILTER (WHERE cash_source = 'cooperative_float'), 0)::text,
		        COALESCE(sum(amount) FILTER (WHERE cash_source = 'agent_own'), 0)::text
		   FROM paid`,
		orgID, memberID, sessionID).Scan(&floatText, &ownText)
	if err != nil {
		return 0, 0, err
	}
	if float, err = money.ParseAmount(floatText); err != nil {
		return 0, 0, err
	}
	own, err = money.ParseAmount(ownText)
	return float, own, err
}

// Lock holds the member's agent profile until the transaction ends, so two
// payments (or a payment and cash handed back) cannot both spend the same notes.
// found is false when the member is not a field agent.
func Lock(ctx context.Context, tx pgx.Tx, orgID, memberID uuid.UUID) (agentID uuid.UUID, found bool, err error) {
	err = tx.QueryRow(ctx,
		`SELECT id FROM field_agents WHERE organization_id = $1 AND member_id = $2 FOR NO KEY UPDATE`,
		orgID, memberID).Scan(&agentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return agentID, err == nil, err
}

// RequireFloat refuses a payment of the cooperative's money larger than what the
// agent holds in the season. Call it before the payment is stored. Somebody who
// is not a field agent holds no float, so there is nothing to limit.
func RequireFloat(ctx context.Context, tx pgx.Tx, orgID, memberID, sessionID uuid.UUID, currency string, amount money.Cents) error {
	agentID, found, err := Lock(ctx, tx, orgID, memberID)
	if err != nil || !found {
		return err
	}
	var givenText string
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(sum(CASE kind WHEN 'issued' THEN amount ELSE -amount END), 0)::text
		   FROM agent_cash_floats WHERE organization_id = $1 AND agent_id = $2 AND session_id = $3`,
		orgID, agentID, sessionID).Scan(&givenText); err != nil {
		return err
	}
	// Parsed without a sign: more handed back than issued leaves nothing to spend.
	given, err := money.ParseAmount(givenText)
	if err != nil {
		given = 0
	}
	spent, _, err := Spent(ctx, tx, orgID, memberID, sessionID)
	if err != nil {
		return err
	}
	inHand := max(given-spent, 0)
	if amount <= inHand {
		return nil
	}
	return &httpx.Error{Status: 422, Code: "float_not_enough",
		Detail:  "The agent holds only " + inHand.Format(currency) + " " + currency + " of the cooperative's money.",
		Details: map[string]any{"float_in_hand": inHand.String()}}
}
