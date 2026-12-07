// Package agents manages field agent profiles and their site assignments.
// An agent is an organization member who logs in to the field app; assigning
// them to a site grants the field_agent role there.
package agents

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
	"kawaa/internal/platform/siteaccess"
)

const roleCode = "field_agent"

type Service struct {
	pool      *pgxpool.Pool
	provision siteaccess.Provisioner
}

func NewService(pool *pgxpool.Pool, provision siteaccess.Provisioner) *Service {
	return &Service{pool: pool, provision: provision}
}

type Meta struct{ RequestID string }

type Agent struct {
	ID             uuid.UUID `json:"id"`
	AgentCode      string    `json:"agent_code"`
	MemberID       uuid.UUID `json:"member_id"`
	UserID         uuid.UUID `json:"user_id"`
	FullName       string    `json:"full_name"`
	Phone          *string   `json:"phone"`
	Email          *string   `json:"email"`
	EmploymentType string    `json:"employment_type"`
	// What the agent earns per kilo they buy, in the session's currency. "0.00"
	// means no commission. Set by an administrator; a change applies to the
	// deliveries recorded after it, never to what is already earned.
	CommissionPerKg string                  `json:"commission_per_kg"`
	PayoutMethod    string                  `json:"payout_method"`
	PayoutAccount   *string                 `json:"payout_account"`
	Status          string                  `json:"status"`
	Notes           *string                 `json:"notes"`
	Assignments     []siteaccess.Assignment `json:"assignments"` // lists: current only; detail: full history
	// DeliveryStations are the washing stations the agent may send coffee to; none means any.
	DeliveryStations []siteaccess.DeliveryStation `json:"delivery_stations"`
	CreatedAt        time.Time                    `json:"created_at"`
	UpdatedAt        time.Time                    `json:"updated_at"`
}

type CreateAgentInput struct {
	// Exactly one of MemberID (an existing member) or User (create or link a login).
	MemberID    *uuid.UUID            `json:"member_id"`
	User        *siteaccess.NewMember `json:"user"`
	FacilityIDs []uuid.UUID           `json:"facility_ids" binding:"required,min=1,max=20"`
	// DeliveryStationIDs limits the washing stations the agent may send coffee to; left out, any.
	DeliveryStationIDs []uuid.UUID `json:"delivery_station_ids" binding:"max=20"`
	EmploymentType     string      `json:"employment_type" binding:"omitempty,oneof=employee commissioned volunteer"`
	CommissionPerKg    string      `json:"commission_per_kg" binding:"max=20"`
	PayoutMethod       string      `json:"payout_method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	PayoutAccount      string      `json:"payout_account" binding:"max=64"`
	Notes              string      `json:"notes" binding:"max=1000"`
}

type UpdateAgentInput struct {
	EmploymentType  *string `json:"employment_type" binding:"omitempty,oneof=employee commissioned volunteer"`
	CommissionPerKg *string `json:"commission_per_kg" binding:"omitempty,max=20"`
	PayoutMethod    *string `json:"payout_method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	PayoutAccount   *string `json:"payout_account" binding:"omitempty,max=64"`
	Notes           *string `json:"notes" binding:"omitempty,max=1000"`
	// Setting status to inactive ends every current assignment.
	Status *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

type AssignInput struct {
	FacilityID *uuid.UUID `json:"facility_id" binding:"required"`
}

const agentSelect = `
SELECT a.id, a.agent_code, a.member_id, u.id, u.full_name, u.phone, u.email,
       a.employment_type, a.commission_per_kg::text, a.payout_method, a.payout_account, a.status, a.notes, a.created_at, a.updated_at
  FROM field_agents a
  JOIN organization_members m ON m.id = a.member_id
  JOIN users u ON u.id = m.user_id`

func scanAgent(r pgx.Row) (Agent, error) {
	var a Agent
	err := r.Scan(&a.ID, &a.AgentCode, &a.MemberID, &a.UserID, &a.FullName, &a.Phone, &a.Email,
		&a.EmploymentType, &a.CommissionPerKg, &a.PayoutMethod, &a.PayoutAccount, &a.Status, &a.Notes, &a.CreatedAt, &a.UpdatedAt)
	a.Assignments = []siteaccess.Assignment{}
	a.DeliveryStations = []siteaccess.DeliveryStation{}
	return a, err
}

// visible: organization-wide agent.read, or a current assignment at a site the caller may read.
func visible(p *authz.Principal, a *Agent) bool {
	if p.Grants.HasOrgWide("agent.read") {
		return true
	}
	for _, as := range a.Assignments {
		if as.Active() && p.Grants.HasAt("agent.read", as.FacilityID) {
			return true
		}
	}
	return false
}

func loadDetail(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*Agent, error) {
	a, err := scanAgent(tx.QueryRow(ctx, agentSelect+` WHERE a.id = $1 AND a.organization_id = $2`, id, orgID))
	if err != nil {
		return nil, err
	}
	m, err := siteaccess.LoadAssignments(ctx, tx, "agent_assignments", "agent_id", []uuid.UUID{id}, false)
	if err != nil {
		return nil, err
	}
	if as := m[id]; as != nil {
		a.Assignments = as
	}
	stations, err := siteaccess.LoadDeliveryStations(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	if st := stations[id]; st != nil {
		a.DeliveryStations = st
	}
	return &a, nil
}

func (s *Service) Get(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Agent, error) {
	var out *Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if !visible(p, a) {
			return httpx.ErrNotFound
		}
		out = a
		return nil
	})
	return out, err
}

