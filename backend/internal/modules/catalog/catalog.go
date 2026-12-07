// Package catalog maintains coffee types (e.g. Arabica) and the grades used
// for each coffee form (cherry, parchment, green) in an organization.
package catalog

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// Forms are the states coffee passes through, in order.
var Forms = []string{"cherry", "wet_parchment", "dry_parchment", "green"}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type CoffeeType struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type Grade struct {
	ID           uuid.UUID `json:"id"`
	CoffeeTypeID uuid.UUID `json:"coffee_type_id"`
	CoffeeType   string    `json:"coffee_type"` // code
	CoffeeForm   string    `json:"coffee_form"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	Description  *string   `json:"description"`
	SortOrder    int       `json:"sort_order"`
	Status       string    `json:"status"`
	// IsScreen marks a screen of the dry mill, which the mill registers for its green coffee.
	IsScreen  bool      `json:"is_screen"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type TypeInput struct {
	Code string `json:"code" binding:"required,max=32"`
	Name string `json:"name" binding:"required,max=100"`
}

type GradeInput struct {
	CoffeeTypeID *uuid.UUID `json:"coffee_type_id" binding:"required"`
	CoffeeForm   string     `json:"coffee_form" binding:"required,oneof=cherry wet_parchment dry_parchment green"`
	Code         string     `json:"code" binding:"required,max=32"`
	Name         string     `json:"name" binding:"required,max=100"`
	Description  string     `json:"description" binding:"max=1000"`
	SortOrder    int        `json:"sort_order" binding:"gte=0,lte=1000"`
}

type UpdateGradeInput struct {
	Name        *string `json:"name" binding:"omitempty,min=1,max=100"`
	Description *string `json:"description" binding:"omitempty,max=1000"`
	SortOrder   *int    `json:"sort_order" binding:"omitempty,gte=0,lte=1000"`
	Status      *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

func (s *Service) ListTypes(ctx context.Context, p *authz.Principal) ([]CoffeeType, error) {
	var out []CoffeeType
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, code, name, status, created_at FROM coffee_types WHERE organization_id = $1 ORDER BY code`, p.OrgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CoffeeType])
		return err
	})
	if out == nil {
		out = []CoffeeType{}
	}
	return out, err
}

func (s *Service) CreateType(ctx context.Context, p *authz.Principal, in TypeInput, requestID string) (*CoffeeType, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	var out CoffeeType
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx,
			`INSERT INTO coffee_types (id, organization_id, code, name) VALUES ($1, $2, $3, $4)
			 RETURNING id, code, name, status, created_at`, ids.New(), p.OrgID, code, strings.TrimSpace(in.Name)).
			Scan(&out.ID, &out.Code, &out.Name, &out.Status, &out.CreatedAt)
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("coffee_type_exists", "A coffee type with this code already exists.")
		}
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "coffee_type.create",
			EntityType: "coffee_type", EntityID: out.ID, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

const gradeSelect = `SELECT g.id, g.coffee_type_id, t.code, g.coffee_form, g.code, g.name, g.description, g.sort_order, g.status, g.is_screen,
  g.created_at, g.updated_at FROM coffee_grades g JOIN coffee_types t ON t.id = g.coffee_type_id`

func scanGrade(r pgx.Row) (Grade, error) {
	var g Grade
	err := r.Scan(&g.ID, &g.CoffeeTypeID, &g.CoffeeType, &g.CoffeeForm, &g.Code, &g.Name, &g.Description, &g.SortOrder,
		&g.Status, &g.IsScreen, &g.CreatedAt, &g.UpdatedAt)
	return g, err
}

func (s *Service) ListGrades(ctx context.Context, p *authz.Principal, form string, typeID *uuid.UUID) ([]Grade, error) {
	var out []Grade
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, gradeSelect+`
		  WHERE g.organization_id = $1 AND ($2::text = '' OR g.coffee_form = $2) AND ($3::uuid IS NULL OR g.coffee_type_id = $3)
		  ORDER BY t.code, array_position(ARRAY['cherry','wet_parchment','dry_parchment','green'], g.coffee_form), g.sort_order, g.code`,
			p.OrgID, form, typeID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Grade, error) { return scanGrade(r) })
		return err
	})
	if out == nil {
		out = []Grade{}
	}
	return out, err
}

func (s *Service) CreateGrade(ctx context.Context, p *authz.Principal, in GradeInput, requestID string) (*Grade, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	var out Grade
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		// A cooperative with its own dry mill sorts green coffee by screen; a second list of green
		// grades beside the screens would be one the mill never offers.
		if in.CoffeeForm == "green" {
			var hasMill bool
			if err := tx.QueryRow(ctx, `SELECT has_dry_mill FROM organizations WHERE id = $1`, p.OrgID).Scan(&hasMill); err != nil {
				return err
			}
			if hasMill {
				return httpx.FieldErr("coffee_form", "green coffee is sorted by screen: register screens at the dry mill.")
			}
		}
		id := ids.New()
		_, err := tx.Exec(ctx,
			`INSERT INTO coffee_grades (id, organization_id, coffee_type_id, coffee_form, code, name, description, sort_order)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, p.OrgID, *in.CoffeeTypeID, in.CoffeeForm, code, strings.TrimSpace(in.Name), optString(in.Description), in.SortOrder)
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("grade_exists", "This grade code already exists for this coffee type and form.")
		}
		if err != nil {
			return err
		}
		if out, err = scanGrade(tx.QueryRow(ctx, gradeSelect+` WHERE g.id = $1`, id)); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "grade.create",
			EntityType: "coffee_grade", EntityID: id, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) UpdateGrade(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateGradeInput, requestID string) (*Grade, error) {
	var out Grade
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE coffee_grades SET name = COALESCE($3, name), description = COALESCE($4, description),
			   sort_order = COALESCE($5, sort_order), status = COALESCE($6, status), updated_at = now()
			 WHERE id = $1 AND organization_id = $2`, id, p.OrgID, in.Name, in.Description, in.SortOrder, in.Status)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.ErrNotFound
		}
		if out, err = scanGrade(tx.QueryRow(ctx, gradeSelect+` WHERE g.id = $1`, id)); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "grade.update",
			EntityType: "coffee_grade", EntityID: id, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// ---------------------------------------------------------------------------
// HTTP
// ---------------------------------------------------------------------------

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterTenant: every member can read the catalog; grade.manage maintains it.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/coffee-types", httpx.Handle(h.listTypes))
	r.POST("/coffee-types", authz.RequireOrgWide("grade.manage"), httpx.Handle(h.createType))
	r.GET("/grades", httpx.Handle(h.listGrades))
	r.POST("/grades", authz.RequireOrgWide("grade.manage"), httpx.Handle(h.createGrade))
	r.PATCH("/grades/:id", authz.RequireOrgWide("grade.manage"), httpx.Handle(h.updateGrade))
}

func (h *Handler) listTypes(c *gin.Context) error {
	res, err := h.svc.ListTypes(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) createType(c *gin.Context) error {
	var in TypeInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CreateType(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) listGrades(c *gin.Context) error {
	var typeID *uuid.UUID
	if s := c.Query("coffee_type_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_coffee_type_id", "coffee_type_id must be a UUID.")
		}
		typeID = &id
	}
	res, err := h.svc.ListGrades(c.Request.Context(), authz.From(c), c.Query("coffee_form"), typeID)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) createGrade(c *gin.Context) error {
	var in GradeInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CreateGrade(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) updateGrade(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateGradeInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateGrade(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
