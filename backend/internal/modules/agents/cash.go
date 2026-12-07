package agents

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
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// Agent money. Three things move:
//
//   Float      the cooperative's cash, handed to the agent by the accountant
//              (kind 'issued') and handed back (kind 'returned'). What the
//              agent spent is not recorded again here: deliveries, farmer
//              payments and transporter payments already say
//              cash_source = 'cooperative_float', so the cash in hand is
//              issued - returned - spent.
//
//   Own money  deliveries and payments with cash_source = 'agent_own' — to a
//              farmer or to a transporter — the agent's own notes, which the
//              cooperative owes back.
//
//   Commission agent_commissions rows, one per delivery, at the rate on the
//              agent's profile when it was recorded.
//
// Own money and commission are paid through a settlement: the accountant draws
// one up, the finance manager approves it (cash.reimburse.approve) and the
// accountant marks it paid. Its items name every delivery, payment and accrual
// it covers, so nothing is ever paid twice.

// Money is an agent's cash position in one season. Every amount is a decimal
// string in the session's currency.
// MoneySite is a site an agent works at today, so a screen that hands them cash knows where, without
// needing the right to read the agent's whole profile (the accountant does not have it).
type MoneySite struct {
	FacilityID   uuid.UUID `json:"facility_id"`
	FacilityName string    `json:"facility_name"`
}

type Money struct {
	AgentID         uuid.UUID `json:"agent_id"`
	AgentCode       string    `json:"agent_code"`
	FullName        string    `json:"full_name"`
	SessionID       uuid.UUID `json:"session_id"`
	Currency        string    `json:"currency"`
	CommissionPerKg string    `json:"commission_per_kg"`
	// Sites are where the agent works now. Cash is handed over for one of them.
	Sites []MoneySite `json:"sites"`

	FloatIssued   string `json:"float_issued"`
	FloatReturned string `json:"float_returned"`
	/** Paid to farmers out of the cooperative's float. */
	FloatSpent  string `json:"float_spent"`
	FloatInHand string `json:"float_in_hand"`

	OwnMoneySpent string `json:"own_money_spent"`

	CommissionEarned string `json:"commission_earned"`
	/** Kilos the commission was earned on. */
	CommissionKg string `json:"commission_kg"`

	/** Own money and commission not on any statement yet: what a new one would cover. */
	OwedUnclaimed string `json:"owed_unclaimed"`
	/** On a statement that is approved or waiting for approval. */
	AwaitingPayment string `json:"awaiting_payment"`
	/** Already paid out through a statement. */
	Paid string `json:"paid"`

	Deliveries int `json:"deliveries"`

	// What the washing station's weights account for, of the cooperative's
	// cash used: for each site that sent this agent's loads, the kilos weighed
	// x that site's value in the season. StationUnpricedKg are kilos from sites
	// with no value, which account for nothing yet. FloatUnexplained is
	// FloatSpent - StationValue, negative when what arrived is worth more. The
	// last two are null while no value applies.
	StationKg         string        `json:"station_kg"`
	StationUnpricedKg string        `json:"station_unpriced_kg"`
	StationLoads      int           `json:"station_loads"`
	OnTheWayKg        string        `json:"on_the_way_kg"`
	StationLines      []StationLine `json:"station_lines"`
	StationValue      *string       `json:"station_value"`
	FloatUnexplained  *string       `json:"float_unexplained"`
}