type ListFilter struct {
	FacilityID *uuid.UUID
	Status     string
}

func (s *Service) List(ctx context.Context, p *authz.Principal, f ListFilter, page httpx.Page) (httpx.List[Agent], error) {
	all, allowed := p.Grants.FacilityScope("agent.read")
	var items []Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, agentSelect+`
		  WHERE a.organization_id = $1
		    AND ($2::bool OR EXISTS (SELECT 1 FROM agent_assignments x
		                              WHERE x.agent_id = a.id AND x.ended_at IS NULL AND x.facility_id = ANY ($3::uuid[])))
		    AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM agent_assignments x
		                                      WHERE x.agent_id = a.id AND x.ended_at IS NULL AND x.facility_id = $4))
		    AND ($5::text = '' OR a.status = $5)
		    AND ($6::uuid IS NULL OR a.id < $6)
		  ORDER BY a.id DESC LIMIT $7`,
			p.OrgID, all, db.UUIDStrings(allowed), f.FacilityID, f.Status, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		if items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Agent, error) { return scanAgent(r) }); err != nil {
			return err
		}
		agentIDs := make([]uuid.UUID, len(items))
		for i := range items {
			agentIDs[i] = items[i].ID
		}
		m, err := siteaccess.LoadAssignments(ctx, tx, "agent_assignments", "agent_id", agentIDs, true)
		if err != nil {
			return err
		}
		stations, err := siteaccess.LoadDeliveryStations(ctx, tx, agentIDs)
		if err != nil {
			return err
		}
		for i := range items {
			if as := m[items[i].ID]; as != nil {
				items[i].Assignments = as
			}
			if st := stations[items[i].ID]; st != nil {
				items[i].DeliveryStations = st
			}
		}
		return nil
	})
	return httpx.NewList(items, page.Limit, func(a Agent) uuid.UUID { return a.ID }), err
}

