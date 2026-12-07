package collection

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/modules/transport"
	"kawaa/internal/platform/agentcash"
	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/geo"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
	"kawaa/internal/platform/siteaccess"
)

// Review reasons attached to deliveries that were accepted but need a human look.
const (
	ReasonPriceMismatch      = "price_mismatch"       // phone used a different price version than was in force
	ReasonAmountMismatch     = "amount_mismatch"      // phone's total differs from the server's
	ReasonFarmerMerged       = "farmer_merged"        // farmer was merged; delivery moved to the kept record
	ReasonFarmerNotActive    = "farmer_not_active"    // suspended or exited farmer
	ReasonAssignmentEnded    = "assignment_ended"     // agent was assigned when recording but not when syncing
	ReasonSyncedAfterClosed  = "synced_after_closing" // recorded while the site was open, synced after it closed
	ReasonRecordedWhenClosed = "recorded_while_closed"
	ReasonClockAhead         = "device_clock_ahead"
	ReasonRecordedLongAgo    = "recorded_long_ago"
	ReasonWeightVariance     = "weight_variance" // site weight differs from the pickup weight beyond tolerance
)

// ReadPermissions allow viewing deliveries at a site.
var ReadPermissions = []string{"collection.create", "collection.verify", "collection.reverse"}

type Line struct {
	LineNo        int        `json:"line_no"`
	GradeID       uuid.UUID  `json:"grade_id"`
	GradeCode     string     `json:"grade_code"`
	CoffeeForm    string     `json:"coffee_form"`
	GrossKg       string     `json:"gross_kg"`
	TareKg        string     `json:"tare_kg"`
	NetKg         string     `json:"net_kg"`
	Sacks         *int       `json:"sacks"`
	PriceID       uuid.UUID  `json:"price_id"`
	PriceVersion  int        `json:"price_version"`
	PricePerKg    string     `json:"price_per_kg"`
	Subtotal      string     `json:"subtotal"`
	DevicePriceID *uuid.UUID `json:"device_price_id"`
}

type Delivery struct {
	ID                 uuid.UUID  `json:"id"`
	ReceiptNumber      string     `json:"receipt_number"`
	SessionID          uuid.UUID  `json:"session_id"`
	FacilityID         uuid.UUID  `json:"facility_id"`
	FacilityCode       string     `json:"facility_code"`
	FarmerID           uuid.UUID  `json:"farmer_id"`
	FarmerNumber       string     `json:"farmer_number"`
	FarmerName         string     `json:"farmer_name"`
	RecordedByMemberID uuid.UUID  `json:"recorded_by_member_id"`
	DeviceID           *uuid.UUID `json:"device_id"`
	PaymentTerms       string     `json:"payment_terms"`
	CashPaidAtDelivery bool       `json:"cash_paid_at_delivery"`
	CashSource         *string    `json:"cash_source"`
	TransporterID      *uuid.UUID `json:"transporter_id"`
	PickupID           *uuid.UUID `json:"pickup_id"` // set when the delivery is a transporter handover
	Status             string     `json:"status"`
	ReviewReasons      []string   `json:"review_reasons"`
	DeviceRecordedAt   time.Time  `json:"device_recorded_at"`
	ServerReceivedAt   time.Time  `json:"server_received_at"`
	Location           *geo.Point `json:"location"`
	LocationAccuracyM  *float32   `json:"location_accuracy_m"`
	Currency           string     `json:"currency"`
	TotalNetKg         string     `json:"total_net_kg"`
	TotalAmount        string     `json:"total_amount"`
	DeviceTotalAmount  *string    `json:"device_total_amount"`
	Notes              *string    `json:"notes"`
	DecidedBy          *uuid.UUID `json:"decided_by"`
	DecidedAt          *time.Time `json:"decided_at"`
	DecisionReason     *string    `json:"decision_reason"`
	Lines              []Line     `json:"lines"`
}

