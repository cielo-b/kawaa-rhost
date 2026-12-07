package pricing

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"kawaa/internal/platform/approval"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func meta(c *gin.Context) Meta { return Meta{RequestID: httpx.RequestID(c)} }

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.POST("/sessions/:id/prices", authz.RequirePermission("pricing.create"), httpx.Handle(h.propose))
	r.GET("/sessions/:id/prices", authz.RequirePermission("pricing.view"), httpx.Handle(h.list))
	r.GET("/sessions/:id/price-board", authz.RequirePermission("pricing.view"), httpx.Handle(h.board))
	r.POST("/sessions/:id/reference-prices", authz.RequireOrgWide("pricing.create"), httpx.Handle(h.addReference))
	r.GET("/sessions/:id/reference-prices", authz.RequirePermission("pricing.view"), httpx.Handle(h.listReferences))
	r.GET("/prices/lookup", authz.RequirePermission("pricing.view"), httpx.Handle(h.lookup))
	r.GET("/prices/approvers", authz.RequirePermission("pricing.view"), httpx.Handle(h.approvers))
	r.POST("/prices/approve", authz.RequireOrgWide("pricing.approve"), httpx.Handle(h.decide(approval.Approve)))
	r.POST("/prices/reject", authz.RequireOrgWide("pricing.approve"), httpx.Handle(h.decide(approval.Reject)))
	r.POST("/prices/withdraw", authz.RequirePermission("pricing.create"), httpx.Handle(h.decide(approval.Withdraw)))
}

// QueryTime parses an optional RFC 3339 query parameter, defaulting to now.
func QueryTime(c *gin.Context, name string) (time.Time, error) {
	s := c.Query(name)
	if s == "" {
		return time.Now(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return t, httpx.BadRequest("invalid_"+name, name+" must be an RFC 3339 timestamp, e.g. 2026-11-13T08:00:00Z.")
	}
	return t, nil
}

// QueryUUID parses an optional UUID query parameter.
func QueryUUID(c *gin.Context, name string, required bool) (*uuid.UUID, error) {
	s := c.Query(name)
	if s == "" {
		if required {
			return nil, httpx.BadRequest("missing_"+name, name+" is required.")
		}
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, httpx.BadRequest("invalid_"+name, name+" must be a UUID.")
	}
	return &id, nil
}

func (h *Handler) propose(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ProposeInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Propose(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, gin.H{"items": res})
	return nil
}

// approvers lists who can approve a proposed price or transport rate, with their phones, so whoever is
// waiting can call them. A proposer cannot approve their own; the client leaves them out by created_by.
func (h *Handler) approvers(c *gin.Context) error {
	res, err := h.svc.Approvers(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) list(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	f := ListFilter{Status: c.Query("status")}
	if f.FacilityID, err = QueryUUID(c, "facility_id", false); err != nil {
		return err
	}
	if f.GradeID, err = QueryUUID(c, "grade_id", false); err != nil {
		return err
	}
	res, err := h.svc.List(c.Request.Context(), authz.From(c), id, f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) board(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	at, err := QueryTime(c, "at")
	if err != nil {
		return err
	}
	res, err := h.svc.Board(c.Request.Context(), authz.From(c), id, at)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) lookup(c *gin.Context) error {
	sessionID, err := QueryUUID(c, "session_id", true)
	if err != nil {
		return err
	}
	facilityID, err := QueryUUID(c, "facility_id", true)
	if err != nil {
		return err
	}
	gradeID, err := QueryUUID(c, "grade_id", true)
	if err != nil {
		return err
	}
	terms := c.DefaultQuery("payment_terms", "paid_now")
	if terms != "paid_now" && terms != "deferred" {
		return httpx.BadRequest("invalid_payment_terms", "payment_terms must be paid_now or deferred.")
	}
	at, err := QueryTime(c, "at")
	if err != nil {
		return err
	}
	res, err := h.svc.Lookup(c.Request.Context(), authz.From(c), *sessionID, *facilityID, *gradeID, terms, at)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) decide(action string) func(c *gin.Context) error {
	return func(c *gin.Context) error {
		var in approval.Input
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.Decide(c.Request.Context(), authz.From(c), action, in, meta(c))
		if err != nil {
			return err
		}
		c.JSON(http.StatusOK, gin.H{"items": res})
		return nil
	}
}

func (h *Handler) addReference(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ReferenceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.AddReference(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) listReferences(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.ListReferences(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}
