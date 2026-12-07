package agents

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

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/agents", authz.RequirePermission("agent.read"), httpx.Handle(h.list))
	r.POST("/agents", authz.RequireOrgWide("agent.manage"), httpx.Handle(h.create))
	r.GET("/agents/:id", authz.RequirePermission("agent.read"), httpx.Handle(h.get))
	r.PATCH("/agents/:id", authz.RequireOrgWide("agent.manage"), httpx.Handle(h.update))
	r.POST("/agents/:id/assignments", authz.RequireOrgWide("agent.manage"), httpx.Handle(h.assign))
	r.POST("/agents/:id/assignments/:assignmentId/end", authz.RequireOrgWide("agent.manage"), httpx.Handle(h.endAssignment))
	r.PUT("/agents/:id/delivery-stations", authz.RequireOrgWide("agent.manage"), httpx.Handle(h.deliveryStations))

	// Agent money: the float they hold, their own money in the coffee, their commission.
	r.GET("/agent-cash", authz.RequireAny(moneyPermissions...), httpx.Handle(h.positions))
	r.GET("/agents/:id/cash", authz.RequireAny(moneyPermissions...), httpx.Handle(h.position))
	r.POST("/agents/:id/cash-floats", authz.RequirePermission("cash.float.issue"), httpx.Handle(h.issueFloat))
	r.POST("/agents/:id/settlements", authz.RequirePermission("payment.create"), httpx.Handle(h.settle))
	r.GET("/agent-settlements", authz.RequireAny("agent.read", "payment.create", "cash.reimburse.approve"), httpx.Handle(h.settlements))
	r.GET("/agent-settlements/:id", authz.RequireAny("agent.read", "payment.create", "cash.reimburse.approve"), httpx.Handle(h.statement))
	r.POST("/agent-settlements/:id/approve", authz.RequirePermission("cash.reimburse.approve"), h.decide("approve"))
	r.POST("/agent-settlements/:id/reject", authz.RequirePermission("cash.reimburse.approve"), h.decide("reject"))
	r.POST("/agent-settlements/:id/pay", authz.RequirePermission("payment.execute"), httpx.Handle(h.pay))
	// The field app asks for its own agent's money; no permission beyond being one.
	r.GET("/me/agent-cash", httpx.Handle(h.myPosition))
}

// sessionParam reads an optional ?session_id=, defaulting to the open season.
func sessionParam(c *gin.Context) (*uuid.UUID, error) {
	s := c.Query("session_id")
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, httpx.BadRequest("invalid_session_id", "session_id must be a UUID.")
	}
	return &id, nil
}

func (h *Handler) positions(c *gin.Context) error {
	sessionID, err := sessionParam(c)
	if err != nil {
		return err
	}
	var facilityID *uuid.UUID
	if s := c.Query("facility_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_facility_id", "facility_id must be a UUID.")
		}
		facilityID = &id
	}
	res, err := h.svc.Positions(c.Request.Context(), authz.From(c), sessionID, facilityID)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) position(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	sessionID, err := sessionParam(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Position(c.Request.Context(), authz.From(c), id, sessionID)
	if err != nil {
		return err
	}
	movements, err := h.svc.Movements(c.Request.Context(), authz.From(c), id, sessionID)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"money": res, "float_movements": movements})
	return nil
}

func (h *Handler) myPosition(c *gin.Context) error {
	sessionID, err := sessionParam(c)
	if err != nil {
		return err
	}
	res, err := h.svc.MyPosition(c.Request.Context(), authz.From(c), sessionID)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) issueFloat(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in FloatInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.IssueFloat(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) settle(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in SettleInput
	if err := httpx.BindOptionalJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Settle(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) settlements(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := SettlementFilter{Status: c.Query("status")}
	if f.SessionID, err = sessionParam(c); err != nil {
		return err
	}
	if s := c.Query("agent_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_agent_id", "agent_id must be a UUID.")
		}
		f.AgentID = &id
	}
	res, err := h.svc.Settlements(c.Request.Context(), authz.From(c), f, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) statement(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.Statement(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) decide(what string) gin.HandlerFunc {
	return httpx.Handle(func(c *gin.Context) error {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return err
		}
		var in DecisionInput
		if err := httpx.BindOptionalJSON(c, &in); err != nil {
			return err
		}
		p := authz.From(c)
		var res *Settlement
		if what == "approve" {
			res, err = h.svc.Approve(c.Request.Context(), p, id, in, meta(c))
		} else {
			res, err = h.svc.Reject(c.Request.Context(), p, id, in, meta(c))
		}
		if err != nil {
			return err
		}
		c.JSON(http.StatusOK, res)
		return nil
	})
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
	res, err := h.svc.Pay(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) list(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := ListFilter{Status: c.Query("status")}
	if s := c.Query("facility_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_facility_id", "facility_id must be a UUID.")
		}
		f.FacilityID = &id
	}
	res, err := h.svc.List(c.Request.Context(), authz.From(c), f, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) create(c *gin.Context) error {
	var in CreateAgentInput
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
	var in UpdateAgentInput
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

func (h *Handler) assign(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in AssignInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Assign(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) endAssignment(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	aid, err := httpx.ParamUUID(c, "assignmentId")
	if err != nil {
		return err
	}
	res, err := h.svc.EndAssignment(c.Request.Context(), authz.From(c), id, aid, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) deliveryStations(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DeliveryStationsInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.SetDeliveryStations(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
