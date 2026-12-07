package farmerpay

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta { return Meta{RequestID: httpx.RequestID(c)} }

// Paying farmers is the whole cooperative's business, so the service checks the permissions org-wide.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/farmer-payments/owed", httpx.Handle(h.owing))
	r.GET("/farmer-payment-runs", httpx.Handle(h.list))
	r.POST("/farmer-payment-runs", authz.RequirePermission("payment.create"), httpx.Handle(h.create))
	r.GET("/farmer-payment-runs/:id", httpx.Handle(h.get))
	r.POST("/farmer-payment-runs/:id/approve", httpx.Handle(h.approve))
	r.POST("/farmer-payment-runs/:id/reject", httpx.Handle(h.reject))
	r.POST("/farmer-payment-runs/:id/cancel", httpx.Handle(h.cancel))
	r.POST("/farmer-payment-runs/:id/pay", authz.RequirePermission("payment.execute"), httpx.Handle(h.pay))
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

func (h *Handler) owing(c *gin.Context) error {
	session, err := optUUID(c, "session_id")
	if err != nil {
		return err
	}
	facility, err := optUUID(c, "facility_id")
	if err != nil {
		return err
	}
	items, err := h.svc.Owing(c.Request.Context(), authz.From(c), session, facility, c.Query("search"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) list(c *gin.Context) error {
	status := c.Query("status")
	switch status {
	case "", "pending_approval", "approved", "rejected", "paid", "cancelled":
	default:
		return httpx.FieldErr("status", "must be pending_approval, approved, rejected, paid or cancelled.")
	}
	items, err := h.svc.Runs(c.Request.Context(), authz.From(c), status)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) create(c *gin.Context) error {
	var in CreateInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, repeat, err := h.svc.Create(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	if repeat {
		c.JSON(http.StatusOK, r)
	} else {
		c.JSON(http.StatusCreated, r)
	}
	return nil
}

func (h *Handler) get(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	r, err := h.svc.Get(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) approve(c *gin.Context) error { return h.decideWith(c, h.svc.Approve) }
func (h *Handler) reject(c *gin.Context) error  { return h.decideWith(c, h.svc.Reject) }

func (h *Handler) decideWith(c *gin.Context, fn func(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (Run, error)) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DecisionInput
	if c.Request.ContentLength != 0 {
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
	}
	r, err := fn(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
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
	r, err := h.svc.Cancel(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) pay(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in PayInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.Pay(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}
