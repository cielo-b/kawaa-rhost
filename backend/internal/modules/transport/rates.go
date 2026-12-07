package transport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/approval"
	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

var ratesTable = approval.Table{Name: "transport_rates"}

// Rate is one version of a site transport rate.
type Rate struct {
	ID                 uuid.UUID  `json:"id"`
	SessionID          uuid.UUID  `json:"session_id"`
	FacilityID         uuid.UUID  `json:"facility_id"`
	FacilityCode       string     `json:"facility_code"`
	Zone               *string    `json:"zone"`         // null = whole site
	VehicleType        *string    `json:"vehicle_type"` // null = any vehicle
	CoffeeForm         string     `json:"coffee_form"`
	Version            int        `json:"version"`
	Currency           string     `json:"currency"`
	Model              string     `json:"model"`
	Rate               string     `json:"rate"`
	MinimumPerTrip     *string    `json:"minimum_per_trip"`
	Payer              string     `json:"payer"`
	FarmerSharePercent *string    `json:"farmer_share_percent"`
	EffectiveFrom      time.Time  `json:"effective_from"`
	Status             string     `json:"status"`
	Notes              *string    `json:"notes"`
	CreatedBy          *uuid.UUID `json:"created_by"`
	CreatedAt          time.Time  `json:"created_at"`
	DecidedBy          *uuid.UUID `json:"decided_by"`
	DecidedAt          *time.Time `json:"decided_at"`
	DecisionReason     *string    `json:"decision_reason"`
	// Leg: farm_to_site (farmers' coffee to the site) or site_to_station (the
	// site's coffee to DestinationFacilityID, a washing station).
	Leg                   string     `json:"leg"`
	DestinationFacilityID *uuid.UUID `json:"destination_facility_id"`
}

// Transport legs a rate can apply to.
const (
	LegFarmToSite    = "farm_to_site"
	LegSiteToStation = "site_to_station"
)

const rateSelect = `
SELECT r.id, r.session_id, r.facility_id, f.code, r.zone, r.vehicle_type, r.coffee_form, r.version, r.currency, r.model,
       r.rate::text, r.minimum_per_trip::text, r.payer, r.farmer_share_percent::text, r.effective_from, r.status, r.notes,
       r.created_by, r.created_at, r.decided_by, r.decided_at, r.decision_reason, r.leg, r.destination_facility_id
  FROM transport_rates r JOIN facilities f ON f.id = r.facility_id`

func collectRates(rows pgx.Rows, err error) ([]Rate, error) {
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Rate])
	if out == nil {
		out = []Rate{}
	}
	return out, err
}

type RateEntry struct {
	FacilityID         *uuid.UUID `json:"facility_id" binding:"required"`
	Zone               string     `json:"zone" binding:"max=100"`
	VehicleType        string     `json:"vehicle_type" binding:"omitempty,oneof=foot bicycle motorcycle car pickup truck"`
	CoffeeForm         string     `json:"coffee_form" binding:"required,oneof=cherry wet_parchment dry_parchment green"`
	Model              string     `json:"model" binding:"required,oneof=per_kg per_sack per_trip per_kg_with_min"`
	Rate               string     `json:"rate" binding:"required,max=20"`
	MinimumPerTrip     string     `json:"minimum_per_trip" binding:"max=20"`
	Payer              string     `json:"payer" binding:"required,oneof=cooperative farmer split"`
	FarmerSharePercent string     `json:"farmer_share_percent" binding:"max=10"`
	EffectiveFrom      *time.Time `json:"effective_from"`
	Notes              string     `json:"notes" binding:"max=500"`
	// Leg defaults to farm_to_site. site_to_station needs DestinationFacilityID
	// (a washing station), payer cooperative and no zone.
	Leg                   string     `json:"leg" binding:"omitempty,oneof=farm_to_site site_to_station"`
	DestinationFacilityID *uuid.UUID `json:"destination_facility_id"`
}

