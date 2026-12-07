package stock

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
	r.GET("/stock/on-hand", authz.RequirePermission("stock.read"), httpx.Handle(h.onHand))
	r.GET("/stock/movements", authz.RequirePermission("stock.read"), httpx.Handle(h.movements))
	r.POST("/stock/in", authz.RequirePermission("stock.move"), httpx.Handle(h.in))
	r.POST("/stock/out", authz.RequirePermission("stock.move"), httpx.Handle(h.out))
	r.GET("/stock/out-requests", authz.RequirePermission("stock.read"), httpx.Handle(h.outRequests))
	r.POST("/stock/out-requests/:id/decision", authz.RequirePermission("stock.out.approve"), httpx.Handle(h.decideOut))
	r.POST("/stock/out-requests/:id/prices", authz.RequirePermission("stock.price.set"), httpx.Handle(h.setPrices))
	r.PUT("/stock/out-requests/:id/payment-terms", authz.RequirePermission("stock.read"), httpx.Handle(h.setTerms))
	r.POST("/stock/out-requests/:id/payments", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.paySale))
	r.POST("/stock/sale-payments/:id/void", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.voidPayment))
	r.GET("/stock/receivables", authz.RequirePermission("stock.read"), httpx.Handle(h.receivables))
	r.GET("/buyers", httpx.Handle(h.buyers))
	r.POST("/buyers", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.addBuyer))
	r.PATCH("/buyers/:id", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.changeBuyer))
	r.DELETE("/buyers/:id", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.removeBuyer))
	r.GET("/buyers/statement", httpx.Handle(h.statement))
	r.GET("/buyer-advances", httpx.Handle(h.advances))
	r.POST("/buyer-advances", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.recordAdvance))
	r.POST("/buyer-advances/:id/void", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.voidAdvance))
	r.POST("/buyer-advances/:id/refund", authz.RequirePermission("stock.payment.record"), httpx.Handle(h.refundAdvance))
	r.GET("/stock/buyers", authz.RequirePermission("stock.read"), httpx.Handle(h.stationBuyers))
	r.POST("/stock/buyers", authz.RequirePermission("stock.move"), httpx.Handle(h.saveBuyer))
	r.GET("/stock/carriers", authz.RequirePermission("stock.read"), httpx.Handle(h.carriers))
	r.POST("/stock/bagging", authz.RequirePermission("stock.move"), httpx.Handle(h.bag))
	r.GET("/stock/sales", authz.RequirePermission("stock.read"), httpx.Handle(h.sales))
	r.GET("/stock/counts", authz.RequirePermission("stock.read"), httpx.Handle(h.counts))
	r.POST("/stock/counts", authz.RequirePermission("stock.count"), httpx.Handle(h.count))
	r.POST("/stock/counts/:id/decision", authz.RequirePermission("stock.approve"), httpx.Handle(h.decide))
	r.GET("/stock/tolerance", authz.RequirePermission("stock.read"), httpx.Handle(h.getTolerance))
	r.PUT("/stock/tolerance", authz.RequireOrgWide("stock.tolerance.manage"), httpx.Handle(h.setTolerance))
}

func facilityQuery(c *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Query("facility_id"))
	if err != nil {
		return uuid.Nil, httpx.FieldErr("facility_id", "is required and must be a UUID.")
	}
	return id, nil
}

func (h *Handler) onHand(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	r, err := h.svc.OnHand(c.Request.Context(), authz.From(c), f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) movements(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	kind := c.Query("kind")
	if kind != "" && kind != "in" && kind != "out" && kind != "adjust" && kind != "convert" {
		return httpx.FieldErr("kind", "must be in, out, adjust or convert.")
	}
	list, err := h.svc.Movements(c.Request.Context(), authz.From(c), f, from, to, kind)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
	return nil
}

func (h *Handler) in(c *gin.Context) error {
	var in InInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.In(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, r)
	return nil
}

func (h *Handler) out(c *gin.Context) error {
	var in OutInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.Out(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, r)
	return nil
}

func (h *Handler) stationBuyers(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	list, err := h.svc.StationBuyers(c.Request.Context(), authz.From(c), f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
	return nil
}

func (h *Handler) saveBuyer(c *gin.Context) error {
	var in BuyerInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	b, err := h.svc.SaveBuyer(c.Request.Context(), authz.From(c), in)
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, b)
	return nil
}

func (h *Handler) addBuyer(c *gin.Context) error {
	var in struct {
		Name    string `json:"name" binding:"required,max=120"`
		Contact string `json:"contact" binding:"omitempty,max=120"`
	}
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	b, err := h.svc.AddBuyer(c.Request.Context(), authz.From(c), in.Name, in.Contact)
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, b)
	return nil
}

