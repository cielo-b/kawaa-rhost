package expenses

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta { return Meta{RequestID: httpx.RequestID(c)} }

// Routes check only that the caller holds a permission somewhere; the service checks it at the site
// the expense belongs to.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/expenses", httpx.Handle(h.list))
	r.POST("/expenses", authz.RequirePermission("expense.record"), httpx.Handle(h.record))
	r.POST("/expenses/:id/decision", authz.RequirePermission("expense.approve"), httpx.Handle(h.decide))
	r.POST("/expenses/:id/cancel", authz.RequirePermission("expense.approve"), httpx.Handle(h.cancel))
	r.GET("/expense-categories", httpx.Handle(h.categories))
	r.POST("/expense-categories", authz.RequireOrgWide("expense.manage"), httpx.Handle(h.createCategory))
	r.POST("/expense-categories/starter", authz.RequireOrgWide("expense.manage"), httpx.Handle(h.addStarter))
	r.PATCH("/expense-categories/:id", authz.RequireOrgWide("expense.manage"), httpx.Handle(h.updateCategory))
	r.GET("/expense-settings", httpx.Handle(h.getSettings))
	r.PUT("/expense-settings", authz.RequireOrgWide("expense.manage"), httpx.Handle(h.setSettings))
	r.GET("/ledger/journal", authz.RequireOrgWide("ledger.view"), httpx.Handle(h.journal))
	r.GET("/ledger/trial-balance", authz.RequireOrgWide("ledger.view"), httpx.Handle(h.trialBalance))
}

// dayRange reads from and to as whole days (to is included), the last 30 days by default.
func dayRange(c *gin.Context) (from, to time.Time, err error) {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	from, to = today.AddDate(0, 0, -29), today.AddDate(0, 0, 1)
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if raw := c.Query(name); raw != "" {
			d, perr := time.Parse("2006-01-02", raw)
			if perr != nil {
				return from, to, httpx.FieldErr(name, "must be a date such as 2026-11-26.")
			}
			if name == "to" {
				d = d.AddDate(0, 0, 1)
			}
			*dst = d
		}
	}
	if to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		return from, to, httpx.FieldErr("to", "must be on or after from, within a year.")
	}
	return from, to, nil
}

func optUUID(c *gin.Context, name string) (*uuid.UUID, error) {
	raw := c.Query(name)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, httpx.FieldErr(name, "must be a UUID.")
	}
	return &id, nil
}

func (h *Handler) list(c *gin.Context) error {
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	f := ListFilter{Status: c.Query("status"), From: from, To: to}
	if f.Status != "" && f.Status != "pending" && f.Status != "approved" && f.Status != "rejected" && f.Status != "cancelled" {
		return httpx.FieldErr("status", "must be pending, approved, rejected or cancelled.")
	}
	if f.FacilityID, err = optUUID(c, "facility_id"); err != nil {
		return err
	}
	if f.CategoryID, err = optUUID(c, "category_id"); err != nil {
		return err
	}
	items, err := h.svc.List(c.Request.Context(), authz.From(c), f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) record(c *gin.Context) error {
	var in RecordInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	x, repeat, err := h.svc.Record(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	if repeat {
		c.JSON(http.StatusOK, x)
	} else {
		c.JSON(http.StatusCreated, x)
	}
	return nil
}

func (h *Handler) decide(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DecisionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	x, err := h.svc.Decide(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, x)
	return nil
}

func (h *Handler) cancel(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in CancelInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	x, err := h.svc.Cancel(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, x)
	return nil
}

func (h *Handler) categories(c *gin.Context) error {
	items, err := h.svc.Categories(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) createCategory(c *gin.Context) error {
	var in CategoryInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	x, err := h.svc.CreateCategory(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, x)
	return nil
}

func (h *Handler) updateCategory(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in CategoryPatch
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	x, err := h.svc.UpdateCategory(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, x)
	return nil
}

func (h *Handler) getSettings(c *gin.Context) error {
	x, err := h.svc.GetSettings(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, x)
	return nil
}

func (h *Handler) setSettings(c *gin.Context) error {
	var in SettingsInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	x, err := h.svc.SetSettings(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, x)
	return nil
}

func (h *Handler) trialBalance(c *gin.Context) error {
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	items, err := h.svc.TrialBalance(c.Request.Context(), authz.From(c), from, to)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) addStarter(c *gin.Context) error {
	items, err := h.svc.AddStarterCategories(c.Request.Context(), authz.From(c), meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) journal(c *gin.Context) error {
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	f := JournalFilter{From: from, To: to, Source: c.Query("source"), Search: c.Query("search")}
	if f.AccountID, err = optUUID(c, "account_id"); err != nil {
		return err
	}
	j, err := h.svc.Journal(c.Request.Context(), authz.From(c), f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, j)
	return nil
}
