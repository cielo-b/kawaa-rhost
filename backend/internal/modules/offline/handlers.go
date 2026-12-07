package offline

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	// Each transaction type checks its own permission at the site (farmer.create,
	// transport.pickup, collection.create).
	r.POST("/sync/push", authz.RequireAny("collection.create", "farmer.create", "transport.pickup", "dispatch.create", "dispatch.receive"), httpx.Handle(h.push))
	r.GET("/sync/pull", authz.RequireAny(ScopePermissions...), httpx.Handle(h.pull))
}

func (h *Handler) push(c *gin.Context) error {
	var in PushInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Push(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) pull(c *gin.Context) error {
	limit, err := normalizeLimit(c.Query("limit"))
	if err != nil {
		return err
	}
	var deviceID *uuid.UUID
	if s := c.Query("device_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_device_id", "device_id must be a UUID.")
		}
		deviceID = &id
	}
	res, err := h.svc.Pull(c.Request.Context(), authz.From(c), deviceID, c.Query("cursor"), limit)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
