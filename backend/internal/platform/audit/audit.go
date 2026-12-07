// Package audit writes append-only audit records inside the caller's transaction,
// so an action and its audit entry commit or roll back together.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
	"kawaa/internal/platform/ids"
)

type Entry struct {
	OrgID      uuid.UUID // uuid.Nil for platform-level events
	ActorID    uuid.UUID
	Action     string // e.g. "facility.create"
	EntityType string
	EntityID   uuid.UUID
	Data       any // JSON-serialisable details (never secrets)
	RequestID  string
}

func Write(ctx context.Context, tx pgx.Tx, e Entry) error {
	data := "{}"
	if e.Data != nil {
		b, err := json.Marshal(e.Data)
		if err != nil {
			return err
		}
		data = string(b)
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (id, organization_id, actor_user_id, action, entity_type, entity_id, data, request_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)`,
		ids.New(), db.NullUUID(e.OrgID), db.NullUUID(e.ActorID), e.Action, e.EntityType,
		db.NullUUID(e.EntityID), data, db.NullString(e.RequestID))
	return err
}
