package organizations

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

// RegisterAuthenticated registers routes that need a token but no active organization.
func (h *Handler) RegisterAuthenticated(r gin.IRoutes) {
	r.GET("/organizations", httpx.Handle(h.list))
	r.GET("/platform/organization-activity", authz.RequireAdminTier(), httpx.Handle(h.activity))
	r.POST("/organizations", authz.RequireAdminTier(), httpx.Handle(h.create))
	r.GET("/organizations/:id/regulator-access", authz.RequireAdminTier(), httpx.Handle(h.regulatorAccess))
	r.PUT("/organizations/:id/regulator-access", authz.RequireAdminTier(), httpx.Handle(h.setRegulatorAccess))
	r.PUT("/organizations/:id/details", authz.RequireAdminTier(), httpx.Handle(h.updateDetails))
	r.PATCH("/organizations/:id", authz.RequireAdminTier(), httpx.Handle(h.updateStatus))
}

// RegisterTenant registers routes that run inside the active organization.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	// The weight difference allowed before a weighing is flagged. Anybody who
	// works with the sites may read it; changing it is its own permission,
	// across the organization.
	// How many other people must approve a price. The cooperative's own administrator sets it.
	r.PUT("/price-approval", authz.RequireOrgWide("approval.manage"), httpx.Handle(h.setPriceApproval))
	r.GET("/weight-tolerance", authz.RequireAny("weight.tolerance.manage", "collection.verify", "facility.read"), httpx.Handle(h.weightTolerance))
	r.PUT("/weight-tolerance", authz.RequireOrgWide("weight.tolerance.manage"), httpx.Handle(h.setWeightTolerance))

	r.GET("/branches", authz.RequirePermission("facility.read"), httpx.Handle(h.listBranches))
	r.POST("/branches", authz.RequireOrgWide("facility.manage"), httpx.Handle(h.createBranch))
	r.GET("/branches/:id", authz.RequirePermission("facility.read"), httpx.Handle(h.getBranch))
	r.PATCH("/branches/:id", authz.RequireOrgWide("facility.manage"), httpx.Handle(h.updateBranch))

	r.GET("/facilities", authz.RequirePermission("facility.read"), httpx.Handle(h.listFacilities))
	r.POST("/facilities", authz.RequireOrgWide("facility.manage"), httpx.Handle(h.createFacility))
	r.GET("/facilities/:id", authz.RequirePermission("facility.read"), httpx.Handle(h.getFacility))
	r.PATCH("/facilities/:id", authz.RequireOrgWide("facility.manage"), httpx.Handle(h.updateFacility))
}

func (h *Handler) updateStatus(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateOrgInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateStatus(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) setPriceApproval(c *gin.Context) error {
	var in PriceApprovalInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.SetPriceApproval(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) listBranches(c *gin.Context) error {
	res, err := h.svc.ListBranches(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) getBranch(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.GetBranch(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) createBranch(c *gin.Context) error {
	var in BranchInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CreateBranch(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) updateBranch(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateBranchInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateBranch(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) list(c *gin.Context) error {
	res, err := h.svc.List(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) create(c *gin.Context) error {
	var in CreateOrgInput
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

func (h *Handler) listFacilities(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	res, err := h.svc.ListFacilities(c.Request.Context(), authz.From(c), FacilityFilter{Type: c.Query("type"), BranchID: c.Query("branch_id")}, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) getFacility(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.GetFacility(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) createFacility(c *gin.Context) error {
	var in CreateFacilityInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CreateFacility(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) updateFacility(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateFacilityInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateFacility(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) weightTolerance(c *gin.Context) error {
	res, err := h.svc.WeightTolerance(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) setWeightTolerance(c *gin.Context) error {
	var in WeightToleranceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.SetWeightTolerance(c.Request.Context(), authz.From(c), in, Meta{RequestID: httpx.RequestID(c)})
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) regulatorAccess(c *gin.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httpx.NotFound("regulator_not_found", "No such regulator.")
	}
	res, err := h.svc.RegulatorAccess(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	allowed, err := h.svc.CanSetPrices(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res, "can_set_prices": allowed})
	return nil
}

func (h *Handler) setRegulatorAccess(c *gin.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return httpx.NotFound("regulator_not_found", "No such regulator.")
	}
	var in struct {
		Items []RegulatorGrant `json:"items" binding:"max=500,dive"`
		// CanSetPrices is left as it is when absent.
		CanSetPrices *bool `json:"can_set_prices"`
	}
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if err := h.svc.SetRegulatorAccess(c.Request.Context(), authz.From(c), id, in.Items, in.CanSetPrices, meta(c)); err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": in.Items})
	return nil
}

func (h *Handler) updateDetails(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in UpdateDetailsInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.UpdateDetails(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
