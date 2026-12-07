package sessions

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta { return Meta{RequestID: httpx.RequestID(c)} }

// ReadPermissions are the permissions that allow viewing sessions.
var ReadPermissions = []string{"pricing.view", "session.create", "session.open", "session.close", "collection.create"}

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/sessions", authz.RequireAny(ReadPermissions...), httpx.Handle(h.list))
	r.POST("/sessions", authz.RequireOrgWide("session.create"), httpx.Handle(h.create))
	r.GET("/sessions/:id", authz.RequireAny(ReadPermissions...), httpx.Handle(h.get))
	r.PATCH("/sessions/:id", authz.RequireOrgWide("session.create"), httpx.Handle(h.update))
	r.POST("/sessions/:id/sites", authz.RequireOrgWide("session.create"), httpx.Handle(h.addSite))
	r.POST("/sessions/:id/open", authz.RequireOrgWide("session.open"), httpx.Handle(h.open))
	r.POST("/sessions/:id/sites/:facilityId/close", authz.RequirePermission("session.close"), httpx.Handle(h.closeSite))
	r.POST("/sessions/:id/sites/:facilityId/reopen", authz.RequirePermission("session.reopen"), httpx.Handle(h.reopenSite))
	r.POST("/sessions/:id/start-closing", authz.RequireOrgWide("session.close"), httpx.Handle(h.startClosing))
	r.POST("/sessions/:id/close", authz.RequireOrgWide("session.close"), httpx.Handle(h.close))
	r.POST("/sessions/:id/reopen", authz.RequireOrgWide("session.reopen"), httpx.Handle(h.reopen))
}

func respond(c *gin.Context, res *Session, err error) error {
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func ids2(c *gin.Context) (uuid.UUID, uuid.UUID, error) {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return id, uuid.Nil, err
	}
	fid, err := httpx.ParamUUID(c, "facilityId")
	return id, fid, err
}

func (h *Handler) list(c *gin.Context) error {
	res, err := h.svc.List(c.Request.Context(), authz.From(c), c.Query("status"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) create(c *gin.Context) error {
	var in CreateInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Create(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) get(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.Get(c.Request.Context(), authz.From(c), id)
	return respond(c, res, err)
}

func (h *Handler) update(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Update(c.Request.Context(), authz.From(c), id, in, meta(c))
	return respond(c, res, err)
}

func (h *Handler) addSite(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in SiteInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.AddSite(c.Request.Context(), authz.From(c), id, in, meta(c))
	return respond(c, res, err)
}

func (h *Handler) open(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.Open(c.Request.Context(), authz.From(c), id, meta(c))
	return respond(c, res, err)
}

func bindReason(c *gin.Context) (ReasonInput, error) {
	var in ReasonInput
	if c.Request.ContentLength == 0 {
		return in, nil
	}
	err := httpx.BindJSON(c, &in)
	return in, err
}

func (h *Handler) closeSite(c *gin.Context) error {
	id, fid, err := ids2(c)
	if err != nil {
		return err
	}
	in, err := bindReason(c)
	if err != nil {
		return err
	}
	res, err := h.svc.CloseSite(c.Request.Context(), authz.From(c), id, fid, in, meta(c))
	return respond(c, res, err)
}

func (h *Handler) reopenSite(c *gin.Context) error {
	id, fid, err := ids2(c)
	if err != nil {
		return err
	}
	in, err := bindReason(c)
	if err != nil {
		return err
	}
	res, err := h.svc.ReopenSite(c.Request.Context(), authz.From(c), id, fid, in, meta(c))
	return respond(c, res, err)
}

func (h *Handler) startClosing(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.StartClosing(c.Request.Context(), authz.From(c), id, meta(c))
	return respond(c, res, err)
}

func (h *Handler) close(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.Close(c.Request.Context(), authz.From(c), id, meta(c))
	return respond(c, res, err)
}

func (h *Handler) reopen(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	in, err := bindReason(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Reopen(c.Request.Context(), authz.From(c), id, in, meta(c))
	return respond(c, res, err)
}