type ProposeRatesInput struct {
	Entries []RateEntry `json:"entries" binding:"required,min=1,max=500,dive"`
}

// normalizeZone makes zones case- and spacing-insensitive ("Kinigi  Hill" = "kinigi hill").
func normalizeZone(z string) *string {
	v := strings.ToLower(strings.Join(strings.Fields(z), " "))
	if v == "" {
		return nil
	}
	return &v
}

func (s *Service) ProposeRates(ctx context.Context, p *authz.Principal, sessionID uuid.UUID, in ProposeRatesInput, m Meta) ([]Rate, error) {
	var out []Rate
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var status, currency string
		var needsApproval bool
		if err := tx.QueryRow(ctx, `SELECT s.status, s.currency, o.prices_need_approval
		    FROM coffee_sessions s JOIN organizations o ON o.id = s.organization_id
		   WHERE s.id = $1 AND s.organization_id = $2`,
			sessionID, p.OrgID).Scan(&status, &currency, &needsApproval); err != nil {
			return err
		}
		if status != "draft" && status != "open" {
			return httpx.Conflict("session_not_editable", "Transport rates can only be proposed for draft or open sessions.")
		}
		// The organization's four-eyes rule, the same setting coffee prices
		// read. A rate is approved on the way in only where the rule is off and
		// the proposer could have approved it anyway -- approving a rate needs
		// pricing.approve, so that is the permission checked.
		selfApprove := !needsApproval && p.Grants.HasOrgWide("pricing.approve")
		created := make([]uuid.UUID, 0, len(in.Entries))
		autoApproved := make([]uuid.UUID, 0, len(in.Entries))
		for i, e := range in.Entries {
			field := func(name string) string { return fmt.Sprintf("entries[%d].%s", i, name) }
			var inSession bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM session_sites WHERE session_id = $1 AND facility_id = $2)`,
				sessionID, *e.FacilityID).Scan(&inSession); err != nil {
				return err
			}
			if !inSession {
				return httpx.FieldErr(field("facility_id"), "site is not part of this session")
			}
			rate, err := money.ParseAmount(e.Rate)
			if err != nil {
				return httpx.FieldErr(field("rate"), err.Error())
			}
			var minimum *string
			if e.Model == "per_kg_with_min" {
				mc, err := money.ParseAmount(e.MinimumPerTrip)
				if err != nil {
					return httpx.FieldErr(field("minimum_per_trip"), "is required for per_kg_with_min: "+err.Error())
				}
				v := mc.String()
				minimum = &v
			} else if strings.TrimSpace(e.MinimumPerTrip) != "" {
				return httpx.FieldErr(field("minimum_per_trip"), "is only allowed with model per_kg_with_min")
			}
			var share *string
			if e.Payer == "split" {
				bp, err := money.ParsePercent(e.FarmerSharePercent)
				if err != nil || bp <= 0 || bp >= 10000 {
					return httpx.FieldErr(field("farmer_share_percent"), "is required for split and must be between 0 and 100")
				}
				v := money.Cents(bp).String()
				share = &v
			} else if strings.TrimSpace(e.FarmerSharePercent) != "" {
				return httpx.FieldErr(field("farmer_share_percent"), "is only allowed when payer is split")
			}
			var vehicle *string
			if e.VehicleType != "" {
				vehicle = &e.VehicleType
			}
			zone := normalizeZone(e.Zone)
			leg := e.Leg
			if leg == "" {
				leg = LegFarmToSite
			}
			if leg == LegSiteToStation {
				if e.DestinationFacilityID == nil {
					return httpx.FieldErr(field("destination_facility_id"), "is required for site_to_station rates")
				}
				var destType, destStatus string
				err := tx.QueryRow(ctx, `SELECT type, status FROM facilities WHERE id = $1 AND organization_id = $2`,
					*e.DestinationFacilityID, p.OrgID).Scan(&destType, &destStatus)
				if errors.Is(err, pgx.ErrNoRows) || (err == nil && destType != "washing_station") {
					return httpx.FieldErr(field("destination_facility_id"), "must be a washing station of this organization")
				}
				if err != nil {
					return err
				}
				if e.Payer != "cooperative" {
					return httpx.FieldErr(field("payer"), "must be cooperative for site_to_station rates (no farmer is involved)")
				}
				if zone != nil {
					return httpx.FieldErr(field("zone"), "is not used for site_to_station rates")
				}
			} else if e.DestinationFacilityID != nil {
				return httpx.FieldErr(field("destination_facility_id"), "is only used for site_to_station rates")
			}
			effective := time.Now()
			if e.EffectiveFrom != nil && e.EffectiveFrom.After(effective) {
				effective = *e.EffectiveFrom
			}
			var version int
			if err := tx.QueryRow(ctx,
				`SELECT COALESCE(MAX(version), 0) + 1 FROM transport_rates
				  WHERE session_id = $1 AND facility_id = $2 AND zone IS NOT DISTINCT FROM $3
				    AND vehicle_type IS NOT DISTINCT FROM $4 AND coffee_form = $5
				    AND leg = $6 AND destination_facility_id IS NOT DISTINCT FROM $7`,
				sessionID, *e.FacilityID, zone, vehicle, e.CoffeeForm, leg, e.DestinationFacilityID).Scan(&version); err != nil {
				return err
			}
			// There is no regulator floor on what a transporter is paid, so
			// unlike a coffee price there is nothing here to hold back.
			rateStatus := "pending_approval"
			var decidedBy *uuid.UUID
			var decidedAt *time.Time
			if selfApprove {
				now := time.Now()
				rateStatus = "approved"
				decidedBy, decidedAt = &p.UserID, &now
				// Approved records never take effect retroactively.
				if effective.Before(now) {
					effective = now
				}
			}
			id := ids.New()
			_, err = tx.Exec(ctx,
				`INSERT INTO transport_rates (id, organization_id, session_id, facility_id, zone, vehicle_type, coffee_form, version,
				   currency, model, rate, minimum_per_trip, payer, farmer_share_percent, effective_from, notes, created_by,
				   leg, destination_facility_id, status, decided_by, decided_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::numeric, $12::numeric, $13, $14::numeric, $15, $16, $17, $18, $19, $20, $21, $22)`,
				id, p.OrgID, sessionID, *e.FacilityID, zone, vehicle, e.CoffeeForm, version, currency, e.Model,
				rate.String(), minimum, e.Payer, share, effective, optString(e.Notes), p.UserID, leg, e.DestinationFacilityID,
				rateStatus, decidedBy, decidedAt)
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("concurrent_change", "A rate for the same site was proposed at the same moment, or twice in this request; retry.")
			}
			if err != nil {
				return err
			}
			created = append(created, id)
			if selfApprove {
				autoApproved = append(autoApproved, id)
			}
		}
		if len(autoApproved) > 0 {
			// A separate entry, so "who approved this rate" has one answer in
			// the audit log whether it happened here or on the rates screen.
			if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transport_rate.approve",
				EntityType: "coffee_session", EntityID: sessionID,
				Data:      map[string]any{"rate_ids": autoApproved, "self_approved": true},
				RequestID: m.RequestID}); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transport_rate.propose",
			EntityType: "coffee_session", EntityID: sessionID, Data: map[string]any{"rate_ids": created, "entries": in.Entries},
			RequestID: m.RequestID}); err != nil {
			return err
		}
		var err error
		out, err = collectRates(tx.Query(ctx, rateSelect+` WHERE r.id = ANY ($1::uuid[]) ORDER BY f.code, r.zone NULLS FIRST, r.vehicle_type NULLS FIRST`,
			db.UUIDStrings(created)))
		return err
	})
	return out, err
}

func (s *Service) DecideRates(ctx context.Context, p *authz.Principal, action string, in approval.Input, m Meta) ([]Rate, error) {
	var out []Rate
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := approval.Decide(ctx, tx, ratesTable, p.OrgID, p.UserID, action, in, 1); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transport_rate." + action,
			EntityType: "transport_rate", Data: map[string]any{"rate_ids": in.IDs, "reason": in.Reason}, RequestID: m.RequestID}); err != nil {
			return err
		}
		var err error
		out, err = collectRates(tx.Query(ctx, rateSelect+` WHERE r.id = ANY ($1::uuid[]) ORDER BY f.code`, db.UUIDStrings(in.IDs)))
		return err
	})
	return out, err
}

// ListRates returns every rate version in a session for the sites the caller may see.
func (s *Service) ListRates(ctx context.Context, p *authz.Principal, sessionID uuid.UUID, status string) ([]Rate, error) {
	all, allowed := p.Grants.FacilityScope("transporter.read")
	if !all && p.Grants.HasOrgWide("transport.rates.manage") {
		all = true
	}
	var out []Rate
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = collectRates(tx.Query(ctx, rateSelect+`
		  WHERE r.session_id = $1 AND r.organization_id = $2 AND ($3::bool OR r.facility_id = ANY ($4::uuid[]))
		    AND ($5::text = '' OR r.status = $5)
		  ORDER BY f.code, r.coffee_form, r.zone NULLS FIRST, r.vehicle_type NULLS FIRST, r.version DESC`,
			sessionID, p.OrgID, all, db.UUIDStrings(allowed), status))
		return err
	})
	return out, err
}

type RateQuery struct {
	SessionID, FacilityID uuid.UUID
	CoffeeForm            string
	Zone, VehicleType     string
	At                    time.Time
	// Leg defaults to farm_to_site; site_to_station also needs Destination.
	Leg         string
	Destination *uuid.UUID
}

// LookupRate returns the approved rate in force for a trip. The most specific
// rate wins: zone and vehicle match, then zone only, then vehicle only, then
// the site-wide rate. Without an approved rate there is no fee (404 no_approved_rate).
func (s *Service) LookupRate(ctx context.Context, p *authz.Principal, q RateQuery) (*Rate, error) {
	if !p.Grants.HasAt("transporter.read", q.FacilityID) && !p.Grants.HasOrgWide("transport.rates.manage") {
		return nil, httpx.Forbidden("permission_denied", "You cannot view transport rates for this site.")
	}
	var out *Rate
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = lookupRate(ctx, tx, p.OrgID, q)
		return err
	})
	return out, err
}

func lookupRate(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, q RateQuery) (*Rate, error) {
	zone := normalizeZone(q.Zone)
	var vehicle *string
	if q.VehicleType != "" {
		vehicle = &q.VehicleType
	}
	leg := q.Leg
	if leg == "" {
		leg = LegFarmToSite
	}
	rows, err := collectRates(tx.Query(ctx, rateSelect+`
	  WHERE r.organization_id = $1 AND r.session_id = $2 AND r.facility_id = $3 AND r.coffee_form = $4
	    AND r.status = 'approved' AND r.effective_from <= $5
	    AND (r.zone IS NULL OR r.zone = $6) AND (r.vehicle_type IS NULL OR r.vehicle_type = $7)
	    AND r.leg = $8 AND r.destination_facility_id IS NOT DISTINCT FROM $9
	  ORDER BY (r.zone IS NOT NULL) DESC, (r.vehicle_type IS NOT NULL) DESC, r.effective_from DESC, r.version DESC
	  LIMIT 1`, orgID, q.SessionID, q.FacilityID, q.CoffeeForm, q.At, zone, vehicle, leg, q.Destination))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, httpx.NotFound("no_approved_rate", "There is no approved transport rate for this site at that time.")
	}
	return &rows[0], nil
}
