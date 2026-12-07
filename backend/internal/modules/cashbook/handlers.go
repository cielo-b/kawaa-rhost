package cashbook

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta { return Meta{RequestID: httpx.RequestID(c)} }

// The cash book belongs to the whole cooperative, so the service checks the permissions org-wide; the
// routes only keep out people who hold nothing of it anywhere.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/cashbook", httpx.Handle(h.statement))
	r.GET("/cashbook/purposes", httpx.Handle(h.purposes))
	r.GET("/cashbook/entries", httpx.Handle(h.entries))
	r.POST("/cashbook/entries", authz.RequirePermission("cashbook.record"), httpx.Handle(h.record))
	r.POST("/cashbook/entries/:id/decision", authz.RequirePermission("expense.approve"), httpx.Handle(h.decide))
	r.POST("/cashbook/entries/:id/cancel", authz.RequirePermission("expense.approve"), httpx.Handle(h.cancel))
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

func (h *Handler) statement(c *gin.Context) error {
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	account := c.Query("account")
	if account == "" {
		account = "cash"
	}
	r, err := h.svc.Statement(c.Request.Context(), authz.From(c), account, from, to)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) purposes(c *gin.Context) error {
	items, err := h.svc.Purposes(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) entries(c *gin.Context) error {
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	status := c.Query("status")
	if status != "" && status != "pending" && status != "approved" && status != "rejected" && status != "cancelled" {
		return httpx.FieldErr("status", "must be pending, approved, rejected or cancelled.")
	}
	items, err := h.svc.Entries(c.Request.Context(), authz.From(c), status, from, to)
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