func (h *Handler) changeBuyer(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in BuyerChange
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	b, err := h.svc.ChangeBuyer(c.Request.Context(), authz.From(c), id, in)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, b)
	return nil
}

func (h *Handler) removeBuyer(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.RemoveBuyer(c.Request.Context(), authz.From(c), id); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) carriers(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	list, err := h.svc.Carriers(c.Request.Context(), authz.From(c), f)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
	return nil
}

func (h *Handler) bag(c *gin.Context) error {
	var in BagInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.Bag(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, r)
	return nil
}

func (h *Handler) sales(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	r, err := h.svc.Sales(c.Request.Context(), authz.From(c), f, from, to)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) counts(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	status := c.Query("status")
	if status != "" && status != "pending" && status != "accepted" && status != "rejected" {
		return httpx.FieldErr("status", "must be pending, accepted or rejected.")
	}
	list, err := h.svc.Counts(c.Request.Context(), authz.From(c), f, status, 200)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
	return nil
}

func (h *Handler) count(c *gin.Context) error {
	var in CountInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.Count(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, r)
	return nil
}

func (h *Handler) decide(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DecisionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.Decide(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) getTolerance(c *gin.Context) error {
	t, err := h.svc.GetTolerance(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, t)
	return nil
}

func (h *Handler) setTolerance(c *gin.Context) error {
	var in ToleranceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	t, err := h.svc.SetTolerance(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, t)
	return nil
}

// dayRange reads from and to as whole days (to is included), the last 30 days by default.
func dayRange(c *gin.Context) (from, to time.Time, err error) {
	today := time.Now().UTC().Truncate(24 * time.Hour)
	from, to = today.AddDate(0, 0, -29), today.AddDate(0, 0, 1)
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if raw := c.Query(name); raw != "" {
			d, perr := time.Parse("2006-01-02", raw)
			if perr != nil {
				return from, to, httpx.FieldErr(name, "must be a date such as 2026-11-26.")
			}
			if name == "to" {
				d = d.AddDate(0, 0, 1) // up to and including that day
			}
			*dst = d
		}
	}
	if to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		return from, to, httpx.FieldErr("to", "must be on or after from, within a year.")
	}
	return from, to, nil
}

func (h *Handler) outRequests(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	status := c.Query("status")
	if status != "" && status != "pending" && status != "approved" && status != "rejected" {
		return httpx.FieldErr("status", "must be pending, approved or rejected.")
	}
	items, err := h.svc.OutRequests(c.Request.Context(), authz.From(c), f, status, 0)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) decideOut(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in DecisionInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.DecideOut(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) setPrices(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in PricesInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.SetPrices(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) receivables(c *gin.Context) error {
	f, err := facilityQuery(c)
	if err != nil {
		return err
	}
	from, to, err := dayRange(c)
	if err != nil {
		return err
	}
	r, err := h.svc.Receivables(c.Request.Context(), authz.From(c), f, from, to, c.Query("status"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) paySale(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in SalePaymentInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, repeat, err := h.svc.PaySale(c.Request.Context(), authz.From(c), id, in, meta(c))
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

func (h *Handler) voidPayment(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in VoidInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.VoidPayment(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) advances(c *gin.Context) error {
	status := c.Query("status")
	if status != "" && status != "open" && status != "used" && status != "cancelled" {
		return httpx.FieldErr("status", "must be open, used or cancelled.")
	}
	items, err := h.svc.Advances(c.Request.Context(), authz.From(c), status, c.Query("buyer"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) recordAdvance(c *gin.Context) error {
	var in AdvanceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	a, repeat, err := h.svc.RecordAdvance(c.Request.Context(), authz.From(c), in, meta(c))
	if err != nil {
		return err
	}
	if repeat {
		c.JSON(http.StatusOK, a)
	} else {
		c.JSON(http.StatusCreated, a)
	}
	return nil
}

func (h *Handler) voidAdvance(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in AdvanceVoidInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	a, err := h.svc.VoidAdvance(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, a)
	return nil
}

func (h *Handler) refundAdvance(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in AdvanceRefundInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	a, err := h.svc.RefundAdvance(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, a)
	return nil
}

func (h *Handler) setTerms(c *gin.Context) error {
	id, err := httpx.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	var in TermsInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	r, err := h.svc.SetPaymentTerms(c.Request.Context(), authz.From(c), id, in, meta(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}

func (h *Handler) buyers(c *gin.Context) error {
	items, err := h.svc.Buyers(c.Request.Context(), authz.From(c), c.Query("search"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) statement(c *gin.Context) error {
	r, err := h.svc.Statement(c.Request.Context(), authz.From(c), c.Query("buyer"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, r)
	return nil
}
