package agents

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/siteaccess"
)

type DeliveryStationsInput struct {
	// FacilityIDs is the whole set of stations; empty lifts the limit.
	FacilityIDs []uuid.UUID `json:"facility_ids" binding:"required,max=20"`
}

// SetDeliveryStations replaces the washing stations the agent delivers coffee to.
func (s *Service) SetDeliveryStations(ctx context.Context, p *authz.Principal, id uuid.UUID, in DeliveryStationsInput, m Meta) (*Agent, error) {
	stations := uniqueIDs(in.FacilityIDs)
	var out *Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if a.Status != "active" {
			return httpx.Conflict("agent_inactive", "Reactivate the agent before choosing stations.")
		}
		if err := setDeliveryStations(ctx, tx, p, id, stations, "facility_ids"); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.delivery_stations",
			EntityType: "field_agent", EntityID: id, Data: map[string]any{"facility_ids": stations}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

// setDeliveryStations writes the set, each of which must be an active washing station.
func setDeliveryStations(ctx context.Context, tx pgx.Tx, p *authz.Principal, agentID uuid.UUID, stations []uuid.UUID, field string) error {
	for _, f := range stations {
		if err := siteaccess.CheckFacility(ctx, tx, p.OrgID, f, field); err != nil {
			return err
		}
		var kind string
		if err := tx.QueryRow(ctx, `SELECT type FROM facilities WHERE id = $1`, f).Scan(&kind); err != nil {
			return err
		}
		if kind != "washing_station" {
			return httpx.FieldErr(field, "must be washing stations")
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM agent_delivery_stations WHERE agent_id = $1 AND organization_id = $2`, agentID, p.OrgID); err != nil {
		return err
	}
	for _, f := range stations {
		if _, err := tx.Exec(ctx,
			`INSERT INTO agent_delivery_stations (organization_id, agent_id, facility_id, added_by) VALUES ($1, $2, $3, $4)`,
			p.OrgID, agentID, f, p.UserID); err != nil {
			return err
		}
	}
	return nil
}
