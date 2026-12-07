package collection

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// An agent earns a commission per kilo they buy. The rate is on their profile
// (field_agents.commission_per_kg), and each delivery accrues one row holding
// the rate as it was at that moment, so raising the rate never rewrites what
// has already been earned. The agents module pays the accruals out through a
// settlement.

// accrueCommission records the commission for a delivery just written. It does
// nothing when the person who recorded it is not a field agent (a site manager
// at the office) or their rate is zero.
func accrueCommission(ctx context.Context, tx pgx.Tx, orgID, sessionID, facilityID, deliveryID, memberID uuid.UUID,
	net money.Grams, currency string) error {
	var agentID uuid.UUID
	var rateText string
	err := tx.QueryRow(ctx,
		`SELECT id, commission_per_kg::text FROM field_agents WHERE organization_id = $1 AND member_id = $2`,
		orgID, memberID).Scan(&agentID, &rateText)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // not an agent: nobody earns a commission on this delivery
	}
	if err != nil {
		return err
	}
	rate, err := money.ParseAmount(rateText)
	if err != nil {
		return err
	}
	if rate <= 0 {
		return nil
	}
	id, amount := ids.New(), money.PerKg(rate, net, currency)
	if _, err = tx.Exec(ctx,
		`INSERT INTO agent_commissions (id, organization_id, agent_id, session_id, facility_id, delivery_id,
		   net_kg, rate_per_kg, currency, amount, status)
		 VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9, $10::numeric, 'earned')`,
		id, orgID, agentID, sessionID, facilityID, deliveryID,
		net.String(), rate.String(), currency, amount.String()); err != nil {
		return err
	}
	return postCommission(ctx, tx, orgID, facilityID, sessionID, id, amount)
}

// cancelCommission drops the accrual of a delivery that was reversed or voided.
// Commission already on a statement that is not rejected is left alone: it was
// claimed, perhaps already paid, and taking it back is the cooperative's own
// settlement to make, not a silent edit here.
func cancelCommission(ctx context.Context, tx pgx.Tx, orgID, actor, deliveryID uuid.UUID) error {
	rows, err := tx.Query(ctx,
		`UPDATE agent_commissions c SET status = 'cancelled'
		  WHERE c.organization_id = $1 AND c.delivery_id = $2 AND c.status = 'earned'
		    AND NOT EXISTS (SELECT 1 FROM agent_settlement_items i
		                     WHERE i.organization_id = c.organization_id AND i.kind = 'commission'
		                       AND i.source_id = c.id AND NOT i.voided)
		RETURNING c.id`,
		orgID, deliveryID)
	if err != nil {
		return err
	}
	cancelled, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range cancelled { // what was booked as earned is taken back
		if err := ledger.ReverseActive(ctx, tx, orgID, actor, "agent_commission", id, day(time.Now()), "delivery cancelled"); err != nil {
			return err
		}
	}
	return nil
}
