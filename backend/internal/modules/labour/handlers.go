package labour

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

// The route checks only that the caller holds the permission somewhere; the
// service checks it at the station the request is about.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/labour/workers", authz.RequirePermission("labour.read"), httpx.Handle(h.workers))
	r.POST("/labour/workers", authz.RequirePermission("labour.worker.manage"), httpx.Handle(h.createWorker))
	r.PATCH("/labour/workers/:id", authz.RequirePermission("labour.worker.manage"), httpx.Handle(h.updateWorker))
	r.GET("/labour/days", authz.RequirePermission("labour.read"), httpx.Handle(h.sheet))
	r.PUT("/labour/attendance", authz.RequirePermission("labour.attendance.record"), httpx.Handle(h.record))
	r.POST("/labour/days/close", authz.RequirePermission("labour.close"), httpx.Handle(h.closeDay))
	r.POST("/labour/days/reopen", authz.RequirePermission("labour.close"), httpx.Handle(h.reopenDay))
	r.GET("/labour/attendance-range", authz.RequirePermission("labour.read"), httpx.Handle(h.attendance))
	r.GET("/labour/owed", authz.RequirePermission("labour.read"), httpx.Handle(h.owed))
	r.POST("/labour/payments", authz.RequirePermission("labour.pay"), httpx.Handle(h.pay))
	r.GET("/labour/payments", authz.RequirePermission("labour.read"), httpx.Handle(h.payments))
	r.GET("/labour/report", authz.RequirePermission("labour.read"), httpx.Handle(h.report))
}

func facilityQuery(c *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Query("facility_id"))
	if err != nil {
		return uuid.Nil, httpx.FieldErr("facility_id", "is required and must be a UUID.")
	}
	return id, nil
}

func (h *Handler) workers(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	list, err := h.svc.ListWorkers(c.Request.Context(), authz.From(c), f, c.Query("status"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
	return nil
}

func (h *Handler) createWorker(c *gin.Context) error {
	var in WorkerInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	w, err := h.svc.CreateWorker(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, w)
	return nil
}

func (h *Handler) updateWorker(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in WorkerUpdate
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	w, err := h.svc.UpdateWorker(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, w)
	return nil
}

func (h *Handler) sheet(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	date := c.Query("date")
	if date == "" {
		date = time.Now().UTC().Format(dateLayout)
	}
	day, err := h.svc.Sheet(c.Request.Context(), authz.From(c), f, date)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, day)
	return nil
}

func (h *Handler) record(c *gin.Context) error {
	var in AttendanceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	a, err := h.svc.Record(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	// Null when a day was taken back.
	c.JSON(http.StatusOK, gin.H{"attendance": a})
	return nil
}

func (h *Handler) closeDay(c *gin.Context) error {
	var in DayInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if err := h.svc.Close(c.Request.Context(), authz.From(c), in, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) reopenDay(c *gin.Context) error {
	var in DayInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	if err := h.svc.Reopen(c.Request.Context(), authz.From(c), in, meta(c)); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) owed(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	list, err := h.svc.Owed(c.Request.Context(), authz.From(c), f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
	return nil
}

func (h *Handler) pay(c *gin.Context) error {
	var in PaymentInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	pay, err := h.svc.Pay(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, pay)
	return nil
}

func (h *Handler) payments(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	var from, to *time.Time
	for name, dst := range map[string]**time.Time{"from": &from, "to": &to} {
		if raw := c.Query(name); raw != "" {
			d, err := parseDate(name, raw)
			if err != nil {
				return err
			}
			*dst = &d
		}
	}
	list, err := h.svc.Payments(c.Request.Context(), authz.From(c), f, from, to, page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, list)
	return nil
}

func (h *Handler) report(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	today := time.Now().UTC().Format(dateLayout)
	from, to := c.DefaultQuery("from", today), c.DefaultQuery("to", today)
	r, err := h.svc.Report(c.Request.Context(), authz.From(c), f, from, to)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) attendance(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	today := time.Now().UTC().Format(dateLayout)
	from, to := c.DefaultQuery("from", today), c.DefaultQuery("to", today)
	r, err := h.svc.Range(c.Request.Context(), authz.From(c), f, from, to, c.Query("include_unpaid") == "true")
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}