const deliverySelect = `
SELECT d.id, d.receipt_number, d.session_id, d.facility_id, f.code, d.farmer_id, fa.farmer_number, fa.full_name,
       d.recorded_by_member_id, d.device_id, d.payment_terms, d.cash_paid_at_delivery, d.cash_source, d.transporter_id, d.pickup_id,
       d.status, d.review_reasons, d.device_recorded_at, d.server_received_at, d.latitude, d.longitude, d.location_accuracy_m,
       d.currency, d.total_net_kg::text, d.total_amount::text, d.device_total_amount::text, d.notes,
       d.decided_by, d.decided_at, d.decision_reason
  FROM deliveries d
  JOIN facilities f ON f.id = d.facility_id
  JOIN farmers fa ON fa.id = d.farmer_id`

func scanDelivery(r pgx.Row) (Delivery, error) {
	var d Delivery
	var lat, lng *float64
	err := r.Scan(&d.ID, &d.ReceiptNumber, &d.SessionID, &d.FacilityID, &d.FacilityCode, &d.FarmerID, &d.FarmerNumber, &d.FarmerName,
		&d.RecordedByMemberID, &d.DeviceID, &d.PaymentTerms, &d.CashPaidAtDelivery, &d.CashSource, &d.TransporterID, &d.PickupID,
		&d.Status, &d.ReviewReasons, &d.DeviceRecordedAt, &d.ServerReceivedAt, &lat, &lng, &d.LocationAccuracyM,
		&d.Currency, &d.TotalNetKg, &d.TotalAmount, &d.DeviceTotalAmount, &d.Notes, &d.DecidedBy, &d.DecidedAt, &d.DecisionReason)
	if lat != nil && lng != nil {
		d.Location = &geo.Point{Lat: *lat, Lng: *lng}
	}
	if d.ReviewReasons == nil {
		d.ReviewReasons = []string{}
	}
	d.Lines = []Line{}
	return d, err
}