type FloatInput struct {
	SessionID  *uuid.UUID `json:"session_id"`
	FacilityID *uuid.UUID `json:"facility_id" binding:"required"`
	Kind       string     `json:"kind" binding:"required,oneof=issued returned"`
	Amount     string     `json:"amount" binding:"required,max=20"`
	Method     string     `json:"method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	Reference  string     `json:"reference" binding:"max=100"`
	Note       string     `json:"note" binding:"max=500"`
}

type FloatMovement struct {
	ID         uuid.UUID `json:"id"`
	AgentID    uuid.UUID `json:"agent_id"`
	SessionID  uuid.UUID `json:"session_id"`
	FacilityID uuid.UUID `json:"facility_id"`
	Kind       string    `json:"kind"`
	Currency   string    `json:"currency"`
	Amount     string    `json:"amount"`
	Method     string    `json:"method"`
	Reference  *string   `json:"reference"`
	Note       *string   `json:"note"`
	RecordedAt time.Time `json:"recorded_at"`
}

// session resolves the season to work in: the one asked for, else the
// organization's open (or closing) season.
func session(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, want *uuid.UUID) (uuid.UUID, string, error) {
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
		return uuid.Nil, "", httpx.Conflict("no_open_session", "There is no open season to record agent money in.")
	}
	return id, currency, err
}

func parseAmount(field, v string) (money.Cents, error) {
	c, err := money.ParseAmount(strings.TrimSpace(v))
	if err != nil || c <= 0 {
		return 0, httpx.FieldErr(field, "must be an amount greater than zero")
	}
	return c, nil
}

// IssueFloat records cash given to an agent, or cash they handed back.
func (s *Service) IssueFloat(ctx context.Context, p *authz.Principal, agentID uuid.UUID, in FloatInput, m Meta) (*FloatMovement, error) {
	if !p.Grants.HasAt("cash.float.issue", *in.FacilityID) {
		return nil, httpx.Forbidden("permission_denied", "You cannot hand out cooperative cash at this site.")
	}
	amount, err := parseAmount("amount", in.Amount)
	if err != nil {
		return nil, err
	}
	var out *FloatMovement
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, agentID)
		if err != nil {
			return err
		}
		if a.Status != "active" {
			return httpx.Conflict("agent_inactive", "This agent is not active.")
		}
		atSite := false
		for _, as := range a.Assignments {
			if as.Active() && as.FacilityID == *in.FacilityID {
				atSite = true
			}
		}
		if !atSite {
			return httpx.Conflict("not_assigned_to_site", "This agent does not work at that site.")
		}
		sessionID, currency, err := session(ctx, tx, p.OrgID, in.SessionID)
		if err != nil {
			return err
		}
		// Nobody can hand back cash they are not holding.
		if in.Kind == "returned" {
			// Held so a payment arriving at the same moment cannot spend it too.
			if _, _, err := agentcash.Lock(ctx, tx, p.OrgID, a.MemberID); err != nil {
				return err
			}
			pos, err := loadMoney(ctx, tx, p.OrgID, agentID, sessionID, currency)
			if err != nil {
				return err
			}
			inHand, err := money.ParseAmount(pos.FloatInHand)
			if err != nil {
				return err
			}
			if amount > inHand {
				return &httpx.Error{Status: 422, Code: "more_than_in_hand",
					Detail:  "That is more than the agent is holding (" + inHand.Format(currency) + ").",
					Details: map[string]any{"float_in_hand": pos.FloatInHand}}
			}
		}
		id := ids.New()
		if _, err := tx.Exec(ctx,
			`INSERT INTO agent_cash_floats (id, organization_id, agent_id, session_id, facility_id, kind, currency,
			   amount, method, reference, note, recorded_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11, $12)`,
			id, p.OrgID, agentID, sessionID, *in.FacilityID, in.Kind, currency, amount.String(),
			defaultStr(in.Method, "cash"), optString(in.Reference), optString(in.Note), p.UserID); err != nil {
			return err
		}
		// The books: cash handed to an agent stays the cooperative's, but it is now in their pocket.
		debit, credit := ledger.AgentFloat, ledger.MethodAccount(defaultStr(in.Method, "cash"))
		memo := "Cash handed to an agent"
		if in.Kind == "returned" {
			debit, credit, memo = credit, debit, "Cash handed back by an agent"
		}
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: *in.FacilityID, SessionID: sessionID,
			Date: time.Now().UTC().Truncate(24 * time.Hour), Memo: memo, SourceType: "agent_cash_float", SourceID: id, ActorID: p.UserID},
			debit, credit, amount); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.cash_float." + in.Kind,
			EntityType: "field_agent", EntityID: agentID, RequestID: m.RequestID,
			Data: map[string]any{"amount": amount.Format(currency), "session_id": sessionID, "facility_id": *in.FacilityID,
				"method": defaultStr(in.Method, "cash"), "reference": in.Reference}}); err != nil {
			return err
		}
		out, err = loadMovement(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func loadMovement(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*FloatMovement, error) {
	var f FloatMovement
	err := tx.QueryRow(ctx,
		`SELECT id, agent_id, session_id, facility_id, kind, currency, amount::text, method, reference, note, recorded_at
		   FROM agent_cash_floats WHERE id = $1 AND organization_id = $2`, id, orgID).
		Scan(&f.ID, &f.AgentID, &f.SessionID, &f.FacilityID, &f.Kind, &f.Currency, &f.Amount, &f.Method,
			&f.Reference, &f.Note, &f.RecordedAt)
	return &f, err
}

// Movements lists the float handed out and handed back, newest first.
func (s *Service) Movements(ctx context.Context, p *authz.Principal, agentID uuid.UUID, wantSession *uuid.UUID) ([]FloatMovement, error) {
	var out []FloatMovement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, agentID)
		if err != nil {
			return err
		}
		if a.MemberID != p.MemberID && !canSeeMoney(p, a) {
			return httpx.ErrNotFound
		}
		sessionID, _, err := session(ctx, tx, p.OrgID, wantSession)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT id, agent_id, session_id, facility_id, kind, currency, amount::text, method, reference, note, recorded_at
			   FROM agent_cash_floats
			  WHERE organization_id = $1 AND agent_id = $2 AND session_id = $3
			  ORDER BY recorded_at DESC, id DESC`, p.OrgID, agentID, sessionID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (FloatMovement, error) {
			var f FloatMovement
			err := r.Scan(&f.ID, &f.AgentID, &f.SessionID, &f.FacilityID, &f.Kind, &f.Currency, &f.Amount, &f.Method,
				&f.Reference, &f.Note, &f.RecordedAt)
			return f, err
		})
		return err
	})
	if out == nil {
		out = []FloatMovement{}
	}
	return out, err
}

