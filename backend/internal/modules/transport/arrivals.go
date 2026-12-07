package transport

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// A load that reaches the washing station before the site's slip has reached the server.
//
// The transporter is at the gate, the agent's phone has not synced, and the server does not know the load.
// The receptionist weighs it anyway: ReceiveArrival stores it as a received load with no sent weight
// (arrival_only). When the site's dispatch arrives, CreateDispatch attaches it to that load (attachToArrival)
// instead of creating a second one, and only then are the difference and the transporter's fee worked out.

// How far apart the arrival and the site's dispatch may be, for them to be the same load. The site records
// the dispatch before the coffee leaves, and its phone may sync a few days late.
const (
	arrivalBefore = 3 * 24 * time.Hour // the dispatch was recorded up to this long before the arrival
	arrivalAfter  = 1 * 24 * time.Hour // ... or this long after it (a clock that is a little wrong)
)

type ArrivalInput struct {
	ToFacilityID   *uuid.UUID `json:"to_facility_id" binding:"required"`
	FromFacilityID *uuid.UUID `json:"from_facility_id" binding:"required"`
	// The transporter: by id if the phone has them, otherwise by their code (T0001, on their card) or by phone
	// number, for a transporter with no phone.
	TransporterID    *uuid.UUID      `json:"transporter_id"`
	TransporterCode  string          `json:"transporter_code" binding:"max=30"`
	TransporterPhone string          `json:"transporter_phone" binding:"max=30"`
	VehicleType      string          `json:"vehicle_type" binding:"omitempty,oneof=foot bicycle motorcycle car pickup truck"`
	CoffeeForm       string          `json:"coffee_form" binding:"omitempty,oneof=cherry wet_parchment dry_parchment green"`
	ReceivedKg       string          `json:"received_kg" binding:"max=20"`
	Lines            []LoadLineInput `json:"lines" binding:"omitempty,max=20,dive"`
	ReceivedSacks    *int            `json:"received_sacks" binding:"omitempty,min=0,max=10000"`
	Notes            string          `json:"notes" binding:"max=500"`
	// The slip number printed on the paper the transporter brought (and in its QR code), when there is one.
	// The site's dispatch with this number is then attached to this load for certain, not by guessing.
	SlipNumber string `json:"slip_number" binding:"max=40"`
}

