package farmers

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

// RegisterTenant registers routes that run inside the active organization.
// Site-level checks (farmer.read/update at the farmer's home site) happen in the service.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/farmers", authz.RequirePermission("farmer.read"), httpx.Handle(h.list))
	r.POST("/farmers", authz.RequirePermission("farmer.create"), httpx.Handle(h.create))
	r.POST("/farmers/duplicate-check", authz.RequirePermission("farmer.create"), httpx.Handle(h.duplicateCheck))
	r.GET("/farmers/:id", authz.RequirePermission("farmer.read"), httpx.Handle(h.get))
	// farmer.create is here because the agent who registered a farmer may
	// correct what they collected; Update decides which of the two applies.
	r.PATCH("/farmers/:id", authz.RequireAny("farmer.update", "farmer.create"), httpx.Handle(h.update))
	r.POST("/farmers/:id/merge", authz.RequireOrgWide("farmer.merge"), httpx.Handle(h.merge))
	r.POST("/farmers/:id/consents", authz.RequirePermission("farmer.update"), httpx.Handle(h.recordConsent))
	r.POST("/farmers/:id/farms", authz.RequirePermission("farmer.update"), httpx.Handle(h.addFarm))
	r.PATCH("/farmers/:id/farms/:farmId", authz.RequirePermission("farmer.update"), httpx.Handle(h.updateFarm))

	r.GET("/farmer-groups", authz.RequirePermission("farmer.read"), httpx.Handle(h.listGroups))
	r.POST("/farmer-groups", authz.RequireOrgWide("farmer.update"), httpx.Handle(h.createGroup))
	r.PATCH("/farmer-groups/:id", authz.RequireOrgWide("farmer.update"), httpx.Handle(h.updateGroup))
}

func optUUIDQuery(c *gin.Context, name string) (*uuid.UUID, error) {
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

func (h *Handler) list(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := ListFilter{Search: c.Query("search"), Status: c.Query("status")}
	if f.FacilityID, err = optUUIDQuery(c, "facility_id"); err != nil {
		return err
	}
	if f.GroupID, err = optUUIDQuery(c, "group_id"); err != nil {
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
	var in CreateFarmerInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, created, err := h.svc.Create(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK // replay of an offline-generated id
	}
	c.JSON(status, res)
	return nil
}

func (h *Handler) duplicateCheck(c *gin.Context) error {
	var in DuplicateCheckInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CheckDuplicates(c.Request.Context(), authz.From(c), in)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"candidates": res})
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

func (h *Handler) update(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateFarmerInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Update(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) merge(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in MergeInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Merge(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) recordConsent(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ConsentInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.RecordConsent(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, gin.H{"consents": res})
	return nil
}

func (h *Handler) addFarm(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in FarmInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.AddFarm(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) updateFarm(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	farmID, err := httpx.ParamUUID(c, "farmId")
	if err != nil {
		return err
	}
	var in UpdateFarmInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateFarm(c.Request.Context(), authz.From(c), id, farmID, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) listGroups(c *gin.Context) error {
	res, err := h.svc.ListGroups(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) createGroup(c *gin.Context) error {
	var in GroupInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CreateGroup(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) updateGroup(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateGroupInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateGroup(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
