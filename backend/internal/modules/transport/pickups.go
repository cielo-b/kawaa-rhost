package transport

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/geo"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

// ---------------------------------------------------------------------------
// Views
// ---------------------------------------------------------------------------

type Pickup struct {
	ID             uuid.UUID  `json:"id"`
	TripID         uuid.UUID  `json:"trip_id"`
	FarmerID       uuid.UUID  `json:"farmer_id"`
	FarmerNumber   string     `json:"farmer_number"`
	FarmerName     string     `json:"farmer_name"`
	SlipNumber     string     `json:"slip_number"`
	Sacks          int        `json:"sacks"`
	PickupWeightKg string     `json:"pickup_weight_kg"`
	RecordedAt     time.Time  `json:"recorded_at"`
	Location       *geo.Point `json:"location"`
	Status         string     `json:"status"` // in_transit | delivered | cancelled
	DeliveryID     *uuid.UUID `json:"delivery_id"`
	CancelReason   *string    `json:"cancel_reason"`
}

type Fee struct {
	DeliveryID        uuid.UUID `json:"delivery_id"`
	Amount            string    `json:"amount"`
	FarmerAmount      string    `json:"farmer_amount"`
	CooperativeAmount string    `json:"cooperative_amount"`
	RateID            uuid.UUID `json:"rate_id"`
	RateVersion       int       `json:"rate_version"`
	Status            string    `json:"status"`
}

type Trip struct {
	ID              uuid.UUID  `json:"id"`
	SessionID       uuid.UUID  `json:"session_id"`
	FacilityID      uuid.UUID  `json:"facility_id"`
	FacilityCode    string     `json:"facility_code"`
	TransporterID   uuid.UUID  `json:"transporter_id"`
	TransporterCode string     `json:"transporter_code"`
	TransporterName string     `json:"transporter_name"`
	CoffeeForm      string     `json:"coffee_form"`
	VehicleType     *string    `json:"vehicle_type"`
	Zone            *string    `json:"zone"`
	Status          string     `json:"status"` // in_transit | handed_over
	StartedAt       time.Time  `json:"started_at"`
	HandedOverAt    *time.Time `json:"handed_over_at"`
	FeeStatus       string     `json:"fee_status"` // pending | calculated | no_rate
	FeeTotal        *string    `json:"fee_total"`
	Pickups         []Pickup   `json:"pickups"`
	Fees            []Fee      `json:"fees"`
}

const tripSelect = `
SELECT t.id, t.session_id, t.facility_id, f.code, t.transporter_id, tr.transporter_code, tr.name, t.coffee_form,
       t.vehicle_type, t.zone, t.status, t.started_at, t.handed_over_at, t.fee_status, t.fee_total::text
  FROM transport_trips t
  JOIN facilities f ON f.id = t.facility_id
  JOIN transporters tr ON tr.id = t.transporter_id`

func scanTrip(r pgx.Row) (Trip, error) {
	var t Trip
	err := r.Scan(&t.ID, &t.SessionID, &t.FacilityID, &t.FacilityCode, &t.TransporterID, &t.TransporterCode, &t.TransporterName,
		&t.CoffeeForm, &t.VehicleType, &t.Zone, &t.Status, &t.StartedAt, &t.HandedOverAt, &t.FeeStatus, &t.FeeTotal)
	t.Pickups, t.Fees = []Pickup{}, []Fee{}
	return t, err
}

const pickupSelect = `
SELECT p.id, p.trip_id, p.farmer_id, fa.farmer_number, fa.full_name, p.slip_number, p.sacks, p.pickup_weight_kg::text,
       p.recorded_at, p.latitude, p.longitude, p.status, p.delivery_id, p.cancel_reason
  FROM pickups p JOIN farmers fa ON fa.id = p.farmer_id`

