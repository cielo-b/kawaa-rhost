package collection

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

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	// A station's labour clerk or storekeeper signs in on the phone too, and every sign-in
	// registers the phone, though they send no collections: labour.read or stock.read is
	// enough to be a known device.
	r.POST("/devices/register", authz.RequireAny("collection.create", "farmer.create", "transport.pickup", "dispatch.create", "dispatch.receive", "labour.read", "stock.read"), httpx.Handle(h.registerDevice))
	r.GET("/devices", authz.RequireOrgWide("member.read"), httpx.Handle(h.listDevices))
	r.POST("/devices/:id/revoke", authz.RequireOrgWide("member.manage"), httpx.Handle(h.revokeDevice))

	// An agent's phone getting its own receipts and debts back.
	r.GET("/me/deliveries", authz.RequireAny("collection.create"), httpx.Handle(h.history))
	r.GET("/deliveries", authz.RequireAny(ReadPermissions...), httpx.Handle(h.list))
	r.POST("/deliveries", authz.RequireAny("collection.create"), httpx.Handle(h.create))
	r.GET("/deliveries/:id", authz.RequireAny(ReadPermissions...), httpx.Handle(h.get))
	r.POST("/deliveries/:id/verify", authz.RequirePermission("collection.verify"), httpx.Handle(h.verify))
	r.POST("/deliveries/:id/late-decision", authz.RequirePermission("collection.verify"), httpx.Handle(h.lateDecision))
	r.POST("/deliveries/:id/reverse", authz.RequirePermission("collection.reverse"), httpx.Handle(h.reverse))
}

func (h *Handler) registerDevice(c *gin.Context) error {
	var in RegisterDeviceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.RegisterDevice(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) history(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	res, err := h.svc.History(c.Request.Context(), authz.From(c), page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) listDevices(c *gin.Context) error {
	res, err := h.svc.ListDevices(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) revokeDevice(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.RevokeDevice(c.Request.Context(), authz.From(c), id, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func queryUUID(c *gin.Context, name string) (*uuid.UUID, error) {
	s := c.Query(name)
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, httpx.BadRequest("invalid_"+name, name+" must be a UUID.")
	}
	return &id, nil
}

func queryTime(c *gin.Context, name string) (*time.Time, error) {
	s := c.Query(name)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, httpx.BadRequest("invalid_"+name, name+" must be an RFC 3339 timestamp.")
	}
	return &t, nil
}

func (h *Handler) list(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := ListFilter{Status: c.Query("status"), NeedsReview: c.Query("needs_review") == "true"}
	for name, dst := range map[string]**uuid.UUID{"session_id": &f.SessionID, "facility_id": &f.FacilityID, "farmer_id": &f.FarmerID} {
		if *dst, err = queryUUID(c, name); err != nil {
			return err
		}
	}
	if f.From, err = queryTime(c, "from"); err != nil {
		return err
	}
	if f.To, err = queryTime(c, "to"); err != nil {
		return err
	}
	res, err := h.svc.List(c.Request.Context(), authz.From(c), f, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) create(c *gin.Context) error {
	var in CreateInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, created, err := h.svc.Create(c.Request.Context(), authz.From(c), in, Source{}, meta(c))
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	c.JSON(status, res)
	return nil
}

func (h *Handler) get(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.Get(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) verify(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in VerifyInput
	if c.Request.ContentLength != 0 {
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
	}
	res, err := h.svc.Verify(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) lateDecision(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DecisionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.DecideLate(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) reverse(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ReasonInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Reverse(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
