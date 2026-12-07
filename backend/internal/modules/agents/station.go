package agents

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/money"
)

// The washing station weighs an agent's loads by grade. Each kilo accounts for
// the cooperative's cash at the price the sending site paid farmers for that
// grade (paid now) on the day the load left, so a later price change does not
// alter old loads.

// StationLine is the coffee the station weighed of one grade, from one site at
// one price, on loads this agent sent.
type StationLine struct {
	FacilityID   uuid.UUID  `json:"facility_id"`
	FacilityName string     `json:"facility_name"`
	GradeID      *uuid.UUID `json:"grade_id"` // null: weighed only as a total, so it has no price
	GradeName    *string    `json:"grade_name"`
	PricePerKg   *string    `json:"price_per_kg"` // null: no grade, or no approved price when it left
	Kg           string     `json:"kg"`
	Value        *string    `json:"value"`
}

// stationAccount fills in what the washing station's weights account for: the
// loads this agent sent, whoever bought the coffee in them.
func stationAccount(ctx context.Context, tx pgx.Tx, orgID, memberID, sessionID uuid.UUID, currency string,
	floatSpent money.Cents, pos *Money) error {
	var onTheWayKg string
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(sum(dispatched_kg) FILTER (WHERE status = 'in_transit'), 0)::numeric(14,3)::text,
		        count(*) FILTER (WHERE status = 'received')
		   FROM dispatches
		  WHERE organization_id = $1 AND dispatched_by_member_id = $2 AND session_id = $3`,
		orgID, memberID, sessionID).Scan(&onTheWayKg, &pos.StationLoads); err != nil {
		return err
	}
	// A load weighed only as a total has no grade lines to join, and comes out
	// as one row without a grade.
	rows, err := tx.Query(ctx,
		`SELECT d.from_facility_id, f.name, l.grade_id, g.name, price.price_per_kg::text,
		        sum(COALESCE(l.received_kg, d.received_kg))::numeric(14,3)::text, NULL::text -- value, worked out below
		   FROM dispatches d
		   JOIN facilities f ON f.id = d.from_facility_id
		   LEFT JOIN dispatch_lines l ON l.dispatch_id = d.id AND l.received_kg > 0
		   LEFT JOIN coffee_grades g ON g.id = l.grade_id
		   LEFT JOIN LATERAL (
		     SELECT p.price_per_kg FROM coffee_prices p
		      WHERE p.organization_id = d.organization_id AND p.session_id = d.session_id
		        AND p.facility_id = d.from_facility_id AND p.grade_id = l.grade_id AND p.payment_terms = 'paid_now'
		        AND p.status = 'approved' AND p.effective_from <= d.dispatched_at
		      ORDER BY p.effective_from DESC, p.version DESC LIMIT 1) price ON true
		  WHERE d.organization_id = $1 AND d.dispatched_by_member_id = $2 AND d.session_id = $3 AND d.status = 'received'
		  GROUP BY d.from_facility_id, f.name, l.grade_id, g.name, price.price_per_kg
		  ORDER BY f.name, g.name NULLS LAST, price.price_per_kg`, orgID, memberID, sessionID)
	if err != nil {
		return err
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[StationLine])
	if err != nil {
		return err
	}
	var all, unpriced money.Grams
	var value money.Cents
	priced := 0
	for i := range lines {
		grams, err := money.ParseWeight(lines[i].Kg)
		if err != nil {
			return err
		}
		all += grams
		if lines[i].PricePerKg == nil {
			unpriced += grams
			continue
		}
		rate, err := money.ParseAmount(*lines[i].PricePerKg)
		if err != nil {
			return err
		}
		worth := money.PerKg(rate, grams, currency)
		value += worth
		text := worth.String()
		lines[i].Value = &text
		priced++
	}
	if lines == nil {
		lines = []StationLine{}
	}
	pos.StationLines, pos.OnTheWayKg = lines, onTheWayKg
	pos.StationKg, pos.StationUnpricedKg = all.String(), unpriced.String()
	// Kilos that cannot be priced say nothing about the money. With nothing
	// weighed yet, the money used is simply all still to explain.
	if len(lines) > 0 && priced == 0 {
		return nil
	}
	worth, left := value.String(), (floatSpent - value).String()
	pos.StationValue, pos.FloatUnexplained = &worth, &left
	return nil
}
