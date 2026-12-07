package transport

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
	r.GET("/transporters", authz.RequirePermission("transporter.read"), httpx.Handle(h.list))
	// Site-scoped on purpose: Create checks transporter.manage at each
	// facility_id, so a field agent registers transporters for their own site.
	r.POST("/transporters", authz.RequirePermission("transporter.manage"), httpx.Handle(h.create))
	r.GET("/transporters/:id", authz.RequirePermission("transporter.read"), httpx.Handle(h.get))
	// Site-scoped: Update lets the agent who registered a transporter correct
	// the details they collected, and keeps status and payout for the office.
	r.PATCH("/transporters/:id", authz.RequirePermission("transporter.manage"), httpx.Handle(h.update))
	r.POST("/transporters/:id/assignments", authz.RequireOrgWide("transporter.manage"), httpx.Handle(h.assign))
	r.POST("/transporters/:id/assignments/:assignmentId/end", authz.RequireOrgWide("transporter.manage"), httpx.Handle(h.endAssignment))

	r.POST("/sessions/:id/transport-rates", authz.RequireOrgWide("transport.rates.manage"), httpx.Handle(h.proposeRates))
	r.GET("/sessions/:id/transport-rates", authz.RequireAny("transporter.read", "transport.rates.manage"), httpx.Handle(h.listRates))
	r.GET("/transport-rates/lookup", authz.RequireAny("transporter.read", "transport.rates.manage"), httpx.Handle(h.lookupRate))
	r.POST("/transport-rates/approve", authz.RequireOrgWide("pricing.approve"), httpx.Handle(h.decideRates(approval.Approve)))
	r.POST("/transport-rates/reject", authz.RequireOrgWide("pricing.approve"), httpx.Handle(h.decideRates(approval.Reject)))
	r.POST("/transport-rates/withdraw", authz.RequireOrgWide("transport.rates.manage"), httpx.Handle(h.decideRates(approval.Withdraw)))

	// What a transporter has earned at a site, and the cash the agent hands them
	// for it: the agent pays in the field, out of the cooperative's float.
	r.GET("/transporters/:id/fees", authz.RequireAny("transporter.read", "collection.create", "transport.pay"), httpx.Handle(h.fees))
	r.POST("/transporters/:id/payments", authz.RequireAny("collection.create", "transport.pay"), httpx.Handle(h.payTransporter))

	r.POST("/pickups", authz.RequireAny("transport.pickup", "collection.create"), httpx.Handle(h.recordPickup))
	r.POST("/pickups/:id/cancel", authz.RequireAny("transport.handover", "collection.verify"), httpx.Handle(h.cancelPickup))
	r.GET("/transport-trips", authz.RequireAny("transporter.read", "transport.pickup"), httpx.Handle(h.listTrips))
	r.GET("/transport-trips/:id", authz.RequireAny("transporter.read", "transport.pickup"), httpx.Handle(h.getTrip))
	r.POST("/deliveries/:id/variance-decision", authz.RequirePermission("collection.verify"), httpx.Handle(h.decideVariance))

	// What a site has bought this season, which no single phone can add up.
	r.GET("/facilities/:id/coffee-stock", authz.RequireAny(stockPermissions...), httpx.Handle(h.stock))
	r.GET("/dispatches", authz.RequireAny(DispatchReadPermissions...), httpx.Handle(h.listDispatches))
	r.GET("/dispatches/:id", authz.RequireAny(DispatchReadPermissions...), httpx.Handle(h.getDispatch))
	r.POST("/dispatches/:id/receipt-correction", authz.RequirePermission("dispatch.correct"), httpx.Handle(h.correctDispatchReceipt))
	r.POST("/dispatches/:id/variance-decision", authz.RequirePermission("collection.verify"), httpx.Handle(h.decideDispatchVariance))
}