func scanPickup(r pgx.Row) (Pickup, error) {
	var p Pickup
	var lat, lng *float64
	err := r.Scan(&p.ID, &p.TripID, &p.FarmerID, &p.FarmerNumber, &p.FarmerName, &p.SlipNumber, &p.Sacks, &p.PickupWeightKg,
		&p.RecordedAt, &lat, &lng, &p.Status, &p.DeliveryID, &p.CancelReason)
	if lat != nil && lng != nil {
		p.Location = &geo.Point{Lat: *lat, Lng: *lng}
	}
	return p, err
}

func loadTrips(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]Trip, error) {
	rows, err := tx.Query(ctx, tripSelect+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	trips, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Trip, error) { return scanTrip(r) })
	if err != nil || len(trips) == 0 {
		return []Trip{}, err
	}
	idx := map[uuid.UUID]int{}
	tids := make([]uuid.UUID, len(trips))
	for i, t := range trips {
		idx[t.ID] = i
		tids[i] = t.ID
	}
	prow, err := tx.Query(ctx, pickupSelect+` WHERE p.trip_id = ANY ($1::uuid[]) ORDER BY p.recorded_at, p.id`, db.UUIDStrings(tids))
	if err != nil {
		return nil, err
	}
	pickups, err := pgx.CollectRows(prow, func(r pgx.CollectableRow) (Pickup, error) { return scanPickup(r) })
	if err != nil {
		return nil, err
	}
	for _, p := range pickups {
		i := idx[p.TripID]
		trips[i].Pickups = append(trips[i].Pickups, p)
	}
	frows, err := tx.Query(ctx,
		`SELECT trip_id, delivery_id, amount::text, farmer_amount::text, cooperative_amount::text, rate_id, rate_version, status
		   FROM transport_fees WHERE trip_id = ANY ($1::uuid[]) ORDER BY delivery_id`, db.UUIDStrings(tids))
	if err != nil {
		return nil, err
	}
	defer frows.Close()
	for frows.Next() {
		var tid uuid.UUID
		var f Fee
		if err := frows.Scan(&tid, &f.DeliveryID, &f.Amount, &f.FarmerAmount, &f.CooperativeAmount, &f.RateID, &f.RateVersion, &f.Status); err != nil {
			return nil, err
		}
		i := idx[tid]
		trips[i].Fees = append(trips[i].Fees, f)
	}
	return trips, frows.Err()
}

func loadTrip(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*Trip, error) {
	trips, err := loadTrips(ctx, tx, `t.id = $1 AND t.organization_id = $2`, id, orgID)
	if err != nil {
		return nil, err
	}
	if len(trips) == 0 {
		return nil, pgx.ErrNoRows
	}
	return &trips[0], nil
}

func canSeeTrips(p *authz.Principal, facilityID uuid.UUID) bool {
	return p.Grants.HasAt("transporter.read", facilityID) || p.Grants.HasAt("transport.pickup", facilityID)
}

// ---------------------------------------------------------------------------
// Pickups
// ---------------------------------------------------------------------------

type PickupInput struct {
	// The trip is created by its first pickup (all pickups of a trip must agree on it).
	TripID         *uuid.UUID `json:"trip_id" binding:"required"`
	SessionID      *uuid.UUID `json:"session_id" binding:"required"`
	FacilityID     *uuid.UUID `json:"facility_id" binding:"required"`
	TransporterID  *uuid.UUID `json:"transporter_id" binding:"required"`
	CoffeeForm     string     `json:"coffee_form" binding:"omitempty,oneof=cherry wet_parchment dry_parchment green"`
	VehicleType    string     `json:"vehicle_type" binding:"omitempty,oneof=foot bicycle motorcycle car pickup truck"`
	Zone           string     `json:"zone" binding:"max=100"`
	FarmerID       *uuid.UUID `json:"farmer_id" binding:"required"`
	SlipNumber     string     `json:"slip_number" binding:"required,max=40"`
	Sacks          int        `json:"sacks" binding:"gte=0,lte=1000"`
	PickupWeightKg string     `json:"pickup_weight_kg" binding:"required,max=20"`
	Location       *geo.Point `json:"location"`
}

var slipPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{2,39}$`)

// RecordPickup records one farmer's coffee picked up on a trip. id is the
// client transaction id (a retry returns the existing pickup, created=false).
func (s *Service) RecordPickup(ctx context.Context, p *authz.Principal, in PickupInput, id uuid.UUID, recordedAt time.Time,
	deviceID *uuid.UUID, m Meta) (*Pickup, bool, error) {
	facilityID := *in.FacilityID
	if !p.Grants.HasAt("transport.pickup", facilityID) && !p.Grants.HasAt("collection.create", facilityID) {
		return nil, false, httpx.Forbidden("permission_denied", "You cannot record pickups for this site.")
	}
	weight, err := money.ParseWeight(in.PickupWeightKg)
	if err != nil || weight <= 0 {
		return nil, false, httpx.FieldErr("pickup_weight_kg", "must be a positive weight in kg, e.g. \"62.5\"")
	}
	slip := strings.ToUpper(strings.TrimSpace(in.SlipNumber))
	if !slipPattern.MatchString(slip) {
		return nil, false, httpx.FieldErr("slip_number", "must be 3-40 letters, digits and dashes")
	}
	form := in.CoffeeForm
	if form == "" {
		form = "cherry"
	}

	var out Pickup
	created := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		existing, err := scanPickup(tx.QueryRow(ctx, pickupSelect+` WHERE p.id = $1 AND p.organization_id = $2`, id, p.OrgID))
		if err == nil {
			out = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		// The trip: create it on the first pickup, otherwise check it matches.
		var tSession, tFacility, tTransporter uuid.UUID
		var tForm, tStatus string
		err = tx.QueryRow(ctx,
			`SELECT session_id, facility_id, transporter_id, coffee_form, status FROM transport_trips
			  WHERE id = $1 AND organization_id = $2 FOR UPDATE`, *in.TripID, p.OrgID).
			Scan(&tSession, &tFacility, &tTransporter, &tForm, &tStatus)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if err := s.startTrip(ctx, tx, p, in, form, recordedAt, deviceID); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if tSession != *in.SessionID || tFacility != facilityID || tTransporter != *in.TransporterID || tForm != form {
				return httpx.Conflict("trip_mismatch", "This trip was started with a different session, site, transporter or coffee form.")
			}
			if tStatus != "in_transit" {
				return httpx.Conflict("trip_handed_over", "This trip has already been handed over; start a new trip.")
			}
		}

		var farmerStatus string
		err = tx.QueryRow(ctx, `SELECT status FROM farmers WHERE id = $1 AND organization_id = $2`, *in.FarmerID, p.OrgID).Scan(&farmerStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("farmer_not_found", "The farmer does not exist (was the registration rejected?).")
		}
		if err != nil {
			return err
		}
		var lat, lng *float64
		if in.Location != nil {
			lat, lng = &in.Location.Lat, &in.Location.Lng
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO pickups (id, organization_id, trip_id, farmer_id, slip_number, sacks, pickup_weight_kg, recorded_at,
			   recorded_by_member_id, latitude, longitude)
			 VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10, $11)`,
			id, p.OrgID, *in.TripID, *in.FarmerID, slip, in.Sacks, weight.String(), recordedAt, p.MemberID, lat, lng)
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("slip_number_taken", "Another pickup already has slip number "+slip+".")
		}
		if err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "pickup.create",
			EntityType: "pickup", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"trip_id": *in.TripID, "slip_number": slip, "pickup_weight_kg": weight.String(), "sacks": in.Sacks}}); err != nil {
			return err
		}
		out, err = scanPickup(tx.QueryRow(ctx, pickupSelect+` WHERE p.id = $1`, id))
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return &out, created, nil
}