// sums runs a query whose columns are decimal strings and returns them as
// amounts, so every total in here goes through the same parsing as money sent
// to the API.
func sums(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]money.Cents, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, pgx.ErrNoRows
	}
	values, err := rows.Values()
	if err != nil {
		return nil, err
	}
	out := make([]money.Cents, len(values))
	for i, v := range values {
		text, ok := v.(string)
		if !ok {
			return nil, errors.New("sums: column is not a decimal string")
		}
		if out[i], err = money.ParseAmount(text); err != nil {
			return nil, err
		}
	}
	return out, rows.Err()
}

// loadMoney adds up one agent's cash position in a season. The numbers come
// from the records themselves (floats, deliveries, payments, accruals), never
// from a running total that could drift.
func loadMoney(ctx context.Context, tx pgx.Tx, orgID, agentID, sessionID uuid.UUID, currency string) (*Money, error) {
	pos := Money{AgentID: agentID, SessionID: sessionID, Currency: currency}
	var memberID uuid.UUID
	if err := tx.QueryRow(ctx,
		`SELECT a.agent_code, a.member_id, u.full_name, a.commission_per_kg::text
		   FROM field_agents a
		   JOIN organization_members m ON m.id = a.member_id
		   JOIN users u ON u.id = m.user_id
		  WHERE a.id = $1 AND a.organization_id = $2`, agentID, orgID).
		Scan(&pos.AgentCode, &memberID, &pos.FullName, &pos.CommissionPerKg); err != nil {
		return nil, err
	}

	// The cooperative's cash: handed out, handed back.
	floats, err := sums(ctx, tx,
		`SELECT COALESCE(sum(amount) FILTER (WHERE kind = 'issued'), 0)::text,
		        COALESCE(sum(amount) FILTER (WHERE kind = 'returned'), 0)::text
		   FROM agent_cash_floats WHERE organization_id = $1 AND agent_id = $2 AND session_id = $3`,
		orgID, agentID, sessionID)
	if err != nil {
		return nil, err
	}

	// Cash they handed to farmers and transporters, by whose money it was.
	spent, own, err := agentcash.Spent(ctx, tx, orgID, memberID, sessionID)
	if err != nil {
		return nil, err
	}

	// Commission earned, and the kilos behind it.
	var earnedText, kgText string
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(sum(amount), 0)::text, COALESCE(sum(net_kg), 0)::text, count(*)
		   FROM agent_commissions
		  WHERE organization_id = $1 AND agent_id = $2 AND session_id = $3 AND status = 'earned'`,
		orgID, agentID, sessionID).Scan(&earnedText, &kgText, &pos.Deliveries); err != nil {
		return nil, err
	}
	earned, err := money.ParseAmount(earnedText)
	if err != nil {
		return nil, err
	}
	kg, err := money.ParseWeight(kgText)
	if err != nil {
		return nil, err
	}

	// What statements have already taken care of.
	settled, err := sums(ctx, tx,
		`SELECT COALESCE(sum(i.amount), 0)::text,
		        COALESCE(sum(i.amount) FILTER (WHERE st.status IN ('pending_approval', 'approved')), 0)::text,
		        COALESCE(sum(i.amount) FILTER (WHERE st.status = 'paid'), 0)::text
		   FROM agent_settlement_items i
		   JOIN agent_settlements st ON st.id = i.settlement_id AND st.organization_id = i.organization_id
		  WHERE i.organization_id = $1 AND st.agent_id = $2 AND st.session_id = $3 AND NOT i.voided`,
		orgID, agentID, sessionID)
	if err != nil {
		return nil, err
	}

	issued, returned := floats[0], floats[1]
	claimed, awaiting, paid := settled[0], settled[1], settled[2]
	pos.FloatIssued, pos.FloatReturned, pos.FloatSpent = issued.String(), returned.String(), spent.String()
	pos.FloatInHand = (issued - returned - spent).String()
	pos.OwnMoneySpent = own.String()
	pos.CommissionEarned, pos.CommissionKg = earned.String(), kg.String()
	pos.OwedUnclaimed = (own + earned - claimed).String()
	pos.AwaitingPayment, pos.Paid = awaiting.String(), paid.String()
	sites, err := tx.Query(ctx,
		`SELECT f.id, f.name FROM agent_assignments x JOIN facilities f ON f.id = x.facility_id
		  WHERE x.agent_id = $1 AND x.organization_id = $2 AND x.ended_at IS NULL ORDER BY f.name`, agentID, orgID)
	if err != nil {
		return nil, err
	}
	pos.Sites, err = pgx.CollectRows(sites, func(r pgx.CollectableRow) (MoneySite, error) {
		var site MoneySite
		err := r.Scan(&site.FacilityID, &site.FacilityName)
		return site, err
	})
	if err != nil {
		return nil, err
	}
	if pos.Sites == nil {
		pos.Sites = []MoneySite{}
	}
	if err := stationAccount(ctx, tx, orgID, memberID, sessionID, currency, spent, &pos); err != nil {
		return nil, err
	}
	return &pos, nil
}

// moneyPermissions: who may look at an agent's cash position. agent.read is the
// manager's view; the accountant and the site manager get it from the cash
// permissions they already need to do the work, without being given the rest
// of an agent's profile.
var moneyPermissions = []string{"agent.read", "cash.count", "cash.float.issue", "payment.create", "cash.reimburse.approve"}

// canSeeMoney: one of moneyPermissions organization-wide, or at a site the agent works at.
func canSeeMoney(p *authz.Principal, a *Agent) bool {
	for _, perm := range moneyPermissions {
		if p.Grants.HasOrgWide(perm) {
			return true
		}
		for _, as := range a.Assignments {
			if as.Active() && p.Grants.HasAt(perm, as.FacilityID) {
				return true
			}
		}
	}
	return false
}

// Position is one agent's cash position, for the dashboard and for the agent's
// own phone.
func (s *Service) Position(ctx context.Context, p *authz.Principal, agentID uuid.UUID, wantSession *uuid.UUID) (*Money, error) {
	var out *Money
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, agentID)
		if err != nil {
			return err
		}
		// An agent always sees their own money; otherwise the cash permissions decide.
		if a.MemberID != p.MemberID && !canSeeMoney(p, a) {
			return httpx.ErrNotFound
		}
		sessionID, currency, err := session(ctx, tx, p.OrgID, wantSession)
		if err != nil {
			return err
		}
		out, err = loadMoney(ctx, tx, p.OrgID, agentID, sessionID, currency)
		return err
	})
	return out, err
}

// MyPosition is the cash position of the agent who is calling (the field app).
func (s *Service) MyPosition(ctx context.Context, p *authz.Principal, wantSession *uuid.UUID) (*Money, error) {
	var out *Money
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var agentID uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM field_agents WHERE organization_id = $1 AND member_id = $2`,
			p.OrgID, p.MemberID).Scan(&agentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound // the caller is not a field agent
		}
		if err != nil {
			return err
		}
		sessionID, currency, err := session(ctx, tx, p.OrgID, wantSession)
		if err != nil {
			return err
		}
		out, err = loadMoney(ctx, tx, p.OrgID, agentID, sessionID, currency)
		return err
	})
	return out, err
}

