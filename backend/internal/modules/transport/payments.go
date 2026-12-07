package transport

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/agentcash"
	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// Paying the transporter.
//
// The fee for a trip is worked out when the coffee is handed over at the site
// (see calcTripFee): what the whole trip earns, split between the farmers and
// the cooperative. In the field it is the **agent** who hands the cash over,
// out of the float the cooperative gave them — so a payment reduces the agent's
// cash in hand, and one made out of the agent's own pocket is money the
// cooperative owes them back.
//
// What a transporter is owed is therefore: the fees on their handed-over trips
// to this site this season, less what has already been paid to them.

// TransporterFees is the one page an agent needs before paying somebody.
type TransporterFees struct {
	TransporterID   uuid.UUID `json:"transporter_id"`
	TransporterCode string    `json:"transporter_code"`
	Name            string    `json:"name"`
	Phone           *string   `json:"phone"`
	SessionID       uuid.UUID `json:"session_id"`
	FacilityID      uuid.UUID `json:"facility_id"`
	Currency        string    `json:"currency"`

	/** Coffee they carried and that was weighed in at the site. */
	DeliveredKg string `json:"delivered_kg"`
	Trips       int    `json:"trips"`
	/** Trips whose fee could not be worked out because no rate was approved. */
	TripsWithoutRate int `json:"trips_without_rate"`

	/** The fee earned, and who bears it: the farmers' share and the cooperative's. */
	FeeTotal         string `json:"fee_total"`
	FarmerShare      string `json:"farmer_share"`
	CooperativeShare string `json:"cooperative_share"`

	/** Paid so far, by whose money, and what is left. */
	Paid          string `json:"paid"`
	PaidFromFloat string `json:"paid_from_float"`
	PaidFromOwn   string `json:"paid_from_own_money"`
	Balance       string `json:"balance"`

	Payments []TransporterPayment `json:"payments"`
}

type TransporterPayment struct {
	ID         uuid.UUID `json:"id"`
	CashSource string    `json:"cash_source"`
	Currency   string    `json:"currency"`
	Amount     string    `json:"amount"`
	Note       *string   `json:"note"`
	PaidAt     time.Time `json:"paid_at"`
}

type PayTransporterInput struct {
	// ID is the client transaction id; sending it again returns the stored payment.
	ID         *uuid.UUID `json:"id"`
	SessionID  *uuid.UUID `json:"session_id"`
	FacilityID *uuid.UUID `json:"facility_id" binding:"required"`
	CashSource string     `json:"cash_source" binding:"required,oneof=cooperative_float agent_own"`
	Amount     string     `json:"amount" binding:"required,max=20"`
	Note       string     `json:"note" binding:"max=500"`
	PaidAt     *time.Time `json:"paid_at"`
}

// OfflinePaymentInput is a payment recorded on a phone: the same fields, with
// the transporter named in the body because a sync push has no path for it.
type OfflinePaymentInput struct {
	TransporterID *uuid.UUID `json:"transporter_id" binding:"required"`
	PayTransporterInput
}