func (s *Service) startTrip(ctx context.Context, tx pgx.Tx, p *authz.Principal, in PickupInput, form string, startedAt time.Time, deviceID *uuid.UUID) error {
	facilityID := *in.FacilityID
	var sessionStatus string
	err := tx.QueryRow(ctx,
		`SELECT s.status FROM coffee_sessions s JOIN session_sites ss ON ss.session_id = s.id AND ss.facility_id = $3
		  WHERE s.id = $1 AND s.organization_id = $2`, *in.SessionID, p.OrgID, facilityID).Scan(&sessionStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Unprocessable("site_not_in_session", "This site is not part of the session.")
	}
	if err != nil {
		return err
	}
	var vehicle, status string
	var assigned bool
	err = tx.QueryRow(ctx,
		`SELECT t.vehicle_type, t.status,
		        EXISTS (SELECT 1 FROM transporter_assignments a WHERE a.transporter_id = t.id AND a.facility_id = $3 AND a.ended_at IS NULL)
		   FROM transporters t WHERE t.id = $1 AND t.organization_id = $2`, *in.TransporterID, p.OrgID, facilityID).
		Scan(&vehicle, &status, &assigned)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr("transporter_id", "transporter not found")
	}
	if err != nil {
		return err
	}
	if status != "active" || !assigned {
		return httpx.Unprocessable("transporter_not_assigned", "The transporter is not active at this site.")
	}
	if in.VehicleType != "" {
		vehicle = in.VehicleType
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO transport_trips (id, organization_id, session_id, facility_id, transporter_id, coffee_form, vehicle_type, zone,
		   recorded_by_member_id, device_id, started_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		*in.TripID, p.OrgID, *in.SessionID, facilityID, *in.TransporterID, form, vehicle, normalizeZone(in.Zone),
		p.MemberID, deviceID, startedAt)
	if db.IsUniqueViolation(err) {
		return httpx.Conflict("trip_id_in_use", "This trip id is already used.")
	}
	return err
}

type CancelInput struct {
	Reason string `json:"reason" binding:"required,min=3,max=500"`
}