func attachLines(ctx context.Context, tx pgx.Tx, ds []Delivery) error {
	if len(ds) == 0 {
		return nil
	}
	idx := map[uuid.UUID]int{}
	dids := make([]uuid.UUID, len(ds))
	for i, d := range ds {
		idx[d.ID] = i
		dids[i] = d.ID
	}
	rows, err := tx.Query(ctx,
		`SELECT l.delivery_id, l.line_no, l.grade_id, g.code, l.coffee_form, l.gross_kg::text, l.tare_kg::text, l.net_kg::text,
		        l.sacks, l.price_id, l.price_version, l.price_per_kg::text, l.subtotal::text, l.device_price_id
		   FROM delivery_lines l JOIN coffee_grades g ON g.id = l.grade_id
		  WHERE l.delivery_id = ANY ($1::uuid[]) ORDER BY l.delivery_id, l.line_no`, db.UUIDStrings(dids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var did uuid.UUID
		var l Line
		if err := rows.Scan(&did, &l.LineNo, &l.GradeID, &l.GradeCode, &l.CoffeeForm, &l.GrossKg, &l.TareKg, &l.NetKg,
			&l.Sacks, &l.PriceID, &l.PriceVersion, &l.PricePerKg, &l.Subtotal, &l.DevicePriceID); err != nil {
			return err
		}
		i := idx[did]
		ds[i].Lines = append(ds[i].Lines, l)
	}
	return rows.Err()
}

func loadDelivery(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, forUpdate bool) (*Delivery, error) {
	q := deliverySelect + ` WHERE d.id = $1 AND d.organization_id = $2`
	if forUpdate {
		q += ` FOR UPDATE OF d`
	}
	d, err := scanDelivery(tx.QueryRow(ctx, q, id, orgID))
	if err != nil {
		return nil, err
	}
	ds := []Delivery{d}
	if err := attachLines(ctx, tx, ds); err != nil {
		return nil, err
	}
	return &ds[0], nil
}

// ---------------------------------------------------------------------------
// Create
// ---------------------------------------------------------------------------

type LineInput struct {
	GradeID *uuid.UUID `json:"grade_id" binding:"required"`
	GrossKg string     `json:"gross_kg" binding:"required,max=20"`
	TareKg  string     `json:"tare_kg" binding:"max=20"`
	Sacks   *int       `json:"sacks" binding:"omitempty,gte=0,lte=1000"`
	// PriceID is the price the phone applied (from its downloaded price board).
	PriceID *uuid.UUID `json:"price_id"`
}

type CreateInput struct {
	// ID is the client transaction id; sending the same id again returns the
	// existing delivery (safe retry).
	ID                 *uuid.UUID  `json:"id"`
	SessionID          *uuid.UUID  `json:"session_id" binding:"required"`
	FacilityID         *uuid.UUID  `json:"facility_id" binding:"required"`
	FarmerID           *uuid.UUID  `json:"farmer_id" binding:"required"`
	ReceiptNumber      string      `json:"receipt_number" binding:"max=40"`
	PaymentTerms       string      `json:"payment_terms" binding:"omitempty,oneof=paid_now deferred"`
	CashPaidAtDelivery bool        `json:"cash_paid_at_delivery"`
	CashSource         string      `json:"cash_source" binding:"omitempty,oneof=cooperative_float agent_own"`
	TransporterID      *uuid.UUID  `json:"transporter_id"`
	PickupID           *uuid.UUID  `json:"pickup_id"`
	Lines              []LineInput `json:"lines" binding:"required,min=1,max=20,dive"`
	RecordedAt         *time.Time  `json:"recorded_at"`
	Location           *geo.Point  `json:"location"`
	LocationAccuracyM  *float32    `json:"location_accuracy_m" binding:"omitempty,gte=0"`
	DeviceTotalAmount  string      `json:"device_total_amount" binding:"max=20"`
	Notes              string      `json:"notes" binding:"max=500"`
}

// Source says where a delivery was recorded: a registered device (offline) or the web.
type Source struct {
	Device *Device
}

var receiptPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{2,39}$`)

type reasons []string

func (r *reasons) add(reason string) {
	for _, x := range *r {
		if x == reason {
			return
		}
	}
	*r = append(*r, reason)
}

// Create records a delivery. The server is authoritative: it applies the price
// that was approved at the moment of recording and recomputes every amount.
// Problems that can legitimately happen offline are accepted and flagged for
// review instead of rejected, so no farmer's delivery is ever lost.
// created=false means the id already existed (a retry).
func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateInput, src Source, m Meta) (*Delivery, bool, error) {
	if src.Device != nil && (in.ID == nil || strings.TrimSpace(in.ReceiptNumber) == "") {
		return nil, false, httpx.Unprocessable("offline_fields_required", "Deliveries from a device need an id and a receipt_number.")
	}
	terms := in.PaymentTerms
	if terms == "" {
		terms = "paid_now"
	}
	if in.CashPaidAtDelivery && (in.CashSource == "" || terms != "paid_now") {
		return nil, false, httpx.FieldErr("cash_source", "is required when cash was paid at delivery, and only for paid_now deliveries")
	}
	if !in.CashPaidAtDelivery && in.CashSource != "" {
		return nil, false, httpx.FieldErr("cash_source", "is only allowed when cash_paid_at_delivery is true")
	}

	var out *Delivery
	created := false
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if in.ID != nil {
			existing, err := loadDelivery(ctx, tx, p.OrgID, *in.ID, false)
			if err == nil {
				out = existing
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		now := time.Now()
		recordedAt := now
		if in.RecordedAt != nil {
			recordedAt = *in.RecordedAt
		}
		var why reasons
		if recordedAt.After(now.Add(5 * time.Minute)) {
			why.add(ReasonClockAhead)
		}
		if recordedAt.Before(now.Add(-30 * 24 * time.Hour)) {
			why.add(ReasonRecordedLongAgo)
		}
		facilityID := *in.FacilityID

		// Was the recorder allowed to collect at this site?
		if !p.Grants.HasAt("collection.create", facilityID) {
			var wasAssigned bool
			if err := tx.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM agent_assignments aa JOIN field_agents a ON a.id = aa.agent_id
				                 WHERE a.member_id = $1 AND aa.facility_id = $2 AND aa.started_at <= $3
				                   AND (aa.ended_at IS NULL OR aa.ended_at >= $3))`,
				p.MemberID, facilityID, recordedAt).Scan(&wasAssigned); err != nil {
				return err
			}
			if !wasAssigned {
				return httpx.Forbidden("not_assigned_to_site", "You are not allowed to collect coffee at this site.")
			}
			why.add(ReasonAssignmentEnded)
		}

		// Session and site status at the time of syncing.
		var sessionStatus, currency, facilityCode, siteStatus string
		var openedAt, closedAt *time.Time
		err := tx.QueryRow(ctx,
			`SELECT s.status, s.currency, f.code, ss.status, ss.opened_at, ss.closed_at
			   FROM coffee_sessions s
			   JOIN session_sites ss ON ss.session_id = s.id AND ss.facility_id = $3
			   JOIN facilities f ON f.id = ss.facility_id
			  WHERE s.id = $1 AND s.organization_id = $2`, *in.SessionID, p.OrgID, facilityID).
			Scan(&sessionStatus, &currency, &facilityCode, &siteStatus, &openedAt, &closedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("site_not_in_session", "This site is not part of the session.")
		}
		if err != nil {
			return err
		}
		late := siteStatus != "open" || (sessionStatus != "open" && sessionStatus != "closing_pending")
		if late {
			if closedAt != nil && !recordedAt.After(*closedAt) && (openedAt == nil || !recordedAt.Before(*openedAt)) {
				why.add(ReasonSyncedAfterClosed)
			} else {
				why.add(ReasonRecordedWhenClosed)
			}
		}

		// Farmer: follow merges so the delivery lands on the kept record.
		farmerID := *in.FarmerID
		var farmerStatus string
		var mergedInto *uuid.UUID
		err = tx.QueryRow(ctx, `SELECT status, merged_into_id FROM farmers WHERE id = $1 AND organization_id = $2`,
			farmerID, p.OrgID).Scan(&farmerStatus, &mergedInto)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("farmer_not_found", "The farmer does not exist (was the registration rejected?).")
		}
		if err != nil {
			return err
		}
		if mergedInto != nil {
			farmerID = *mergedInto
			why.add(ReasonFarmerMerged)
		} else if farmerStatus != "active" && farmerStatus != "pending_verification" {
			why.add(ReasonFarmerNotActive)
		}

		// Lines: weigh, then price as of the moment of recording.
		type lineRow struct {
			gradeID, priceID uuid.UUID
			form             string
			gross, tare, net money.Grams
			sacks            *int
			version          int
			price, subtotal  money.Cents
			devicePriceID    *uuid.UUID
		}
		lines := make([]lineRow, 0, len(in.Lines))
		var totalNet money.Grams
		var total money.Cents
		for i, li := range in.Lines {
			field := func(name string) string { return fmt.Sprintf("lines[%d].%s", i, name) }
			gross, err := money.ParseWeight(li.GrossKg)
			if err != nil {
				return httpx.FieldErr(field("gross_kg"), err.Error())
			}
			var tare money.Grams
			if strings.TrimSpace(li.TareKg) != "" {
				if tare, err = money.ParseWeight(li.TareKg); err != nil {
					return httpx.FieldErr(field("tare_kg"), err.Error())
				}
			}
			if gross <= tare {
				return httpx.FieldErr(field("gross_kg"), "must be greater than tare_kg")
			}
			var form, gradeStatus string
			err = tx.QueryRow(ctx, `SELECT coffee_form, status FROM coffee_grades WHERE id = $1 AND organization_id = $2`,
				*li.GradeID, p.OrgID).Scan(&form, &gradeStatus)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.FieldErr(field("grade_id"), "grade not found")
			}
			if err != nil {
				return err
			}
			var priceID uuid.UUID
			var version int
			var priceText string
			err = tx.QueryRow(ctx,
				`SELECT id, version, price_per_kg::text FROM coffee_prices
				  WHERE session_id = $1 AND facility_id = $2 AND grade_id = $3 AND payment_terms = $4
				    AND status = 'approved' AND effective_from <= $5
				  ORDER BY effective_from DESC, version DESC LIMIT 1`,
				*in.SessionID, facilityID, *li.GradeID, terms, recordedAt).Scan(&priceID, &version, &priceText)
			if errors.Is(err, pgx.ErrNoRows) {
				return &httpx.Error{Status: 422, Code: "no_approved_price",
					Detail:  "There was no approved price for this site, grade and payment terms when the delivery was recorded.",
					Details: map[string]any{"line": i, "grade_id": *li.GradeID, "payment_terms": terms}}
			}
			if err != nil {
				return err
			}
			price, _ := money.ParseAmount(priceText)
			net := gross - tare
			lr := lineRow{gradeID: *li.GradeID, priceID: priceID, form: form, gross: gross, tare: tare, net: net,
				sacks: li.Sacks, version: version, price: price, subtotal: money.PerKg(price, net, currency)}
			if li.PriceID != nil && *li.PriceID != priceID {
				lr.devicePriceID = li.PriceID
				why.add(ReasonPriceMismatch)
			}
			lines = append(lines, lr)
			totalNet += net
			total += lr.subtotal
		}

		var deviceTotal *string
		if strings.TrimSpace(in.DeviceTotalAmount) != "" {
			dt, err := money.ParseAmount(in.DeviceTotalAmount)
			if err != nil {
				return httpx.FieldErr("device_total_amount", err.Error())
			}
			v := dt.String()
			deviceTotal = &v
			if money.Round(dt, currency) != total {
				why.add(ReasonAmountMismatch)
			}
		}

		// Handover of a transporter pickup: re-weighed at the site, compared with the pickup weight.
		transporterID := in.TransporterID
		var handover *transport.Handover
		var variance transport.Variance
		if in.PickupID != nil {
			if handover, err = transport.ClaimPickup(ctx, tx, p.OrgID, *in.PickupID, *in.SessionID, facilityID); err != nil {
				return err
			}
			if handover.FarmerID != farmerID && handover.FarmerID != *in.FarmerID {
				return httpx.Unprocessable("pickup_farmer_mismatch", "This pickup slip belongs to another farmer.")
			}
			if transporterID != nil && *transporterID != handover.TransporterID {
				return httpx.Unprocessable("pickup_transporter_mismatch", "This pickup was carried by another transporter.")
			}
			transporterID = &handover.TransporterID
			variance = transport.CompareWeights(handover.PickupWeight, totalNet, handover.Limit)
			if variance.Flagged {
				why.add(ReasonWeightVariance)
			}
		}

		receipt := strings.ToUpper(strings.TrimSpace(in.ReceiptNumber))
		if receipt == "" {
			// Web deliveries get a server-issued number, e.g. S1-W000001.
			if receipt, err = siteaccess.NextCode(ctx, tx, p.OrgID, "receipt-web:"+facilityCode, facilityCode+"-W", 6); err != nil {
				return err
			}
		} else if !receiptPattern.MatchString(receipt) {
			return httpx.FieldErr("receipt_number", "must be 3-40 letters, digits and dashes")
		}

		id := ids.New()
		if in.ID != nil {
			id = *in.ID
		}
		status := "recorded"
		if late {
			status = "late_pending"
		}
		var deviceID *uuid.UUID
		if src.Device != nil {
			deviceID = &src.Device.ID
		}
		var lat, lng *float64
		if in.Location != nil {
			lat, lng = &in.Location.Lat, &in.Location.Lng
		}
		var cashSource *string
		if in.CashPaidAtDelivery {
			cashSource = &in.CashSource
		}
		if why == nil {
			why = reasons{}
		}
		if in.CashPaidAtDelivery && in.CashSource == agentcash.CooperativeFloat {
			if err := agentcash.RequireFloat(ctx, tx, p.OrgID, p.MemberID, *in.SessionID, currency, total); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO deliveries (id, organization_id, session_id, facility_id, farmer_id, recorded_by_member_id, device_id,
			   receipt_number, payment_terms, cash_paid_at_delivery, cash_source, transporter_id, status, review_reasons,
			   device_recorded_at, latitude, longitude, location_accuracy_m, currency, total_net_kg, total_amount,
			   device_total_amount, notes, pickup_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19,
			         $20::numeric, $21::numeric, $22::numeric, $23, $24)`,
			id, p.OrgID, *in.SessionID, facilityID, farmerID, p.MemberID, deviceID,
			receipt, terms, in.CashPaidAtDelivery, cashSource, transporterID, status, []string(why),
			recordedAt, lat, lng, in.LocationAccuracyM, currency, totalNet.String(), total.String(),
			deviceTotal, optString(in.Notes), in.PickupID)
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("receipt_number_taken", "Another delivery already has receipt number "+receipt+".")
		}
		if err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(ctx,
				`INSERT INTO delivery_lines (id, organization_id, delivery_id, line_no, grade_id, coffee_form, gross_kg, tare_kg, net_kg,
				   sacks, price_id, price_version, price_per_kg, subtotal, device_price_id)
				 VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10, $11, $12, $13::numeric, $14::numeric, $15)`,
				ids.New(), p.OrgID, id, i+1, l.gradeID, l.form, l.gross.String(), l.tare.String(), l.net.String(),
				l.sacks, l.priceID, l.version, l.price.String(), l.subtotal.String(), l.devicePriceID); err != nil {
				return err
			}
		}
		if handover != nil {
			if err := transport.RecordHandover(ctx, tx, p.OrgID, handover, id, totalNet, variance); err != nil {
				return err
			}
		}
		// What the agent earns on this delivery, at today's rate.
		if err := accrueCommission(ctx, tx, p.OrgID, *in.SessionID, facilityID, id, p.MemberID, totalNet, currency); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "delivery.create",
			EntityType: "delivery", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"receipt_number": receipt, "total_amount": total.Format(currency), "total_net_kg": totalNet.String(),
				"status": status, "review_reasons": why, "device_id": deviceID}}); err != nil {
			return err
		}
		out, err = loadDelivery(ctx, tx, p.OrgID, id, false)
		if err != nil {
			return err
		}
		if !late { // a late one is posted when somebody accepts it
			if err := postDelivery(ctx, tx, p, out); err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// ---------------------------------------------------------------------------
// Read
// ---------------------------------------------------------------------------

func canRead(p *authz.Principal, facilityID uuid.UUID) bool {
	for _, perm := range ReadPermissions {
		if p.Grants.HasAt(perm, facilityID) {
			return true
		}
	}
	return false
}

func (s *Service) Get(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Delivery, error) {
	var out *Delivery
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		d, err := loadDelivery(ctx, tx, p.OrgID, id, false)
		if err != nil {
			return err
		}
		if !canRead(p, d.FacilityID) {
			return httpx.ErrNotFound
		}
		out = d
		return nil
	})
	return out, err
}

type ListFilter struct {
	SessionID, FacilityID, FarmerID *uuid.UUID
	Status                          string
	NeedsReview                     bool
	From, To                        *time.Time
}

func (s *Service) List(ctx context.Context, p *authz.Principal, f ListFilter, page httpx.Page) (httpx.List[Delivery], error) {
	all, allowed := p.Grants.FacilityScopeAny(ReadPermissions...)
	var items []Delivery
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, deliverySelect+`
		  WHERE d.organization_id = $1 AND ($2::bool OR d.facility_id = ANY ($3::uuid[]))
		    AND ($4::uuid IS NULL OR d.session_id = $4) AND ($5::uuid IS NULL OR d.facility_id = $5)
		    AND ($6::uuid IS NULL OR d.farmer_id = $6) AND ($7::text = '' OR d.status = $7)
		    AND (NOT $8 OR d.status = 'late_pending' OR (d.status = 'recorded' AND d.review_reasons <> '{}'))
		    AND ($9::timestamptz IS NULL OR d.device_recorded_at >= $9) AND ($10::timestamptz IS NULL OR d.device_recorded_at < $10)
		    AND ($11::uuid IS NULL OR d.id < $11)
		  ORDER BY d.id DESC LIMIT $12`,
			p.OrgID, all, db.UUIDStrings(allowed), f.SessionID, f.FacilityID, f.FarmerID, f.Status, f.NeedsReview,
			f.From, f.To, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		if items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Delivery, error) { return scanDelivery(r) }); err != nil {
			return err
		}
		return attachLines(ctx, tx, items)
	})
	return httpx.NewList(items, page.Limit, func(d Delivery) uuid.UUID { return d.ID }), err
}

// ---------------------------------------------------------------------------
// Workflow: verify, late decisions, reversal
// ---------------------------------------------------------------------------

type VerifyInput struct {
	// AcknowledgeReview confirms the review reasons were checked.
	AcknowledgeReview bool   `json:"acknowledge_review"`
	Note              string `json:"note" binding:"max=500"`
}

type DecisionInput struct {
	Decision string `json:"decision" binding:"required,oneof=accept void"`
	Reason   string `json:"reason" binding:"required,min=3,max=500"`
}

type ReasonInput struct {
	Reason string `json:"reason" binding:"required,min=3,max=500"`
}

func (s *Service) workflow(ctx context.Context, p *authz.Principal, id uuid.UUID, perm, action string, m Meta,
	fn func(tx pgx.Tx, d *Delivery) (status, reason string, err error)) (*Delivery, error) {
	var out *Delivery
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		d, err := loadDelivery(ctx, tx, p.OrgID, id, true)
		if err != nil {
			return err
		}
		if !canRead(p, d.FacilityID) {
			return httpx.ErrNotFound
		}
		if !p.Grants.HasAt(perm, d.FacilityID) {
			return httpx.Forbidden("permission_denied", "You do not have "+perm+" at this site.")
		}
		status, reason, err := fn(tx, d)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE deliveries SET status = $2, decided_by = $3, decided_at = now(), decision_reason = $4 WHERE id = $1`,
			id, status, p.UserID, optString(reason)); err != nil {
			return err
		}
		if status == "reversed" || status == "voided" {
			if err := cancelCommission(ctx, tx, p.OrgID, p.UserID, id); err != nil {
				return err
			}
		}
		if d.Status == "late_pending" && status == "recorded" {
			if err := postDelivery(ctx, tx, p, d); err != nil {
				return err
			}
		}
		if status == "reversed" {
			if err := ledger.ReverseActive(ctx, tx, p.OrgID, p.UserID, "delivery", id, day(time.Now()), reason); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action,
			EntityType: "delivery", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"status_before": d.Status, "status_after": status, "reason": reason}}); err != nil {
			return err
		}
		out, err = loadDelivery(ctx, tx, p.OrgID, id, false)
		return err
	})
	return out, err
}