// ReceiveArrival records a load weighed at the station with no slip yet. id is the phone's client
// transaction id: sending the same arrival again returns the stored load.
func (s *Service) ReceiveArrival(ctx context.Context, p *authz.Principal, in ArrivalInput, id uuid.UUID, at time.Time,
	deviceID *uuid.UUID, m Meta) (*Dispatch, bool, error) {
	if !p.Grants.HasAt("dispatch.receive", *in.ToFacilityID) {
		return nil, false, httpx.Forbidden("not_assigned_to_station", "You are not allowed to receive coffee at this washing station.")
	}
	weighed, received, err := stationWeights(in.ReceivedKg, in.Lines)
	if err != nil {
		return nil, false, err
	}
	form := in.CoffeeForm
	if form == "" {
		form = "cherry"
	}
	phone, err := normalizePhone(in.TransporterPhone)
	if err != nil {
		return nil, false, err
	}
	code := strings.ToUpper(strings.TrimSpace(in.TransporterCode))
	if in.TransporterID == nil && phone == nil && code == "" {
		return nil, false, httpx.FieldErr("transporter_code", "name the transporter: their code (e.g. T0001) or phone number")
	}

	// The agent's phone got online first: the load is on the server, on the way to this station. Then this is
	// just the station weighing it, whatever the phone thought when the slip was scanned.
	if in.SlipNumber != "" {
		var known uuid.UUID
		var status string
		var toID uuid.UUID
		var receipt *uuid.UUID
		err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT id, status, to_facility_id, receipt_id FROM dispatches WHERE organization_id = $1 AND slip_number = $2`,
				p.OrgID, strings.ToUpper(strings.TrimSpace(in.SlipNumber))).Scan(&known, &status, &toID, &receipt)
		})
		// Also this very arrival sent again: ReceiveDispatch answers it as a duplicate.
		if err == nil && ((status == "in_transit" && toID == *in.ToFacilityID) || (receipt != nil && *receipt == id)) {
			return s.ReceiveDispatch(ctx, p, DispatchReceiptInput{DispatchID: &known, ReceivedKg: in.ReceivedKg, Lines: in.Lines,
				ReceivedSacks: in.ReceivedSacks}, id, at, deviceID, m)
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, false, err
		}
	}

	var out *Dispatch
	created := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if existing, err := loadDispatch(ctx, tx, p.OrgID, id); err == nil {
			out = existing
			return nil
		} else if !errors.Is(err, httpx.ErrNotFound) {
			return err
		}
		var slip string
		if in.SlipNumber != "" {
			slip = strings.ToUpper(strings.TrimSpace(in.SlipNumber))
			if !dispatchSlipPattern.MatchString(slip) {
				return httpx.FieldErr("slip_number", "must be 3-40 letters, digits and dashes")
			}
			var known uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM dispatches WHERE organization_id = $1 AND slip_number = $2`, p.OrgID, slip).Scan(&known)
			if err == nil {
				return httpx.Unprocessable("load_on_server", "This slip belongs to a load that was already weighed, or is going to another station.")
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		var fromType string
		var sessionID uuid.UUID
		err := tx.QueryRow(ctx,
			`SELECT f.type, COALESCE((SELECT ss.session_id FROM session_sites ss WHERE ss.facility_id = f.id AND ss.status = 'open'
			                           ORDER BY ss.opened_at DESC LIMIT 1), '00000000-0000-0000-0000-000000000000'::uuid)
			   FROM facilities f WHERE f.id = $1 AND f.organization_id = $2`, *in.FromFacilityID, p.OrgID).Scan(&fromType, &sessionID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && fromType != "collection_site") {
			return httpx.FieldErr("from_facility_id", "must be a collection site of this organization")
		}
		if err != nil {
			return err
		}
		if sessionID == uuid.Nil {
			return httpx.Unprocessable("site_not_in_session", "This site has no open buying season.")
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

		var transporterID uuid.UUID
		var tStatus string
		var tVehicle *string
		if in.TransporterID != nil {
			err = tx.QueryRow(ctx, `SELECT id, status, vehicle_type FROM transporters WHERE id = $1 AND organization_id = $2`,
				*in.TransporterID, p.OrgID).Scan(&transporterID, &tStatus, &tVehicle)
		} else if code != "" {
			err = tx.QueryRow(ctx, `SELECT id, status, vehicle_type FROM transporters WHERE transporter_code = $1 AND organization_id = $2`,
				code, p.OrgID).Scan(&transporterID, &tStatus, &tVehicle)
		} else {
			err = tx.QueryRow(ctx, `SELECT id, status, vehicle_type FROM transporters WHERE phone = $1 AND organization_id = $2
			                         ORDER BY (status = 'active') DESC, created_at LIMIT 1`, *phone, p.OrgID).Scan(&transporterID, &tStatus, &tVehicle)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unprocessable("transporter_not_found", "No transporter has this code or phone number. Ask the site's manager to register them.")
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

		feeAmount, feeCurrency, feeRateID, feeRateVersion, feeProblem, err := priceLoad(ctx, tx, p.OrgID, loadFacts{
			SessionID: sessionID, FromID: *in.FromFacilityID, ToID: *in.ToFacilityID, Form: form, Vehicle: vehicle,
			DispatchedAt: at}, received, in.ReceivedSacks)
		if err != nil {
			return err
		}
		// The sent weight is a placeholder (the column needs one); arrival_only keeps it from being shown or used.
		if slip == "" {
			slip = "ARR-" + strings.ToUpper(strings.ReplaceAll(id.String(), "-", "")[:10])
		}
		if _, err = tx.Exec(ctx,
			`INSERT INTO dispatches (id, organization_id, session_id, from_facility_id, to_facility_id, transporter_id, vehicle_type,
			   coffee_form, slip_number, dispatched_kg, dispatched_by_member_id, device_id, dispatched_at, notes,
			   status, received_kg, received_sacks, received_by_member_id, received_device_id, received_at, receipt_id,
			   variance_kg, variance_percent, variance_status, fee_rate_id, fee_rate_version, fee_currency, fee_amount, fee_problem,
			   arrival_only)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11, $12, $13, $14,
			   'received', $10::numeric, $15, $11, $12, $13, $1, 0, 0, 'within_tolerance', $16, $17, $18, $19::numeric, $20, true)`,
			id, p.OrgID, sessionID, *in.FromFacilityID, *in.ToFacilityID, transporterID, vehicle, form, slip, received.String(),
			p.MemberID, deviceID, at, optString(in.Notes), in.ReceivedSacks, feeRateID, feeRateVersion, feeCurrency, feeAmount, feeProblem); err != nil {
			return err
		}
		if err := saveLines(ctx, tx, p.OrgID, id, form, weighed); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "dispatch.arrival",
			EntityType: "dispatch", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"received_kg": received.String(), "lines": in.Lines, "from_facility_id": *in.FromFacilityID,
				"to_facility_id": *in.ToFacilityID, "transporter_id": transporterID, "fee_amount": feeAmount, "device_id": deviceID}}); err != nil {
			return err
		}
		out, err = loadDispatch(ctx, tx, p.OrgID, id)
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	// The weigher's own answer is no way round the permission.
	if _, sees := canSeeDispatch(p, out); !sees {
		hideWeight(out)
	}
	return out, created, nil
}

