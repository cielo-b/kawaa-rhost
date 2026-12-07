package transport

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
	"kawaa/internal/platform/siteaccess"
)

// Dispatches: a collection site sends its coffee to a washing station with a
// transporter, as one total weight. The station weighs it again, by grade
// (lines.go), without seeing the dispatched weight; a difference above the
// organization's tolerance is flagged for a manager. The transporter's fee uses the approved
// site-to-station rate on the station weight and is paid by the cooperative.

// DispatchReadPermissions may list and read dispatches (at the sending or receiving facility).
var DispatchReadPermissions = []string{"dispatch.create", "dispatch.receive", "collection.verify", "transporter.read"}

type Dispatch struct {
	ID               uuid.UUID  `json:"id"`
	SessionID        uuid.UUID  `json:"session_id"`
	FromFacilityID   uuid.UUID  `json:"from_facility_id"`
	FromFacilityName string     `json:"from_facility_name"`
	ToFacilityID     uuid.UUID  `json:"to_facility_id"`
	ToFacilityName   string     `json:"to_facility_name"`
	TransporterID    uuid.UUID  `json:"transporter_id"`
	TransporterName  string     `json:"transporter_name"`
	TransporterPhone *string    `json:"transporter_phone"`
	VehicleType      *string    `json:"vehicle_type"`
	CoffeeForm       string     `json:"coffee_form"`
	SlipNumber       string     `json:"slip_number"`
	Sacks            *int       `json:"sacks"`
	DispatchedKg     *string    `json:"dispatched_kg"` // hidden from the station until it has weighed the load
	DispatchedAt     time.Time  `json:"dispatched_at"`
	Notes            *string    `json:"notes"`
	Status           string     `json:"status"` // in_transit | received
	ReceivedKg       *string    `json:"received_kg"`
	ReceivedSacks    *int       `json:"received_sacks"`
	ReceivedAt       *time.Time `json:"received_at"`
	VarianceKg       *string    `json:"variance_kg"` // dispatched - received (positive = loss)
	VariancePercent  *string    `json:"variance_percent"`
	TolerancePercent *string    `json:"tolerance_percent"`
	VarianceStatus   *string    `json:"variance_status"` // within_tolerance | flagged | normal_loss | transporter_liable
	DecidedBy        *uuid.UUID `json:"decided_by"`
	DecidedAt        *time.Time `json:"decided_at"`
	DecisionReason   *string    `json:"decision_reason"`
	FeeAmount        *string    `json:"fee_amount"`
	FeeCurrency      *string    `json:"fee_currency"`
	FeeRateID        *uuid.UUID `json:"fee_rate_id"`
	FeeProblem       *string    `json:"fee_problem"` // why no fee was calculated, e.g. no_approved_rate
	CreatedAt        time.Time  `json:"created_at"`
	Lines            []LoadLine `json:"lines"` // the station's weight by grade; empty until then
	// The station weighed this load before the site's slip reached the server. While true the sent weight,
	// the slip number and the sacks are not the site's.
	ArrivalOnly bool `json:"arrival_only"`
}

const dispatchSelect = `
SELECT d.id, d.session_id, d.from_facility_id, ff.name, d.to_facility_id, tf.name, d.transporter_id, t.name, t.phone, d.vehicle_type,
       d.coffee_form, d.slip_number, d.sacks, CASE WHEN d.arrival_only THEN NULL ELSE d.dispatched_kg::text END, d.dispatched_at, d.notes, d.status, d.received_kg::text,
       d.received_sacks, d.received_at, CASE WHEN d.arrival_only THEN NULL ELSE d.variance_kg::text END,
       CASE WHEN d.arrival_only THEN NULL ELSE d.variance_percent::text END,
       CASE WHEN d.arrival_only THEN NULL ELSE d.tolerance_percent::text END, CASE WHEN d.arrival_only THEN NULL ELSE d.variance_status END,
       d.decided_by, d.decided_at, d.decision_reason, d.fee_amount::text, d.fee_currency, d.fee_rate_id, d.fee_problem, d.created_at,
       ` + LinesJSON + `, d.arrival_only
  FROM dispatches d
  JOIN facilities ff ON ff.id = d.from_facility_id
  JOIN facilities tf ON tf.id = d.to_facility_id
  JOIN transporters t ON t.id = d.transporter_id`

