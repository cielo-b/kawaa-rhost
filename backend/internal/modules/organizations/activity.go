package organizations

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
)

// Activity says whether an organization's own people are using the system.
// Platform and national administrators are left out of every figure: their
// visits to support a client are not the client using it.
type Activity struct {
	OrganizationID uuid.UUID `json:"organization_id"`
	// LastLoginAt is the latest time somebody signed in to the organization, or
	// switched into it. Nil when nobody ever has.
	LastLoginAt *time.Time `json:"last_login_at"`
	LastLoginBy *string    `json:"last_login_by"`
	// LastActiveAt is later than that when somebody has stayed signed in, or a
	// phone has synced, since.
	LastActiveAt *time.Time `json:"last_active_at"`
	// ActiveUsers30d is how many people used it in the last 30 days.
	ActiveUsers30d int `json:"active_users_30d"`
}

// A session renews itself while it is used (a new refresh token each time), so
// the newest token shows activity between sign-ins.
const activitySQL = `
WITH staff AS (
  SELECT id, full_name FROM users WHERE NOT is_platform_admin AND NOT is_national_admin
), sessions AS (
  SELECT t.organization_id,
         max(t.created_at) AS last_at,
         count(DISTINCT t.user_id) FILTER (WHERE t.created_at > now() - interval '30 days') AS users_30d
    FROM refresh_tokens t JOIN staff s ON s.id = t.user_id
   WHERE t.organization_id IS NOT NULL
   GROUP BY t.organization_id
), phones AS (
  SELECT organization_id, max(last_seen_at) AS last_at FROM devices GROUP BY organization_id
)
SELECT o.id, login.created_at, login.full_name,
       -- greatest ignores NULLs, and is NULL only when all three are.
       greatest(login.created_at, sessions.last_at, phones.last_at),
       coalesce(sessions.users_30d, 0)
  FROM organizations o
  LEFT JOIN LATERAL (
    SELECT a.created_at, s.full_name
      FROM audit_logs a JOIN staff s ON s.id = a.actor_user_id
     WHERE a.organization_id = o.id AND a.action IN ('auth.login', 'auth.switch_organization')
     ORDER BY a.created_at DESC LIMIT 1
  ) login ON true
  LEFT JOIN sessions ON sessions.organization_id = o.id
  LEFT JOIN phones ON phones.organization_id = o.id
 ORDER BY o.name`

// Activity lists every organization's use of the system, for the admin tiers.
func (s *Service) Activity(ctx context.Context, p *authz.Principal) ([]Activity, error) {
	items := []Activity{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, activitySQL)
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Activity])
		items = append(items, found...)
		return err
	})
	return items, err
}

func (h *Handler) activity(c *gin.Context) error {
	res, err := h.svc.Activity(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}