// Verify confirms a recorded delivery. The person who recorded it cannot verify it.
func (s *Service) Verify(ctx context.Context, p *authz.Principal, id uuid.UUID, in VerifyInput, m Meta) (*Delivery, error) {
	return s.workflow(ctx, p, id, "collection.verify", "delivery.verify", m, func(tx pgx.Tx, d *Delivery) (string, string, error) {
		if d.Status != "recorded" {
			return "", "", httpx.Conflict("invalid_status", "Only recorded deliveries can be verified (this one is "+d.Status+").")
		}
		if d.RecordedByMemberID == p.MemberID {
			return "", "", httpx.Forbidden("four_eyes_required", "Someone other than the recorder must verify a delivery.")
		}
		if len(d.ReviewReasons) > 0 && !in.AcknowledgeReview {
			return "", "", &httpx.Error{Status: 409, Code: "review_acknowledgement_required",
				Detail:  "This delivery was flagged for review. Check the reasons and resend with acknowledge_review=true.",
				Details: map[string]any{"review_reasons": d.ReviewReasons}}
		}
		return "verified", in.Note, nil
	})
}

// DecideLate accepts or voids a delivery that arrived after its site closed.
func (s *Service) DecideLate(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (*Delivery, error) {
	return s.workflow(ctx, p, id, "collection.verify", "delivery.late_"+in.Decision, m, func(tx pgx.Tx, d *Delivery) (string, string, error) {
		if d.Status != "late_pending" {
			return "", "", httpx.Conflict("invalid_status", "This delivery is not waiting for a late decision.")
		}
		if in.Decision == "accept" {
			return "recorded", in.Reason, nil
		}
		return "voided", in.Reason, nil
	})
}

// Reverse undoes a recorded or verified delivery. Financial reversal entries
// are posted by the finance module.
func (s *Service) Reverse(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, m Meta) (*Delivery, error) {
	return s.workflow(ctx, p, id, "collection.reverse", "delivery.reverse", m, func(tx pgx.Tx, d *Delivery) (string, string, error) {
		if d.Status != "recorded" && d.Status != "verified" {
			return "", "", httpx.Conflict("invalid_status", "Only recorded or verified deliveries can be reversed.")
		}
		return "reversed", in.Reason, nil
	})
}
