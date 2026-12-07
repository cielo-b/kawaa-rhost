package transport

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// SiteStock is how much coffee a collection site has bought in a season. A
// phone only holds the deliveries recorded on it, and loses even those when
// somebody else logs in on it, so it cannot add this up itself: without it the
// coffee "waiting to be carried" is wrong at any site with two phones.
type SiteStock struct {
	FacilityID uuid.UUID `json:"facility_id"`
	SessionID  uuid.UUID `json:"session_id"`
	// BoughtKg counts every delivery the site holds, including one that arrived
	// late and awaits a decision; reversed and voided ones are not coffee there.
	BoughtKg   string `json:"bought_kg"`
	Deliveries int    `json:"deliveries"`
}

var stockPermissions = []string{"collection.create", "dispatch.create", "collection.verify"}

// Stock returns the coffee bought at a site, in the season asked for or the open one.
func (s *Service) Stock(ctx context.Context, p *authz.Principal, facilityID uuid.UUID, sessionID *uuid.UUID) (*SiteStock, error) {
	allowed := false
	for _, perm := range stockPermissions {
		allowed = allowed || p.Grants.HasAt(perm, facilityID)
	}
	if !allowed {
		return nil, httpx.Forbidden("not_assigned_to_site", "You are not allowed to see the coffee at this site.")
	}
	out := SiteStock{FacilityID: facilityID}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		session, _, err := seasonFor(ctx, tx, p.OrgID, sessionID)
		if err != nil {
			return err
		}
		out.SessionID = session
		out.BoughtKg, out.Deliveries, err = bought(ctx, tx, p.OrgID, facilityID, session)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// bought is the coffee a site holds from its deliveries in a season.
func bought(ctx context.Context, tx pgx.Tx, orgID, facilityID, sessionID uuid.UUID) (kg string, deliveries int, err error) {
	err = tx.QueryRow(ctx,
		`SELECT COALESCE(sum(total_net_kg), 0)::numeric(14,3)::text, count(*)
		   FROM deliveries
		  WHERE organization_id = $1 AND facility_id = $2 AND session_id = $3
		    AND status NOT IN ('reversed', 'voided')`,
		orgID, facilityID, sessionID).Scan(&kg, &deliveries)
	return kg, deliveries, err
}

// requireWaiting refuses to send more coffee than was bought at the site and has
// not left yet. A load the station weighed before its slip arrived does not
// count as sent: this is the check its slip has to pass.
func requireWaiting(ctx context.Context, tx pgx.Tx, orgID, facilityID, sessionID uuid.UUID, weight money.Grams) error {
	// Held until the transaction ends, so two loads cannot take the same coffee.
	if _, err := tx.Exec(ctx,
		`SELECT 1 FROM session_sites WHERE organization_id = $1 AND session_id = $2 AND facility_id = $3 FOR NO KEY UPDATE`,
		orgID, sessionID, facilityID); err != nil {
		return err
	}
	boughtText, _, err := bought(ctx, tx, orgID, facilityID, sessionID)
	if err != nil {
		return err
	}
	var sentText string
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(sum(dispatched_kg), 0)::numeric(14,3)::text FROM dispatches
		  WHERE organization_id = $1 AND from_facility_id = $2 AND session_id = $3 AND NOT arrival_only`,
		orgID, facilityID, sessionID).Scan(&sentText); err != nil {
		return err
	}
	have, err := money.ParseWeight(boughtText)
	if err != nil {
		return err
	}
	sent, err := money.ParseWeight(sentText)
	if err != nil {
		return err
	}
	waiting := max(have-sent, 0)
	if weight <= waiting {
		return nil
	}
	return &httpx.Error{Status: 422, Code: "coffee_not_available",
		Detail:  "Only " + waiting.String() + " kg of bought coffee is waiting to be carried from this site.",
		Details: map[string]any{"waiting_kg": waiting.String()}}
}