func loadDispatches(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]Dispatch, error) {
	rows, err := tx.Query(ctx, dispatchSelect+" WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Dispatch])
	if out == nil {
		out = []Dispatch{}
	}
	return out, err
}

func loadDispatch(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*Dispatch, error) {
	list, err := loadDispatches(ctx, tx, "d.id = $1 AND d.organization_id = $2", id, orgID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, httpx.ErrNotFound
	}
	return &list[0], nil
}

// atSource: the caller works with this load at the sending site (or manages it).
func atSource(p *authz.Principal, from uuid.UUID) bool {
	return p.Grants.HasAt("dispatch.create", from) || p.Grants.HasAt("collection.verify", from) ||
		p.Grants.HasAt("transporter.read", from)
}

// SeesSentWeight says whether the caller may be told what a load weighed when
// it left, and so the difference. The sending side always may. At the station
// nobody may before the load is weighed (blind weighing), and afterwards only
// with dispatch.view_difference, or collection.verify, whose holder has to
// decide on the difference.
func SeesSentWeight(p *authz.Principal, from, to uuid.UUID, status string) bool {
	if atSource(p, from) {
		return true
	}
	return status == "received" &&
		(p.Grants.HasAt("dispatch.view_difference", to) || p.Grants.HasAt("collection.verify", to))
}

// canSeeDispatch: whether the load is the caller's at all, and whether its sent
// weight and difference are.
func canSeeDispatch(p *authz.Principal, d *Dispatch) (visible, seesWeight bool) {
	atStation := p.Grants.HasAt("dispatch.receive", d.ToFacilityID) || p.Grants.HasAt("collection.verify", d.ToFacilityID)
	return atSource(p, d.FromFacilityID) || atStation, SeesSentWeight(p, d.FromFacilityID, d.ToFacilityID, d.Status)
}

// hideWeight removes the sent weight and everything it could be worked out from.
func hideWeight(d *Dispatch) {
	d.DispatchedKg, d.VarianceKg, d.VariancePercent = nil, nil, nil
	d.TolerancePercent, d.VarianceStatus, d.DecisionReason = nil, nil, nil
}

// ---------------------------------------------------------------------------
// Dispatch (agent at the collection site)
// ---------------------------------------------------------------------------

type DispatchInput struct {
	SessionID      *uuid.UUID `json:"session_id" binding:"required"`
	FromFacilityID *uuid.UUID `json:"from_facility_id" binding:"required"`
	ToFacilityID   *uuid.UUID `json:"to_facility_id" binding:"required"`
	TransporterID  *uuid.UUID `json:"transporter_id" binding:"required"`
	VehicleType    string     `json:"vehicle_type" binding:"omitempty,oneof=foot bicycle motorcycle car pickup truck"`
	CoffeeForm     string     `json:"coffee_form" binding:"omitempty,oneof=cherry wet_parchment dry_parchment green"`
	SlipNumber     string     `json:"slip_number" binding:"required,max=40"`
	Sacks          *int       `json:"sacks" binding:"omitempty,min=0,max=10000"`
	DispatchedKg   string     `json:"dispatched_kg" binding:"required,max=20"`
	Notes          string     `json:"notes" binding:"max=500"`
}

var dispatchSlipPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{2,39}$`)

// mayDeliverTo refuses a station that is not among those chosen for the agent sending the load.
// Somebody who is not an agent, or an agent with none chosen, may send to any.
func mayDeliverTo(ctx context.Context, tx pgx.Tx, orgID, memberID, station uuid.UUID) error {
	chosen, err := siteaccess.MemberDeliveryStations(ctx, tx, orgID, memberID)
	if err != nil {
		return err
	}
	if len(chosen) > 0 && !slices.Contains(chosen, station) {
		return httpx.Unprocessable("station_not_assigned", "You are not assigned to deliver to this washing station.")
	}
	return nil
}

// CreateDispatch records coffee leaving a collection site for a washing station.
// The id is the phone's client transaction id; sending it again returns the stored dispatch.
func (s *Service) CreateDispatch(ctx context.Context, p *authz.Principal, in DispatchInput, id uuid.UUID, at time.Time,
	deviceID *uuid.UUID, m Meta) (*Dispatch, bool, error) {
	if !p.Grants.HasAt("dispatch.create", *in.FromFacilityID) {
		return nil, false, httpx.Forbidden("not_assigned_to_site", "You are not allowed to send coffee from this site.")
	}
	weight, err := money.ParseWeight(in.DispatchedKg)
	if err != nil || weight <= 0 {
		return nil, false, httpx.FieldErr("dispatched_kg", "must be a weight in kg above zero, e.g. 640.5")
	}
	slip := strings.ToUpper(strings.TrimSpace(in.SlipNumber))
	if !dispatchSlipPattern.MatchString(slip) {
		return nil, false, httpx.FieldErr("slip_number", "must be 3-40 letters, digits and dashes")
	}
	form := in.CoffeeForm
	if form == "" {
		form = "cherry"
	}

	var out *Dispatch
	created, attached := false, false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if existing, err := loadDispatch(ctx, tx, p.OrgID, id); err == nil {
			out = existing
			return nil
		} else if !errors.Is(err, httpx.ErrNotFound) {
			return err
		}
		// Sent before, and attached to a load the station had already weighed.
		var attachedTo uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM dispatches WHERE organization_id = $1 AND slip_client_id = $2`, p.OrgID, id).Scan(&attachedTo)
		if err == nil {
			out, err = loadDispatch(ctx, tx, p.OrgID, attachedTo)
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var fromType string
		var inSession bool
		err = tx.QueryRow(ctx,
			`SELECT f.type, EXISTS (SELECT 1 FROM session_sites ss WHERE ss.session_id = $3 AND ss.facility_id = f.id)
			   FROM facilities f WHERE f.id = $1 AND f.organization_id = $2`, *in.FromFacilityID, p.OrgID, *in.SessionID).
			Scan(&fromType, &inSession)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && fromType != "collection_site") {
			return httpx.FieldErr("from_facility_id", "must be a collection site of this organization")
		}
		if err != nil {
			return err
		}
		if !inSession {
			return httpx.Unprocessable("site_not_in_session", "This site is not part of the session.")
		}
		var toType, toStatus string
		err = tx.QueryRow(ctx, `SELECT type, status FROM facilities WHERE id = $1 AND organization_id = $2`, *in.ToFacilityID, p.OrgID).
			Scan(&toType, &toStatus)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (toType != "washing_station" || toStatus != "active")) {
			return httpx.Unprocessable("not_a_washing_station", "The destination must be an active washing station.")
		}
		if err != nil {
			return err
		}
		var tStatus string
		var tVehicle *string
		err = tx.QueryRow(ctx, `SELECT status, vehicle_type FROM transporters WHERE id = $1 AND organization_id = $2`,
			*in.TransporterID, p.OrgID).Scan(&tStatus, &tVehicle)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("transporter_not_found", "The transporter does not exist.")
		}
		if err != nil {
			return err
		}
		if tStatus != "active" {
			return httpx.Unprocessable("transporter_not_active", "This transporter is not active.")
		}
		vehicle := tVehicle
		if in.VehicleType != "" {
			vehicle = &in.VehicleType
		}
		if err := requireWaiting(ctx, tx, p.OrgID, *in.FromFacilityID, *in.SessionID, weight); err != nil {
			return err
		}
		var memberID uuid.UUID = p.MemberID
		// The station may have weighed this load already, before the slip got here.
		if arrival, err := attachToArrival(ctx, tx, p, id, in, slip, weight, form, at, deviceID, memberID, vehicle); err != nil {
			return err
		} else if arrival != nil {
			out = arrival
			attached = true
			created = true
			return nil
		}
		// After the arrival check above: a load the station has already weighed is there, whatever was chosen.
		if err := mayDeliverTo(ctx, tx, p.OrgID, memberID, *in.ToFacilityID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO dispatches (id, organization_id, session_id, from_facility_id, to_facility_id, transporter_id, vehicle_type,
			   coffee_form, slip_number, sacks, dispatched_kg, dispatched_by_member_id, device_id, dispatched_at, notes)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::numeric, $12, $13, $14, $15)`,
			id, p.OrgID, *in.SessionID, *in.FromFacilityID, *in.ToFacilityID, *in.TransporterID, vehicle, form, slip, in.Sacks,
			weight.String(), memberID, deviceID, at, optString(in.Notes))
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("slip_number_taken", "Another dispatch already has slip number "+slip+".")
		}
		if err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "dispatch.create",
			EntityType: "dispatch", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"slip_number": slip, "dispatched_kg": weight.String(), "to_facility_id": *in.ToFacilityID,
				"transporter_id": *in.TransporterID, "device_id": deviceID}}); err != nil {
			return err
		}
		out, err = loadDispatch(ctx, tx, p.OrgID, id)
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	// After the commit, so a phone that syncs on hearing this finds the load.
	// A resend is not news.
	if created && !attached && s.OnDispatched != nil {
		s.OnDispatched(p.OrgID, p.UserID, *out)
	}
	return out, created, nil
}

// ---------------------------------------------------------------------------
// Receipt (staff at the washing station)
// ---------------------------------------------------------------------------

type DispatchReceiptInput struct {
	DispatchID *uuid.UUID `json:"dispatch_id" binding:"required"`
	// The total. May be left out when Lines is given; must agree with it if not.
	ReceivedKg    string          `json:"received_kg" binding:"max=20"`
	Lines         []LoadLineInput `json:"lines" binding:"omitempty,max=20,dive"`
	ReceivedSacks *int            `json:"received_sacks" binding:"omitempty,min=0,max=10000"`
}

// ReceiveDispatch records the station's weight, compares it with the dispatched
// weight and estimates the transporter's fee. receiptID is the phone's client
// transaction id: sending the same receipt again returns the stored dispatch.
func (s *Service) ReceiveDispatch(ctx context.Context, p *authz.Principal, in DispatchReceiptInput, receiptID uuid.UUID, at time.Time,
	deviceID *uuid.UUID, m Meta) (*Dispatch, bool, error) {
	weighed, received, err := stationWeights(in.ReceivedKg, in.Lines)
	if err != nil {
		return nil, false, err
	}
	var out *Dispatch
	created := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var sessionID, fromID, toID uuid.UUID
		var status, form, dispatchedText, toleranceText string
		var vehicle *string
		var sacks *int
		var dispatchedAt time.Time
		var previousReceipt *uuid.UUID
		var minKg, maxKg *string
		err := tx.QueryRow(ctx,
			`SELECT d.session_id, d.from_facility_id, d.to_facility_id, d.status, d.coffee_form, d.dispatched_kg::text,
			        d.vehicle_type, d.sacks, d.dispatched_at, d.receipt_id, o.weight_variance_tolerance_percent::text,
			        o.weight_variance_min_kg::text, o.weight_variance_max_kg::text
			   FROM dispatches d JOIN organizations o ON o.id = d.organization_id
			  WHERE d.id = $1 AND d.organization_id = $2 FOR UPDATE OF d`, *in.DispatchID, p.OrgID).
			Scan(&sessionID, &fromID, &toID, &status, &form, &dispatchedText, &vehicle, &sacks, &dispatchedAt, &previousReceipt, &toleranceText, &minKg, &maxKg)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("dispatch_not_found", "This load is not on the server yet (was it synced from the site's phone?).")
		}
		if err != nil {
			return err
		}
		if !p.Grants.HasAt("dispatch.receive", toID) {
			return httpx.Forbidden("not_assigned_to_station", "You are not allowed to receive coffee at this washing station.")
		}
		if status == "received" {
			if previousReceipt != nil && *previousReceipt == receiptID {
				out, err = loadDispatch(ctx, tx, p.OrgID, *in.DispatchID)
				return err
			}
			return httpx.Conflict("already_received", "This load was already received and weighed.")
		}

		dispatched, _ := money.ParseWeight(dispatchedText)
		limit, err := parseWeightLimit(toleranceText, minKg, maxKg)
		if err != nil {
			return err
		}
		v := CompareWeights(dispatched, received, limit)
		if err := saveLines(ctx, tx, p.OrgID, *in.DispatchID, form, weighed); err != nil {
			return err
		}
		varianceStatus := "within_tolerance"
		if v.Flagged {
			varianceStatus = "flagged"
		}

		feeAmount, feeCurrency, feeRateID, feeRateVersion, feeProblem, err := priceLoad(ctx, tx, p.OrgID, loadFacts{
			SessionID: sessionID, FromID: fromID, ToID: toID, Form: form, Vehicle: vehicle,
			DispatchedAt: dispatchedAt, Sacks: sacks}, received, in.ReceivedSacks)
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx,
			`UPDATE dispatches SET status = 'received', received_kg = $2::numeric, received_sacks = $3, received_by_member_id = $4,
			   received_device_id = $5, received_at = $6, receipt_id = $7, variance_kg = $8::numeric, variance_percent = $9::numeric,
			   tolerance_percent = $10::numeric, variance_status = $11, fee_rate_id = $12, fee_rate_version = $13,
			   fee_currency = $14, fee_amount = $15::numeric, fee_problem = $16, allowed_difference_kg = $17::numeric
			 WHERE id = $1`,
			*in.DispatchID, received.String(), in.ReceivedSacks, p.MemberID, deviceID, at, receiptID,
			signedGrams(v.Grams), money.Cents(v.PercentBP).String(), money.Cents(limit.PercentBP).String(), varianceStatus,
			feeRateID, feeRateVersion, feeCurrency, feeAmount, feeProblem, v.Allowed.String()); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "dispatch.receive",
			EntityType: "dispatch", EntityID: *in.DispatchID, RequestID: m.RequestID,
			Data: map[string]any{"received_kg": received.String(), "lines": in.Lines, "dispatched_kg": dispatched.String(), "variance_status": varianceStatus,
				"fee_amount": feeAmount, "fee_problem": feeProblem, "device_id": deviceID}}); err != nil {
			return err
		}
		out, err = loadDispatch(ctx, tx, p.OrgID, *in.DispatchID)
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	if created && s.OnReceived != nil {
		s.OnReceived(p.OrgID, p.UserID, *out)
	}
	// The weigher's own answer is no way round the permission.
	if _, sees := canSeeDispatch(p, out); !sees {
		hideWeight(out)
	}
	return out, created, nil
}

// loadFacts is what a load's fee depends on besides its weight.
type loadFacts struct {
	SessionID, FromID, ToID uuid.UUID
	Form                    string
	Vehicle                 *string
	DispatchedAt            time.Time
	Sacks                   *int // as the site sent them
}

// priceLoad works out the transporter's fee for a load: the approved
// site-to-station rate in force when the load left the site, on the station's
// weight. A load with no approved rate, or a per-sack rate with no sack count,
// gets no fee and a fee_problem saying why.
func priceLoad(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, f loadFacts, received money.Grams, receivedSacks *int,
) (feeAmount, feeCurrency *string, feeRateID *uuid.UUID, feeRateVersion *int, feeProblem *string, err error) {
	vehicleType := ""
	if f.Vehicle != nil {
		vehicleType = *f.Vehicle
	}
	rate, err := lookupRate(ctx, tx, orgID, RateQuery{SessionID: f.SessionID, FacilityID: f.FromID, CoffeeForm: f.Form,
		VehicleType: vehicleType, At: f.DispatchedAt, Leg: LegSiteToStation, Destination: &f.ToID})
	var he *httpx.Error
	switch {
	case errors.As(err, &he) && he.Code == "no_approved_rate":
		problem := "no_approved_rate"
		return nil, nil, nil, nil, &problem, nil
	case err != nil:
		return nil, nil, nil, nil, nil, err
	}
	calc, err := CalcFromRate(*rate)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	count := 0
	if receivedSacks != nil {
		count = *receivedSacks
	} else if f.Sacks != nil {
		count = *f.Sacks
	}
	if calc.Model == "per_sack" && count == 0 {
		problem := "sacks_missing"
		return nil, nil, nil, nil, &problem, nil
	}
	fee := TripFee(calc, received, count).String()
	return &fee, &rate.Currency, &rate.ID, &rate.Version, nil, nil
}

// ---------------------------------------------------------------------------
// Correction (somebody other than the weigher)
// ---------------------------------------------------------------------------

type DispatchCorrectionInput struct {
	ReceivedKg    string          `json:"received_kg" binding:"max=20"`
	Lines         []LoadLineInput `json:"lines" binding:"omitempty,max=20,dive"`
	ReceivedSacks *int            `json:"received_sacks" binding:"omitempty,min=0,max=10000"`
	Reason        string          `json:"reason" binding:"required,min=3,max=500"`
}

// CorrectDispatchReceipt replaces the weight the station recorded for a load.
// The difference, the flag and the fee are worked out again from the new weight,
// a decision on the old difference is cleared, and what the weighing said before
// is kept with who corrected it and why. The person who weighed the load may not
// correct their own weighing.
func (s *Service) CorrectDispatchReceipt(ctx context.Context, p *authz.Principal, id uuid.UUID, in DispatchCorrectionInput, m Meta) (*Dispatch, error) {
	weighed, received, err := stationWeights(in.ReceivedKg, in.Lines)
	if err != nil {
		return nil, err
	}
	var out *Dispatch
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var f loadFacts
		var status, dispatchedText, toleranceText string
		var receivedBy *uuid.UUID
		var minKg, maxKg *string
		var arrivalOnly bool
		err := tx.QueryRow(ctx,
			`SELECT d.session_id, d.from_facility_id, d.to_facility_id, d.status, d.coffee_form, d.dispatched_kg::text,
			        d.vehicle_type, d.sacks, d.dispatched_at, d.received_by_member_id, o.weight_variance_tolerance_percent::text,
			        o.weight_variance_min_kg::text, o.weight_variance_max_kg::text, d.arrival_only
			   FROM dispatches d JOIN organizations o ON o.id = d.organization_id
			  WHERE d.id = $1 AND d.organization_id = $2 FOR UPDATE OF d`, id, p.OrgID).
			Scan(&f.SessionID, &f.FromID, &f.ToID, &status, &f.Form, &dispatchedText, &f.Vehicle, &f.Sacks, &f.DispatchedAt,
				&receivedBy, &toleranceText, &minKg, &maxKg, &arrivalOnly)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !p.Grants.HasAt("dispatch.correct", f.ToID) {
			return httpx.Forbidden("permission_denied", "You cannot correct weighings at this washing station.")
		}
		if status != "received" {
			return httpx.Conflict("not_received", "This load has not been weighed yet; there is nothing to correct.")
		}
		if receivedBy != nil && *receivedBy == p.MemberID {
			return httpx.Forbidden("own_weighing", "You weighed this load, so somebody else must correct it.")
		}
		before, err := loadDispatch(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}

		dispatched, _ := money.ParseWeight(dispatchedText)
		if arrivalOnly {
			dispatched = received // the site's slip is not here yet: nothing to compare with
		}
		limit, err := parseWeightLimit(toleranceText, minKg, maxKg)
		if err != nil {
			return err
		}
		v := CompareWeights(dispatched, received, limit)
		varianceStatus := "within_tolerance"
		if v.Flagged {
			varianceStatus = "flagged"
		}
		feeAmount, feeCurrency, feeRateID, feeRateVersion, feeProblem, err := priceLoad(ctx, tx, p.OrgID, f, received, in.ReceivedSacks)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM dispatch_lines WHERE dispatch_id = $1`, id); err != nil {
			return err
		}
		if err := saveLines(ctx, tx, p.OrgID, id, f.Form, weighed); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE dispatches SET received_kg = $2::numeric, received_sacks = $3, variance_kg = $4::numeric,
			   variance_percent = $5::numeric, tolerance_percent = $6::numeric, variance_status = $7,
			   decided_by = NULL, decided_at = NULL, decision_reason = NULL, fee_rate_id = $8, fee_rate_version = $9,
			   fee_currency = $10, fee_amount = $11::numeric, fee_problem = $12, allowed_difference_kg = $13::numeric
			 WHERE id = $1`,
			id, received.String(), in.ReceivedSacks, signedGrams(v.Grams), money.Cents(v.PercentBP).String(),
			money.Cents(limit.PercentBP).String(), varianceStatus, feeRateID, feeRateVersion, feeCurrency, feeAmount,
			feeProblem, v.Allowed.String()); err != nil {
			return err
		}
		after, err := loadDispatch(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		summary := func(d *Dispatch) map[string]any {
			return map[string]any{"received_kg": d.ReceivedKg, "received_sacks": d.ReceivedSacks, "lines": d.Lines,
				"variance_status": d.VarianceStatus, "fee_amount": d.FeeAmount, "fee_problem": d.FeeProblem}
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO dispatch_corrections (id, organization_id, dispatch_id, corrected_by, reason, before, after)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			uuid.New(), p.OrgID, id, p.UserID, in.Reason, summary(before), summary(after)); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "dispatch.correct_receipt",
			EntityType: "dispatch", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"reason": in.Reason, "before": summary(before), "after": summary(after)}}); err != nil {
			return err
		}
		out = after
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, sees := canSeeDispatch(p, out); !sees {
		hideWeight(out)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Weight decision, listing
// ---------------------------------------------------------------------------

// DecideDispatchVariance records whether a flagged weight difference is a
// normal loss (e.g. drying) or the transporter is liable.
func (s *Service) DecideDispatchVariance(ctx context.Context, p *authz.Principal, id uuid.UUID, in VarianceDecisionInput, m Meta) (*Dispatch, error) {
	var out *Dispatch
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var fromID, toID uuid.UUID
		var status *string
		err := tx.QueryRow(ctx, `SELECT from_facility_id, to_facility_id, variance_status FROM dispatches
		                          WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).Scan(&fromID, &toID, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !p.Grants.HasAt("collection.verify", fromID) && !p.Grants.HasAt("collection.verify", toID) {
			return httpx.Forbidden("permission_denied", "You cannot decide weight differences for this load.")
		}
		if status == nil || *status != "flagged" {
			return httpx.Conflict("variance_not_flagged", "Only flagged weight differences need a decision.")
		}
		if _, err := tx.Exec(ctx, `UPDATE dispatches SET variance_status = $2, decided_by = $3, decided_at = now(), decision_reason = $4
		                            WHERE id = $1`, id, in.Decision, p.UserID, in.Reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "dispatch_variance." + in.Decision,
			EntityType: "dispatch", EntityID: id, Data: in, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDispatch(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

type DispatchFilter struct {
	FromFacilityID, ToFacilityID *uuid.UUID
	Status, VarianceStatus       string
}

func (s *Service) ListDispatches(ctx context.Context, p *authz.Principal, f DispatchFilter, page httpx.Page) (httpx.List[Dispatch], error) {
	all, allowed := p.Grants.FacilityScopeAny(DispatchReadPermissions...)
	var items []Dispatch
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		items, err = loadDispatches(ctx, tx, `d.organization_id = $1
		    AND ($2::bool OR d.from_facility_id = ANY ($3::uuid[]) OR d.to_facility_id = ANY ($3::uuid[]))
		    AND ($4::uuid IS NULL OR d.from_facility_id = $4) AND ($5::uuid IS NULL OR d.to_facility_id = $5)
		    AND ($6::text = '' OR d.status = $6) AND ($7::text = '' OR d.variance_status = $7)
		    AND ($8::uuid IS NULL OR d.id < $8)
		  ORDER BY d.id DESC LIMIT $9`,
			p.OrgID, all, db.UUIDStrings(allowed), f.FromFacilityID, f.ToFacilityID, f.Status, f.VarianceStatus, page.After, page.Limit+1)
		return err
	})
	// Page first, so the cursor does not move when rows are left out below.
	list := httpx.NewList(items, page.Limit, func(d Dispatch) uuid.UUID { return d.ID })
	kept := list.Items[:0]
	for _, d := range list.Items {
		if _, sees := canSeeDispatch(p, &d); !sees {
			hideWeight(&d)
			// Filtering by the difference's status would give it away.
			if f.VarianceStatus != "" {
				continue
			}
		}
		kept = append(kept, d)
	}
	list.Items = kept
	return list, err
}

func (s *Service) GetDispatch(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Dispatch, error) {
	var out *Dispatch
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		d, err := loadDispatch(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		visible, sees := canSeeDispatch(p, d)
		if !visible {
			return httpx.ErrNotFound
		}
		if !sees {
			hideWeight(d)
		}
		out = d
		return nil
	})
	return out, err
}