// CancelPickup records that picked-up coffee will not be handed over (for
// example the farmer took it back). The trip completes once no pickup is in transit.
func (s *Service) CancelPickup(ctx context.Context, p *authz.Principal, id uuid.UUID, in CancelInput, m Meta) (*Trip, error) {
	var out *Trip
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var tripID, facilityID uuid.UUID
		var status string
		err := tx.QueryRow(ctx,
			`SELECT p.trip_id, t.facility_id, p.status FROM pickups p JOIN transport_trips t ON t.id = p.trip_id
			  WHERE p.id = $1 AND p.organization_id = $2 FOR UPDATE OF p`, id, p.OrgID).Scan(&tripID, &facilityID, &status)
		if err != nil {
			return err
		}
		if !p.Grants.HasAt("transport.handover", facilityID) && !p.Grants.HasAt("collection.verify", facilityID) {
			return httpx.Forbidden("permission_denied", "You cannot cancel pickups at this site.")
		}
		if status != "in_transit" {
			return httpx.Conflict("pickup_not_in_transit", "Only pickups in transit can be cancelled.")
		}
		if _, err := tx.Exec(ctx, `UPDATE pickups SET status = 'cancelled', cancel_reason = $2 WHERE id = $1`, id, in.Reason); err != nil {
			return err
		}
		if err := CompleteTripIfDone(ctx, tx, p.OrgID, tripID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "pickup.cancel",
			EntityType: "pickup", EntityID: id, Data: map[string]any{"reason": in.Reason}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadTrip(ctx, tx, p.OrgID, tripID)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Handover (called by the collection module while recording a delivery)
// ---------------------------------------------------------------------------

// Handover is a claimed pickup that a delivery is being recorded for.
type Handover struct {
	PickupID      uuid.UUID
	TripID        uuid.UUID
	TransporterID uuid.UUID
	FarmerID      uuid.UUID
	PickupWeight  money.Grams
	Limit         WeightLimit
}

// Variance compares pickup and site weights.
type Variance struct {
	Grams     money.Grams // pickup - delivered (positive = weight lost)
	PercentBP int64       // hundredths of a percent of the pickup weight
	Allowed   money.Grams // the limit this weighing was held to
	Flagged   bool
}

// ClaimPickup locks a pickup that is being handed over at a site.
func ClaimPickup(ctx context.Context, tx pgx.Tx, orgID, pickupID, sessionID, facilityID uuid.UUID) (*Handover, error) {
	h := &Handover{PickupID: pickupID}
	var status, weight, tolerance string
	var minKg, maxKg *string
	var tSession, tFacility uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT p.trip_id, p.farmer_id, p.status, p.pickup_weight_kg::text, t.transporter_id, t.session_id, t.facility_id,
		        o.weight_variance_tolerance_percent::text, o.weight_variance_min_kg::text, o.weight_variance_max_kg::text
		   FROM pickups p JOIN transport_trips t ON t.id = p.trip_id JOIN organizations o ON o.id = p.organization_id
		  WHERE p.id = $1 AND p.organization_id = $2 FOR UPDATE OF p`, pickupID, orgID).
		Scan(&h.TripID, &h.FarmerID, &status, &weight, &h.TransporterID, &tSession, &tFacility, &tolerance, &minKg, &maxKg)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.Unprocessable("pickup_not_found", "The pickup does not exist (was it synced from the transporter's phone?).")
	}
	if err != nil {
		return nil, err
	}
	if status != "in_transit" {
		return nil, httpx.Conflict("pickup_not_in_transit", "This pickup was already handed over or cancelled.")
	}
	if tSession != sessionID || tFacility != facilityID {
		return nil, httpx.Unprocessable("pickup_wrong_site", "This pickup is for another site or session.")
	}
	h.PickupWeight, _ = money.ParseWeight(weight)
	if h.Limit, err = parseWeightLimit(tolerance, minKg, maxKg); err != nil {
		return nil, err
	}
	return h, nil
}

// CompareWeights computes the weight variance of a handover.
func CompareWeights(pickup, delivered money.Grams, limit WeightLimit) Variance {
	v := Variance{Grams: pickup - delivered, Allowed: limit.Allowed(pickup)}
	if pickup > 0 {
		v.PercentBP = int64(v.Grams) * 10000 / int64(pickup)
	}
	abs := v.Grams
	if abs < 0 {
		abs = -abs
	}
	v.Flagged = abs > v.Allowed
	return v
}

// RecordHandover links the pickup to its delivery, stores the weight check and
// completes the trip when nothing is left in transit.
func RecordHandover(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, h *Handover, deliveryID uuid.UUID, delivered money.Grams, v Variance) error {
	if _, err := tx.Exec(ctx, `UPDATE pickups SET status = 'delivered', delivery_id = $2 WHERE id = $1`, h.PickupID, deliveryID); err != nil {
		return err
	}
	status := "within_tolerance"
	if v.Flagged {
		status = "flagged"
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO weight_variances (delivery_id, organization_id, pickup_id, pickup_kg, delivered_kg, variance_kg,
		   variance_percent, tolerance_percent, status, allowed_difference_kg)
		 VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6::numeric, $7::numeric, $8::numeric, $9, $10::numeric)`,
		deliveryID, orgID, h.PickupID, h.PickupWeight.String(), delivered.String(), signedGrams(v.Grams),
		money.Cents(v.PercentBP).String(), money.Cents(h.Limit.PercentBP).String(), status, v.Allowed.String()); err != nil {
		return err
	}
	return CompleteTripIfDone(ctx, tx, orgID, h.TripID)
}

func signedGrams(g money.Grams) string {
	if g < 0 {
		return "-" + (-g).String()
	}
	return g.String()
}

// CompleteTripIfDone marks the trip handed over once no pickup is in transit,
// then estimates the transport fee: the approved rate in force when the trip
// started, applied to the delivered weight, shared across the deliveries by
// weight and split between farmer and cooperative.
func CompleteTripIfDone(ctx context.Context, tx pgx.Tx, orgID, tripID uuid.UUID) error {
	var inTransit int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM pickups WHERE trip_id = $1 AND status = 'in_transit'`, tripID).Scan(&inTransit); err != nil {
		return err
	}
	if inTransit > 0 {
		return nil
	}
	var q RateQuery
	var zone *string
	var vehicle *string
	var transporterID uuid.UUID
	if err := tx.QueryRow(ctx,
		`UPDATE transport_trips SET status = 'handed_over', handed_over_at = now() WHERE id = $1
		 RETURNING session_id, facility_id, coffee_form, zone, vehicle_type, started_at, transporter_id`, tripID).
		Scan(&q.SessionID, &q.FacilityID, &q.CoffeeForm, &zone, &vehicle, &q.At, &transporterID); err != nil {
		return err
	}
	if zone != nil {
		q.Zone = *zone
	}
	if vehicle != nil {
		q.VehicleType = *vehicle
	}

	rows, err := tx.Query(ctx,
		`SELECT p.delivery_id, d.total_net_kg::text, p.sacks FROM pickups p JOIN deliveries d ON d.id = p.delivery_id
		  WHERE p.trip_id = $1 AND p.status = 'delivered' ORDER BY p.delivery_id`, tripID)
	if err != nil {
		return err
	}
	var deliveryIDs []uuid.UUID
	var weights []money.Grams
	var totalGrams money.Grams
	totalSacks := 0
	for rows.Next() {
		var id uuid.UUID
		var kg string
		var sacks int
		if err := rows.Scan(&id, &kg, &sacks); err != nil {
			rows.Close()
			return err
		}
		g, _ := money.ParseWeight(kg)
		deliveryIDs = append(deliveryIDs, id)
		weights = append(weights, g)
		totalGrams += g
		totalSacks += sacks
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(deliveryIDs) == 0 {
		_, err := tx.Exec(ctx, `UPDATE transport_trips SET fee_status = 'calculated', fee_total = 0 WHERE id = $1`, tripID)
		return err
	}

	rate, err := lookupRate(ctx, tx, orgID, q)
	var he *httpx.Error
	if errors.As(err, &he) && he.Code == "no_approved_rate" {
		_, err := tx.Exec(ctx, `UPDATE transport_trips SET fee_status = 'no_rate' WHERE id = $1`, tripID)
		return err
	}
	if err != nil {
		return err
	}
	calc, err := CalcFromRate(*rate)
	if err != nil {
		return err
	}
	fee := TripFee(calc, totalGrams, totalSacks)
	shares := Allocate(fee, weights, calc.Currency)
	for i, share := range shares {
		farmer, coop := Split(calc, share)
		if _, err := tx.Exec(ctx,
			`INSERT INTO transport_fees (id, organization_id, trip_id, delivery_id, transporter_id, rate_id, rate_version, currency,
			   amount, farmer_amount, cooperative_amount)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11::numeric)`,
			ids.New(), orgID, tripID, deliveryIDs[i], transporterID, rate.ID, rate.Version, calc.Currency,
			share.String(), farmer.String(), coop.String()); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE transport_trips SET fee_status = 'calculated', fee_total = $2::numeric, rate_id = $3 WHERE id = $1`,
		tripID, fee.String(), rate.ID)
	return err
}