// Fees is what this transporter has earned at a site this season, and what is
// left to pay them.
func (s *Service) Fees(ctx context.Context, p *authz.Principal, transporterID uuid.UUID,
	facilityID *uuid.UUID, sessionID *uuid.UUID) (*TransporterFees, error) {
	var out *TransporterFees
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		t, err := loadDetail(ctx, tx, p.OrgID, transporterID)
		if err != nil {
			return err
		}
		if !visible(p, t) {
			return httpx.ErrNotFound
		}
		site, err := feeSite(p, t, facilityID)
		if err != nil {
			return err
		}
		session, currency, err := seasonFor(ctx, tx, p.OrgID, sessionID)
		if err != nil {
			return err
		}
		f := TransporterFees{
			TransporterID: t.ID, TransporterCode: t.TransporterCode, Name: t.Name, Phone: t.Phone,
			SessionID: session, FacilityID: site, Currency: currency,
		}

		// What they carried, and what it earned. A trip with no approved rate
		// is counted apart: the fee is not zero, it is unknown.
		var deliveredKg, fee, farmer, coop string
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(d.total_net_kg), 0)::text,
			        COALESCE(sum(tf.amount), 0)::text,
			        COALESCE(sum(tf.farmer_amount), 0)::text,
			        COALESCE(sum(tf.cooperative_amount), 0)::text
			   FROM transport_fees tf
			   JOIN deliveries d ON d.id = tf.delivery_id AND d.organization_id = tf.organization_id
			  WHERE tf.organization_id = $1 AND tf.transporter_id = $2 AND tf.status <> 'reversed'
			    AND d.session_id = $3 AND d.facility_id = $4`,
			p.OrgID, transporterID, session, site).Scan(&deliveredKg, &fee, &farmer, &coop); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FILTER (WHERE fee_status = 'calculated'), count(*) FILTER (WHERE fee_status = 'no_rate')
			   FROM transport_trips
			  WHERE organization_id = $1 AND transporter_id = $2 AND session_id = $3 AND facility_id = $4
			    AND status = 'handed_over'`,
			p.OrgID, transporterID, session, site).Scan(&f.Trips, &f.TripsWithoutRate); err != nil {
			return err
		}

		// Loads the site sent with them to a washing station. The fee is on the
		// station's weight, so a load earns once it has been received there, and
		// the cooperative bears all of it. Each priced load counts as a trip.
		var loadKg, loadFee string
		var loads, loadsWithoutRate int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(received_kg) FILTER (WHERE fee_amount IS NOT NULL), 0)::text,
			        COALESCE(sum(fee_amount), 0)::text,
			        count(*) FILTER (WHERE fee_amount IS NOT NULL),
			        count(*) FILTER (WHERE status = 'received' AND fee_amount IS NULL)
			   FROM dispatches
			  WHERE organization_id = $1 AND transporter_id = $2 AND session_id = $3 AND from_facility_id = $4`,
			p.OrgID, transporterID, session, site).Scan(&loadKg, &loadFee, &loads, &loadsWithoutRate); err != nil {
			return err
		}
		f.Trips += loads
		f.TripsWithoutRate += loadsWithoutRate

		rows, err := tx.Query(ctx,
			`SELECT id, cash_source, currency, amount::text, note, paid_at
			   FROM transporter_payments
			  WHERE organization_id = $1 AND transporter_id = $2 AND session_id = $3 AND facility_id = $4
			  ORDER BY paid_at DESC`, p.OrgID, transporterID, session, site)
		if err != nil {
			return err
		}
		if f.Payments, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (TransporterPayment, error) {
			var v TransporterPayment
			err := r.Scan(&v.ID, &v.CashSource, &v.Currency, &v.Amount, &v.Note, &v.PaidAt)
			return v, err
		}); err != nil {
			return err
		}

		feeTotal, err := money.ParseAmount(fee)
		if err != nil {
			return err
		}
		fromLoads, err := money.ParseAmount(loadFee)
		if err != nil {
			return err
		}
		coopShare, err := money.ParseAmount(coop)
		if err != nil {
			return err
		}
		pickupGrams, err := money.ParseWeight(deliveredKg)
		if err != nil {
			return err
		}
		loadGrams, err := money.ParseWeight(loadKg)
		if err != nil {
			return err
		}
		feeTotal += fromLoads
		farmerShare, err := money.ParseAmount(farmer)
		if err != nil {
			return err
		}
		// All through the same formatting, so a share of nothing reads "0.00".
		fee, coop, farmer = feeTotal.String(), (coopShare + fromLoads).String(), farmerShare.String()
		deliveredKg = (pickupGrams + loadGrams).String()
		var paid, fromFloat, fromOwn money.Cents
		for _, v := range f.Payments {
			amount, err := money.ParseAmount(v.Amount)
			if err != nil {
				return err
			}
			paid += amount
			if v.CashSource == "agent_own" {
				fromOwn += amount
			} else {
				fromFloat += amount
			}
		}
		f.DeliveredKg, f.FeeTotal, f.FarmerShare, f.CooperativeShare = deliveredKg, fee, farmer, coop
		f.Paid, f.PaidFromFloat, f.PaidFromOwn = paid.String(), fromFloat.String(), fromOwn.String()
		f.Balance = (feeTotal - paid).String()
		out = &f
		return nil
	})
	return out, err
}

// feeSite: the site to report on. Without one, the transporter's only current
// site the caller may read — an agent works at one place at a time.
func feeSite(p *authz.Principal, t *Transporter, want *uuid.UUID) (uuid.UUID, error) {
	allowed := make([]uuid.UUID, 0, len(t.Assignments))
	for _, a := range t.Assignments {
		if a.Active() && (p.Grants.HasAt("transporter.read", a.FacilityID) || p.Grants.HasAt("collection.create", a.FacilityID)) {
			allowed = append(allowed, a.FacilityID)
		}
	}
	if want != nil {
		for _, id := range allowed {
			if id == *want {
				return id, nil
			}
		}
		return uuid.Nil, httpx.Forbidden("not_assigned_to_site", "This transporter does not work at that site.")
	}
	if len(allowed) == 0 {
		return uuid.Nil, httpx.ErrNotFound
	}
	return allowed[0], nil
}

// seasonFor resolves the season: the one asked for, else the open one.
func seasonFor(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, want *uuid.UUID) (uuid.UUID, string, error) {
	var id uuid.UUID
	var currency string
	var err error
	if want != nil {
		err = tx.QueryRow(ctx, `SELECT id, currency FROM coffee_sessions WHERE id = $1 AND organization_id = $2`,
			*want, orgID).Scan(&id, &currency)
	} else {
		err = tx.QueryRow(ctx,
			`SELECT id, currency FROM coffee_sessions
			  WHERE organization_id = $1 AND status IN ('open', 'closing_pending')
			  ORDER BY starts_on DESC LIMIT 1`, orgID).Scan(&id, &currency)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", httpx.Conflict("no_open_session", "There is no open season to count transport fees in.")
	}
	return id, currency, err
}

// PayTransporter records cash the agent handed to a transporter. created=false
// means the payment id already existed (the phone sent it twice).
func (s *Service) PayTransporter(ctx context.Context, p *authz.Principal, transporterID uuid.UUID,
	in PayTransporterInput, deviceID *uuid.UUID, m Meta) (*TransporterPayment, bool, error) {
	if in.ID == nil {
		return nil, false, httpx.FieldErr("id", "is required")
	}
	if !p.Grants.HasAt("collection.create", *in.FacilityID) && !p.Grants.HasAt("transport.pay", *in.FacilityID) {
		return nil, false, httpx.Forbidden("not_assigned_to_site", "You are not allowed to pay transporters at this site.")
	}
	amount, err := money.ParseAmount(strings.TrimSpace(in.Amount))
	if err != nil || amount <= 0 {
		return nil, false, httpx.FieldErr("amount", "must be an amount greater than zero")
	}

	var out *TransporterPayment
	created := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		existing, err := loadPayment(ctx, tx, p.OrgID, *in.ID)
		if err == nil {
			out = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		t, err := loadDetail(ctx, tx, p.OrgID, transporterID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpx.Error{Status: 422, Code: "transporter_not_found", Detail: "That transporter does not exist."}
		}
		if err != nil {
			return err
		}
		if t.Status != "active" {
			return &httpx.Error{Status: 422, Code: "transporter_not_active", Detail: "That transporter is not active."}
		}
		session, currency, err := seasonFor(ctx, tx, p.OrgID, in.SessionID)
		if err != nil {
			return err
		}
		if in.CashSource == agentcash.CooperativeFloat {
			if err := agentcash.RequireFloat(ctx, tx, p.OrgID, p.MemberID, session, currency, amount); err != nil {
				return err
			}
		}
		paidAt := time.Now()
		if in.PaidAt != nil {
			paidAt = *in.PaidAt
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO transporter_payments (id, organization_id, transporter_id, session_id, facility_id,
			   paid_by_member_id, device_id, cash_source, currency, amount, note, paid_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11, $12)`,
			*in.ID, p.OrgID, transporterID, session, *in.FacilityID, p.MemberID, deviceID,
			in.CashSource, currency, amount.String(), optString(in.Note), paidAt); err != nil {
			return err
		}
		// The books: transport is a cost of buying the coffee, paid out of the agent's float or pocket.
		credit := ledger.AgentFloat
		if in.CashSource == "agent_own" {
			credit = ledger.OwedAgents
		}
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: *in.FacilityID, SessionID: session, Date: paidAt.UTC().Truncate(24 * time.Hour),
			Memo: "Transporter paid", SourceType: "transporter_payment", SourceID: *in.ID, ActorID: p.UserID},
			ledger.Transport, credit, amount); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transporter_payment.create",
			EntityType: "transporter_payment", EntityID: *in.ID, RequestID: m.RequestID,
			Data: map[string]any{"transporter_id": transporterID, "session_id": session, "facility_id": *in.FacilityID,
				"amount": amount.Format(currency), "cash_source": in.CashSource}}); err != nil {
			return err
		}
		created = true
		out, err = loadPayment(ctx, tx, p.OrgID, *in.ID)
		return err
	})
	return out, created, err
}

func loadPayment(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*TransporterPayment, error) {
	var v TransporterPayment
	err := tx.QueryRow(ctx,
		`SELECT id, cash_source, currency, amount::text, note, paid_at
		   FROM transporter_payments WHERE id = $1 AND organization_id = $2`, id, orgID).
		Scan(&v.ID, &v.CashSource, &v.Currency, &v.Amount, &v.Note, &v.PaidAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}