// Positions lists every agent the caller may read, with their cash position:
// the accountant's view of who is holding cooperative money and who is owed.
func (s *Service) Positions(ctx context.Context, p *authz.Principal, wantSession *uuid.UUID, facilityID *uuid.UUID) ([]Money, error) {
	out := []Money{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		sessionID, currency, err := session(ctx, tx, p.OrgID, wantSession)
		if err != nil {
			return err
		}
		all, allowed := p.Grants.FacilityScopeAny(moneyPermissions...)
		rows, err := tx.Query(ctx,
			`SELECT a.id FROM field_agents a
			  WHERE a.organization_id = $1
			    AND ($2::bool OR EXISTS (SELECT 1 FROM agent_assignments x
			                              WHERE x.agent_id = a.id AND x.ended_at IS NULL AND x.facility_id = ANY ($3::uuid[])))
			    AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM agent_assignments x
			                                      WHERE x.agent_id = a.id AND x.ended_at IS NULL AND x.facility_id = $4))
			  ORDER BY a.agent_code`, p.OrgID, all, db.UUIDStrings(allowed), facilityID)
		if err != nil {
			return err
		}
		agentIDs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (uuid.UUID, error) {
			var id uuid.UUID
			err := r.Scan(&id)
			return id, err
		})
		if err != nil {
			return err
		}
		for _, id := range agentIDs {
			pos, err := loadMoney(ctx, tx, p.OrgID, id, sessionID, currency)
			if err != nil {
				return err
			}
			out = append(out, *pos)
		}
		return nil
	})
	return out, err
}
