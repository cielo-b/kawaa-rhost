package siteaccess

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DeliveryStation is a washing station an agent delivers coffee to.
type DeliveryStation struct {
	FacilityID   uuid.UUID `json:"facility_id"`
	FacilityCode string    `json:"facility_code"`
	FacilityName string    `json:"facility_name"`
}

// LoadDeliveryStations returns the stations chosen for each of the agents, by name.
func LoadDeliveryStations(ctx context.Context, tx pgx.Tx, agentIDs []uuid.UUID) (map[uuid.UUID][]DeliveryStation, error) {
	out := map[uuid.UUID][]DeliveryStation{}
	if len(agentIDs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(agentIDs))
	for _, id := range agentIDs {
		ids = append(ids, id.String())
	}
	rows, err := tx.Query(ctx,
		`SELECT s.agent_id, f.id, f.code, f.name FROM agent_delivery_stations s JOIN facilities f ON f.id = s.facility_id
		  WHERE s.agent_id = ANY ($1::uuid[]) ORDER BY f.name, f.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var agent uuid.UUID
		var s DeliveryStation
		if err := rows.Scan(&agent, &s.FacilityID, &s.FacilityCode, &s.FacilityName); err != nil {
			return nil, err
		}
		out[agent] = append(out[agent], s)
	}
	return out, rows.Err()
}

// MemberDeliveryStations returns the stations a member may send coffee to as an agent. Empty means
// no limit: they are not an agent, or none has been chosen for them.
func MemberDeliveryStations(ctx context.Context, tx pgx.Tx, orgID, memberID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx,
		`SELECT s.facility_id FROM agent_delivery_stations s JOIN field_agents a ON a.id = s.agent_id
		  WHERE a.organization_id = $1 AND a.member_id = $2 ORDER BY s.facility_id`, orgID, memberID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, err
}