// attachToArrival gives the site's slip to the load the station weighed first: the arrival that recorded this
// slip number (from the paper's QR code) or, failing that, same site, station and transporter, the earliest
// such arrival that is close enough in time. Nil when there is none. The
// difference is worked out now, from what the site sent and what the station weighed, and the fee again
// from the time the load left.
func attachToArrival(ctx context.Context, tx pgx.Tx, p *authz.Principal, clientID uuid.UUID, in DispatchInput, slip string,
	weight money.Grams, form string, at time.Time, deviceID *uuid.UUID, memberID uuid.UUID, vehicle *string) (*Dispatch, error) {
	var arrivalID uuid.UUID
	var receivedText, toleranceText string
	var minKg, maxKg *string
	var receivedSacks *int
	err := tx.QueryRow(ctx,
		`SELECT d.id, d.received_kg::text, d.received_sacks, o.weight_variance_tolerance_percent::text,
		        o.weight_variance_min_kg::text, o.weight_variance_max_kg::text
		   FROM dispatches d JOIN organizations o ON o.id = d.organization_id
		  WHERE d.organization_id = $1 AND d.arrival_only AND d.to_facility_id = $3
		    AND (d.slip_number = $10
		         OR (d.from_facility_id = $2 AND d.transporter_id = $4 AND d.session_id = $5 AND d.coffee_form = $6
		             AND d.received_at BETWEEN $7::timestamptz - make_interval(secs => $8) AND $7::timestamptz + make_interval(secs => $9)))
		  ORDER BY (d.slip_number = $10) DESC, d.received_at LIMIT 1 FOR UPDATE OF d SKIP LOCKED`,
		p.OrgID, *in.FromFacilityID, *in.ToFacilityID, *in.TransporterID, *in.SessionID, form, at,
		arrivalAfter.Seconds(), arrivalBefore.Seconds(), slip).
		Scan(&arrivalID, &receivedText, &receivedSacks, &toleranceText, &minKg, &maxKg)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	received, _ := money.ParseWeight(receivedText)
	limit, err := parseWeightLimit(toleranceText, minKg, maxKg)
	if err != nil {
		return nil, err
	}
	v := CompareWeights(weight, received, limit)
	varianceStatus := "within_tolerance"
	if v.Flagged {
		varianceStatus = "flagged"
	}
	feeAmount, feeCurrency, feeRateID, feeRateVersion, feeProblem, err := priceLoad(ctx, tx, p.OrgID, loadFacts{
		SessionID: *in.SessionID, FromID: *in.FromFacilityID, ToID: *in.ToFacilityID, Form: form, Vehicle: vehicle,
		DispatchedAt: at, Sacks: in.Sacks}, received, receivedSacks)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx,
		`UPDATE dispatches SET slip_number = $2, sacks = $3, dispatched_kg = $4::numeric, dispatched_by_member_id = $5, device_id = $6,
		   dispatched_at = $7, notes = $8, vehicle_type = $9, arrival_only = false, slip_attached_at = now(), slip_client_id = $10,
		   variance_kg = $11::numeric, variance_percent = $12::numeric, tolerance_percent = $13::numeric, variance_status = $14,
		   allowed_difference_kg = $15::numeric, fee_rate_id = $16, fee_rate_version = $17, fee_currency = $18,
		   fee_amount = $19::numeric, fee_problem = $20
		 WHERE id = $1`,
		arrivalID, slip, in.Sacks, weight.String(), memberID, deviceID, at, optString(in.Notes), vehicle, clientID,
		signedGrams(v.Grams), money.Cents(v.PercentBP).String(), money.Cents(limit.PercentBP).String(), varianceStatus,
		v.Allowed.String(), feeRateID, feeRateVersion, feeCurrency, feeAmount, feeProblem)
	if db.IsUniqueViolation(err) {
		return nil, httpx.Conflict("slip_number_taken", "Another dispatch already has slip number "+slip+".")
	}
	if err != nil {
		return nil, err
	}
	if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "dispatch.attach_slip",
		EntityType: "dispatch", EntityID: arrivalID, RequestID: "",
		Data: map[string]any{"slip_number": slip, "dispatched_kg": weight.String(), "received_kg": received.String(),
			"variance_status": varianceStatus, "client_id": clientID}}); err != nil {
		return nil, err
	}
	return loadDispatch(ctx, tx, p.OrgID, arrivalID)
}
