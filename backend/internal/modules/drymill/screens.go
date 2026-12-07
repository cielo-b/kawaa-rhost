package drymill

// The screens a dry mill sorts its green coffee into. Whoever records at a mill registers them.

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

type Screen struct {
	ID     uuid.UUID `json:"id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type ScreenInput struct {
	Code string `json:"code" binding:"required,max=32"`
	Name string `json:"name" binding:"required,max=100"`
}

// ScreenUpdateInput changes what is given and leaves the rest.
type ScreenUpdateInput struct {
	Code   *string `json:"code,omitempty" binding:"omitempty,max=32"`
	Name   *string `json:"name,omitempty" binding:"omitempty,max=100"`
	Status *string `json:"status,omitempty" binding:"omitempty,oneof=active inactive"`
}

const screenColumns = `id, code, name, status`

// may refuses a cooperative without a dry mill, or somebody without the permission at any mill.
func may(ctx context.Context, tx pgx.Tx, p *authz.Principal, perm string) error {
	if !p.Grants.Has(perm) {
		return httpx.Forbidden("permission_denied", "You do not have permission to do this.")
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT has_dry_mill FROM organizations WHERE id = $1`, p.OrgID).Scan(&has); err != nil {
		return err
	}
	if !has {
		return httpx.Forbidden("no_dry_mill", "This cooperative is not registered as having a dry mill.")
	}
	return nil
}

func (s *Service) Screens(ctx context.Context, p *authz.Principal) ([]Screen, error) {
	out := []Screen{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := may(ctx, tx, p, permRead); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+screenColumns+` FROM coffee_grades
			WHERE organization_id = $1 AND is_screen ORDER BY sort_order, code`, p.OrgID)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Screen])
		if list != nil {
			out = list
		}
		return err
	})
	return out, err
}

// AddScreen registers a screen, under the cooperative's first kind of coffee.
func (s *Service) AddScreen(ctx context.Context, p *authz.Principal, in ScreenInput, requestID string) (*Screen, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, httpx.FieldErr("name", "name the screen.")
	}
	var out Screen
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := may(ctx, tx, p, permRecord); err != nil {
			return err
		}
		var coffee uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM coffee_types WHERE organization_id = $1 ORDER BY created_at, code LIMIT 1`, p.OrgID).Scan(&coffee)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("no_coffee_type", "The cooperative must first register its kind of coffee, under Grades.")
		}
		if err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coffee_grades WHERE organization_id = $1 AND coffee_form = 'green'
			AND (lower(code) = lower($2) OR (is_screen AND lower(name) = lower($3))))`, p.OrgID, code, name).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return httpx.Conflict("screen_exists", "A screen with this code or name is already registered.")
		}
		id := ids.New()
		rows, err := tx.Query(ctx, `INSERT INTO coffee_grades (id, organization_id, coffee_type_id, coffee_form, code, name, is_screen)
			VALUES ($1, $2, $3, 'green', $4, $5, true) RETURNING `+screenColumns, id, p.OrgID, coffee, code, name)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Screen]); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "drymill.screen.create",
			EntityType: "coffee_grade", EntityID: id, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateScreen renames or recodes a screen, or puts it out of use or back. Coffee already held in it
// stays, and reads under the new name.
func (s *Service) UpdateScreen(ctx context.Context, p *authz.Principal, id uuid.UUID, in ScreenUpdateInput, requestID string) (*Screen, error) {
	var code, name *string
	if in.Code != nil {
		c, err := httpx.NormalizeCode("code", *in.Code, 1)
		if err != nil {
			return nil, err
		}
		code = &c
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return nil, httpx.FieldErr("name", "name the screen.")
		}
		name = &n
	}
	if code == nil && name == nil && in.Status == nil {
		return nil, httpx.FieldErr("name", "give what to change.")
	}
	action := "drymill.screen.status"
	if code != nil || name != nil {
		action = "drymill.screen.update"
	}
	var out Screen
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := may(ctx, tx, p, permRecord); err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coffee_grades WHERE organization_id = $1 AND coffee_form = 'green'
			AND id <> $2 AND (lower(code) = lower($3) OR (is_screen AND lower(name) = lower($4))))`, p.OrgID, id, code, name).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return httpx.Conflict("screen_exists", "A screen with this code or name is already registered.")
		}
		rows, err := tx.Query(ctx, `UPDATE coffee_grades SET code = COALESCE($3, code), name = COALESCE($4, name),
			status = COALESCE($5, status), updated_at = now()
			WHERE id = $1 AND organization_id = $2 AND is_screen RETURNING `+screenColumns, id, p.OrgID, code, name, in.Status)
		if err != nil {
			return err
		}
		out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Screen])
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("screen_not_found", "No such screen.")
		}
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action,
			EntityType: "coffee_grade", EntityID: id, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (h *Handler) screens(c *gin.Context) error {
	res, err := h.svc.Screens(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) addScreen(c *gin.Context) error {
	var in ScreenInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.AddScreen(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) updateScreen(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ScreenUpdateInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateScreen(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
