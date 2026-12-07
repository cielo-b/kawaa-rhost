// Package auditlog reads the audit log back. Entries are written by the modules
// themselves (platform/audit) in the same transaction as the action; this only
// lists them, newest first, for whoever holds audit.read across the organization.
package auditlog

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

type Entry struct {
	ID         uuid.UUID       `json:"id"`
	CreatedAt  time.Time       `json:"created_at"`
	ActorID    *uuid.UUID      `json:"actor_user_id"`
	ActorName  *string         `json:"actor_name"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   *uuid.UUID      `json:"entity_id"`
	Data       json.RawMessage `json:"data"`
	RequestID  *string         `json:"request_id"`
}

type Filter struct {
	Action     string // exact, or a prefix when it ends in "."
	EntityType string
	EntityID   *uuid.UUID
	ActorID    *uuid.UUID
	From, To   *time.Time // To is exclusive
}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// List returns entries newest first. Ids are time-ordered UUIDv7, so the cursor
// is the last id seen and the next page is everything before it.
func (s *Service) List(ctx context.Context, p *authz.Principal, f Filter, page httpx.Page) (httpx.List[Entry], error) {
	var items []Entry
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT a.id, a.created_at, a.actor_user_id, u.full_name, a.action, a.entity_type, a.entity_id, a.data, a.request_id
			   FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
			  WHERE a.organization_id = $1
			    AND ($2::text = '' OR a.action = $2 OR (right($2, 1) = '.' AND a.action LIKE $2 || '%'))
			    AND ($3::text = '' OR a.entity_type = $3)
			    AND ($4::uuid IS NULL OR a.entity_id = $4)
			    AND ($5::uuid IS NULL OR a.actor_user_id = $5)
			    AND ($6::timestamptz IS NULL OR a.created_at >= $6)
			    AND ($7::timestamptz IS NULL OR a.created_at < $7)
			    AND ($8::uuid IS NULL OR a.id < $8)
			  ORDER BY a.id DESC LIMIT $9`,
			p.OrgID, f.Action, f.EntityType, f.EntityID, f.ActorID, f.From, f.To, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
		return err
	})
	return httpx.NewList(items, page.Limit, func(e Entry) uuid.UUID { return e.ID }), err
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/audit-logs", authz.RequireOrgWide("audit.read"), httpx.Handle(h.list))
}

func (h *Handler) list(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := Filter{Action: c.Query("action"), EntityType: c.Query("entity_type")}
	id := func(name string, dst **uuid.UUID) error {
		if raw := c.Query(name); raw != "" {
			v, err := uuid.Parse(raw)
			if err != nil {
				return httpx.BadRequest("invalid_"+name, name+" must be a UUID.")
			}
			*dst = &v
		}
		return nil
	}
	if err := id("entity_id", &f.EntityID); err != nil {
		return err
	}
	if err := id("actor_user_id", &f.ActorID); err != nil {
		return err
	}
	when := func(name string, dst **time.Time) error {
		if raw := c.Query(name); raw != "" {
			v, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return httpx.BadRequest("invalid_"+name, name+" must be an RFC 3339 time.")
			}
			*dst = &v
		}
		return nil
	}
	if err := when("from", &f.From); err != nil {
		return err
	}
	if err := when("to", &f.To); err != nil {
		return err
	}
	list, err := h.svc.List(c.Request.Context(), authz.From(c), f, page)
	if err != nil {
		return err
	}
	c.JSON(200, list)
	return nil
}