func uniqueIDs(in []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateAgentInput, m Meta) (*Agent, error) {
	if (in.MemberID == nil) == (in.User == nil) {
		return nil, httpx.Unprocessable("member_or_user_required", "Send exactly one of member_id (existing member) or user (new login).")
	}
	facilities := uniqueIDs(in.FacilityIDs)
	var out *Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		for _, f := range facilities {
			if err := siteaccess.CheckFacility(ctx, tx, p.OrgID, f, "facility_ids"); err != nil {
				return err
			}
		}
		var memberID uuid.UUID
		if in.MemberID != nil {
			var status string
			err := tx.QueryRow(ctx, `SELECT status FROM organization_members WHERE id = $1 AND organization_id = $2`,
				*in.MemberID, p.OrgID).Scan(&status)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.FieldErr("member_id", "member not found")
			}
			if err != nil {
				return err
			}
			if status != "active" {
				return httpx.FieldErr("member_id", "member is not active")
			}
			memberID = *in.MemberID
		} else {
			var err error
			if memberID, err = s.provision(ctx, tx, p.OrgID, *in.User, roleCode, facilities); err != nil {
				return err
			}
		}

		code, err := siteaccess.NextCode(ctx, tx, p.OrgID, "agent", "A", 4)
		if err != nil {
			return err
		}
		id := ids.New()
		rate, err := parseRate(in.CommissionPerKg)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO field_agents (id, organization_id, member_id, agent_code, employment_type, commission_per_kg,
			   payout_method, payout_account, notes)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, p.OrgID, memberID, code, defaultStr(in.EmploymentType, "commissioned"), rate, defaultStr(in.PayoutMethod, "cash"),
			optString(in.PayoutAccount), optString(in.Notes)); err != nil {
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("already_agent", "This member is already a field agent.")
			}
			return err
		}
		for _, f := range facilities {
			if err := assign(ctx, tx, p, id, memberID, f); err != nil {
				return err
			}
		}
		stations := uniqueIDs(in.DeliveryStationIDs)
		if err := setDeliveryStations(ctx, tx, p, id, stations, "delivery_station_ids"); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.create",
			EntityType: "field_agent", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"agent_code": code, "member_id": memberID, "facility_ids": facilities, "delivery_station_ids": stations}}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func (s *Service) Update(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateAgentInput, m Meta) (*Agent, error) {
	var out *Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if in.Status != nil && *in.Status == "inactive" {
			for _, as := range a.Assignments {
				if as.Active() {
					if err := endAssignment(ctx, tx, p, id, a.MemberID, as.ID); err != nil {
						return err
					}
				}
			}
		}
		var rate *string
		if in.CommissionPerKg != nil {
			v, err := parseRate(*in.CommissionPerKg)
			if err != nil {
				return err
			}
			rate = &v
		}
		if _, err := tx.Exec(ctx,
			`UPDATE field_agents SET employment_type = COALESCE($3, employment_type), payout_method = COALESCE($4, payout_method),
			   payout_account = COALESCE($5, payout_account), notes = COALESCE($6, notes), status = COALESCE($7, status),
			   commission_per_kg = COALESCE($8, commission_per_kg), updated_at = now()
			 WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID, in.EmploymentType, in.PayoutMethod, in.PayoutAccount, in.Notes, in.Status, rate); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.update",
			EntityType: "field_agent", EntityID: id, Data: in, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func (s *Service) Assign(ctx context.Context, p *authz.Principal, id uuid.UUID, in AssignInput, m Meta) (*Agent, error) {
	var out *Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if a.Status != "active" {
			return httpx.Conflict("agent_inactive", "Reactivate the agent before assigning sites.")
		}
		if err := siteaccess.CheckFacility(ctx, tx, p.OrgID, *in.FacilityID, "facility_id"); err != nil {
			return err
		}
		if err := assign(ctx, tx, p, id, a.MemberID, *in.FacilityID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.assign",
			EntityType: "field_agent", EntityID: id, Data: map[string]any{"facility_id": *in.FacilityID}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func (s *Service) EndAssignment(ctx context.Context, p *authz.Principal, id, assignmentID uuid.UUID, m Meta) (*Agent, error) {
	var out *Agent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if err := endAssignment(ctx, tx, p, id, a.MemberID, assignmentID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.unassign",
			EntityType: "field_agent", EntityID: id, Data: map[string]any{"assignment_id": assignmentID}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func assign(ctx context.Context, tx pgx.Tx, p *authz.Principal, agentID, memberID, facilityID uuid.UUID) error {
	if _, err := tx.Exec(ctx,
		`INSERT INTO agent_assignments (id, organization_id, agent_id, facility_id, assigned_by) VALUES ($1, $2, $3, $4, $5)`,
		ids.New(), p.OrgID, agentID, facilityID, p.UserID); err != nil {
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("already_assigned", "The agent is already assigned to this site.")
		}
		return err
	}
	return siteaccess.GrantSiteRole(ctx, tx, p.OrgID, memberID, roleCode, facilityID, ids.New())
}

func endAssignment(ctx context.Context, tx pgx.Tx, p *authz.Principal, agentID, memberID, assignmentID uuid.UUID) error {
	var facilityID uuid.UUID
	err := tx.QueryRow(ctx,
		`UPDATE agent_assignments SET ended_at = now(), ended_by = $3
		  WHERE id = $1 AND agent_id = $2 AND ended_at IS NULL RETURNING facility_id`,
		assignmentID, agentID, p.UserID).Scan(&facilityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("assignment_not_found", "No current assignment with this id.")
	}
	if err != nil {
		return err
	}
	return siteaccess.RevokeSiteRole(ctx, tx, memberID, roleCode, facilityID)
}

// parseRate validates a commission per kilo ("250", "12.50") and returns it as
// a decimal string for the numeric column. Empty means no commission.
func parseRate(v string) (string, error) {
	if strings.TrimSpace(v) == "" {
		return "0.00", nil
	}
	c, err := money.ParseAmount(strings.TrimSpace(v))
	if err != nil || c < 0 {
		return "", httpx.FieldErr("commission_per_kg", "must be an amount per kilo, e.g. 250")
	}
	return c.String(), nil
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