func (h *Handler) fees(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	optional := func(name string) (*uuid.UUID, error) {
		raw := c.Query(name)
		if raw == "" {
			return nil, nil
		}
		v, err := uuid.Parse(raw)
		if err != nil {
			return nil, httpx.BadRequest("invalid_"+name, name+" must be a UUID.")
		}
		return &v, nil
	}
	facilityID, err := optional("facility_id")
	if err != nil {
		return err
	}
	sessionID, err := optional("session_id")
	if err != nil {
		return err
	}
	res, err := h.svc.Fees(c.Request.Context(), authz.From(c), id, facilityID, sessionID)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) payTransporter(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in PayTransporterInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if in.ID == nil {
		generated := uuid.Must(uuid.NewV7())
		in.ID = &generated
	}
	res, created, err := h.svc.PayTransporter(c.Request.Context(), authz.From(c), id, in, nil, meta(c))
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

func (h *Handler) stock(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var sessionID *uuid.UUID
	if raw := c.Query("session_id"); raw != "" {
		v, err := uuid.Parse(raw)
		if err != nil {
			return httpx.BadRequest("invalid_session_id", "session_id must be a UUID.")
		}
		sessionID = &v
	}
	res, err := h.svc.Stock(c.Request.Context(), authz.From(c), id, sessionID)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) recordPickup(c *gin.Context) error {
	var in PickupInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, created, err := h.svc.RecordPickup(c.Request.Context(), authz.From(c), in, uuid.Must(uuid.NewV7()), time.Now(), nil, meta(c))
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

func (h *Handler) cancelPickup(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in CancelInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CancelPickup(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) listTrips(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := TripFilter{Status: c.Query("status")}
	for name, dst := range map[string]**uuid.UUID{"facility_id": &f.FacilityID, "transporter_id": &f.TransporterID} {
		if s := c.Query(name); s != "" {
			id, err := uuid.Parse(s)
			if err != nil {
				return httpx.BadRequest("invalid_"+name, name+" must be a UUID.")
			}
			*dst = &id
		}
	}
	res, err := h.svc.ListTrips(c.Request.Context(), authz.From(c), f, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) getTrip(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.GetTrip(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) decideVariance(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in VarianceDecisionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.DecideVariance(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) proposeRates(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in ProposeRatesInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.ProposeRates(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, gin.H{"items": res})
	return nil
}

func (h *Handler) listRates(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.ListRates(c.Request.Context(), authz.From(c), id, c.Query("status"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) lookupRate(c *gin.Context) error {
	q := RateQuery{CoffeeForm: c.Query("coffee_form"), Zone: c.Query("zone"), VehicleType: c.Query("vehicle_type"), Leg: c.Query("leg")}
	if s := c.Query("destination_facility_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_destination_facility_id", "destination_facility_id must be a UUID.")
		}
		q.Destination = &id
	}
	for name, dst := range map[string]*uuid.UUID{"session_id": &q.SessionID, "facility_id": &q.FacilityID} {
		id, err := uuid.Parse(c.Query(name))
		if err != nil {
			return httpx.BadRequest("invalid_"+name, name+" is required and must be a UUID.")
		}
		*dst = id
	}
	if q.CoffeeForm == "" {
		return httpx.BadRequest("missing_coffee_form", "coffee_form is required.")
	}
	q.At = time.Now()
	if s := c.Query("at"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return httpx.BadRequest("invalid_at", "at must be an RFC 3339 timestamp.")
		}
		q.At = t
	}
	res, err := h.svc.LookupRate(c.Request.Context(), authz.From(c), q)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) decideRates(action string) func(c *gin.Context) error {
	return func(c *gin.Context) error {
		var in approval.Input
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.DecideRates(c.Request.Context(), authz.From(c), action, in, meta(c))
		if err != nil {
			return err
		}
		c.JSON(http.StatusOK, gin.H{"items": res})
		return nil
	}
}

func (h *Handler) list(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := ListFilter{Status: c.Query("status"), Search: c.Query("search"), VehicleType: c.Query("vehicle_type")}
	if s := c.Query("facility_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return httpx.BadRequest("invalid_facility_id", "facility_id must be a UUID.")
		}
		f.FacilityID = &id
	}
	switch f.VehicleType {
	case "", "foot", "bicycle", "motorcycle", "car", "pickup", "truck":
	default:
		return httpx.BadRequest("invalid_vehicle_type", "vehicle_type must be foot, bicycle, motorcycle, car, pickup or truck.")
	}
	switch c.Query("has_login") {
	case "":
	case "true", "false":
		v := c.Query("has_login") == "true"
		f.HasLogin = &v
	default:
		return httpx.BadRequest("invalid_has_login", "has_login must be true or false.")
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
	res, created, err := h.svc.Create(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK // the same client-generated id, sent again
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

func (h *Handler) listDispatches(c *gin.Context) error {
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	f := DispatchFilter{Status: c.Query("status"), VarianceStatus: c.Query("variance_status")}
	for name, dst := range map[string]**uuid.UUID{"from_facility_id": &f.FromFacilityID, "to_facility_id": &f.ToFacilityID} {
		if s := c.Query(name); s != "" {
			id, err := uuid.Parse(s)
			if err != nil {
				return httpx.BadRequest("invalid_"+name, name+" must be a UUID.")
			}
			*dst = &id
		}
	}
	res, err := h.svc.ListDispatches(c.Request.Context(), authz.From(c), f, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) getDispatch(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.GetDispatch(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) decideDispatchVariance(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in VarianceDecisionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.DecideDispatchVariance(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) correctDispatchReceipt(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DispatchCorrectionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.CorrectDispatchReceipt(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