// ---------------------------------------------------------------------------
// Weight variance decisions
// ---------------------------------------------------------------------------

type VarianceDecisionInput struct {
	Decision string `json:"decision" binding:"required,oneof=normal_loss transporter_liable"`
	Reason   string `json:"reason" binding:"required,min=3,max=500"`
}

type VarianceView struct {
	DeliveryID       uuid.UUID  `json:"delivery_id"`
	PickupID         uuid.UUID  `json:"pickup_id"`
	PickupKg         string     `json:"pickup_kg"`
	DeliveredKg      string     `json:"delivered_kg"`
	VarianceKg       string     `json:"variance_kg"`
	VariancePercent  string     `json:"variance_percent"`
	TolerancePercent string     `json:"tolerance_percent"`
	Status           string     `json:"status"`
	DecidedBy        *uuid.UUID `json:"decided_by"`
	DecidedAt        *time.Time `json:"decided_at"`
	DecisionReason   *string    `json:"decision_reason"`
}

const varianceSelect = `SELECT delivery_id, pickup_id, pickup_kg::text, delivered_kg::text, variance_kg::text, variance_percent::text,
  tolerance_percent::text, status, decided_by, decided_at, decision_reason FROM weight_variances`

// DecideVariance records whether a flagged weight loss is normal (e.g. moisture)
// or the transporter is liable (a deduction is posted by finance).
func (s *Service) DecideVariance(ctx context.Context, p *authz.Principal, deliveryID uuid.UUID, in VarianceDecisionInput, m Meta) (*VarianceView, error) {
	var out VarianceView
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facilityID uuid.UUID
		var status string
		err := tx.QueryRow(ctx,
			`SELECT d.facility_id, v.status FROM weight_variances v JOIN deliveries d ON d.id = v.delivery_id
			  WHERE v.delivery_id = $1 AND v.organization_id = $2 FOR UPDATE OF v`, deliveryID, p.OrgID).Scan(&facilityID, &status)
		if err != nil {
			return err
		}
		if !p.Grants.HasAt("collection.verify", facilityID) {
			return httpx.Forbidden("permission_denied", "You cannot decide weight variances at this site.")
		}
		if status != "flagged" {
			return httpx.Conflict("variance_not_flagged", "Only flagged weight variances need a decision.")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE weight_variances SET status = $2, decided_by = $3, decided_at = now(), decision_reason = $4 WHERE delivery_id = $1`,
			deliveryID, in.Decision, p.UserID, in.Reason); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "weight_variance." + in.Decision,
			EntityType: "delivery", EntityID: deliveryID, Data: in, RequestID: m.RequestID}); err != nil {
			return err
		}
		return tx.QueryRow(ctx, varianceSelect+` WHERE delivery_id = $1`, deliveryID).Scan(&out.DeliveryID, &out.PickupID,
			&out.PickupKg, &out.DeliveredKg, &out.VarianceKg, &out.VariancePercent, &out.TolerancePercent, &out.Status,
			&out.DecidedBy, &out.DecidedAt, &out.DecisionReason)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Trips
// ---------------------------------------------------------------------------

type TripFilter struct {
	FacilityID, TransporterID *uuid.UUID
	Status                    string
}

func (s *Service) ListTrips(ctx context.Context, p *authz.Principal, f TripFilter, page httpx.Page) (httpx.List[Trip], error) {
	all, allowed := p.Grants.FacilityScopeAny("transporter.read", "transport.pickup")
	var items []Trip
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		items, err = loadTrips(ctx, tx, `t.organization_id = $1 AND ($2::bool OR t.facility_id = ANY ($3::uuid[]))
		    AND ($4::uuid IS NULL OR t.facility_id = $4) AND ($5::uuid IS NULL OR t.transporter_id = $5)
		    AND ($6::text = '' OR t.status = $6) AND ($7::uuid IS NULL OR t.id < $7)
		  ORDER BY t.id DESC LIMIT $8`,
			p.OrgID, all, db.UUIDStrings(allowed), f.FacilityID, f.TransporterID, f.Status, page.After, page.Limit+1)
		return err
	})
	return httpx.NewList(items, page.Limit, func(t Trip) uuid.UUID { return t.ID }), err
}

func (s *Service) GetTrip(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Trip, error) {
	var out *Trip
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		t, err := loadTrip(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if !canSeeTrips(p, t.FacilityID) {
			return httpx.ErrNotFound
		}
		out = t
		return nil
	})
	return out, err
}
