package agents

import (
	"context"
	"errors"
	"kawaa/internal/platform/approvals"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// A settlement is what the cooperative owes one agent for a season, drawn up
// by the accountant (payment.create), approved by the finance manager
// (cash.reimburse.approve) and paid by the accountant (payment.execute).
//
// It covers two things: the agent's own money spent on the cooperative's behalf
// — on farmers and on the transporters who carried their coffee — and the
// commission they earned. Its items name every delivery, payment and accrual,
// and a unique index over the live ones means none of them can reach a second
// settlement. Rejecting a settlement voids its items, which frees them again.

type Settlement struct {
	ID               uuid.UUID        `json:"id"`
	AgentID          uuid.UUID        `json:"agent_id"`
	AgentCode        string           `json:"agent_code"`
	FullName         string           `json:"full_name"`
	SessionID        uuid.UUID        `json:"session_id"`
	Currency         string           `json:"currency"`
	OwnMoneyAmount   string           `json:"own_money_amount"`
	CommissionAmount string           `json:"commission_amount"`
	TotalAmount      string           `json:"total_amount"`
	Status           string           `json:"status"`
	Note             *string          `json:"note"`
	CreatedAt        time.Time        `json:"created_at"`
	DecidedAt        *time.Time       `json:"decided_at"`
	DecisionReason   *string          `json:"decision_reason"`
	PaidAt           *time.Time       `json:"paid_at"`
	PayoutMethod     *string          `json:"payout_method"`
	PayoutReference  *string          `json:"payout_reference"`
	Items            []SettlementItem `json:"items"` // detail only
	// Approvers are the finance managers to call while the statement waits for approval; empty once decided.
	Approvers []approvals.Contact `json:"approvers"`
	createdBy uuid.UUID
}

type SettlementItem struct {
	Kind     string    `json:"kind"`
	SourceID uuid.UUID `json:"source_id"`
	Amount   string    `json:"amount"`
	/** The receipt number of the delivery behind it, where there is one. */
	Reference *string `json:"reference"`
}

type SettleInput struct {
	SessionID *uuid.UUID `json:"session_id"`
	/** Both default to true: the statement covers whatever is outstanding. */
	IncludeOwnMoney   *bool  `json:"include_own_money"`
	IncludeCommission *bool  `json:"include_commission"`
	Note              string `json:"note" binding:"max=500"`
}

type PayInput struct {
	Method    string `json:"method" binding:"required,oneof=cash mtn_momo airtel_money bank"`
	Reference string `json:"reference" binding:"max=100"`
	Note      string `json:"note" binding:"max=500"`
}

const settlementSelect = `
SELECT st.id, st.agent_id, a.agent_code, u.full_name, st.session_id, st.currency, st.own_money_amount::text,
       st.commission_amount::text, st.total_amount::text, st.status, st.note, st.created_at, st.decided_at,
       st.decision_reason, st.paid_at, st.payout_method, st.payout_reference, st.created_by
  FROM agent_settlements st
  JOIN field_agents a ON a.id = st.agent_id
  JOIN organization_members m ON m.id = a.member_id
  JOIN users u ON u.id = m.user_id`

func scanSettlement(r pgx.Row) (Settlement, error) {
	var st Settlement
	err := r.Scan(&st.ID, &st.AgentID, &st.AgentCode, &st.FullName, &st.SessionID, &st.Currency, &st.OwnMoneyAmount,
		&st.CommissionAmount, &st.TotalAmount, &st.Status, &st.Note, &st.CreatedAt, &st.DecidedAt,
		&st.DecisionReason, &st.PaidAt, &st.PayoutMethod, &st.PayoutReference, &st.createdBy)
	st.Items = []SettlementItem{}
	st.Approvers = []approvals.Contact{}
	return st, err
}

func loadSettlement(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, withItems bool) (*Settlement, error) {
	st, err := scanSettlement(tx.QueryRow(ctx, settlementSelect+` WHERE st.id = $1 AND st.organization_id = $2`, id, orgID))
	if err != nil {
		return nil, err
	}
	if err := loadApprovers(ctx, tx, orgID, []*Settlement{&st}); err != nil {
		return nil, err
	}
	if withItems {
		rows, err := tx.Query(ctx,
			`SELECT i.kind, i.source_id, i.amount::text,
			        CASE WHEN i.kind = 'own_money_delivery' THEN (SELECT d.receipt_number FROM deliveries d WHERE d.id = i.source_id)
			             WHEN i.kind = 'commission' THEN (SELECT d.receipt_number FROM agent_commissions c
			                                                JOIN deliveries d ON d.id = c.delivery_id WHERE c.id = i.source_id)
			        END
			   FROM agent_settlement_items i
			  WHERE i.settlement_id = $1 AND i.organization_id = $2 AND NOT i.voided
			  ORDER BY i.kind, i.id`, id, orgID)
		if err != nil {
			return nil, err
		}
		if st.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SettlementItem, error) {
			var it SettlementItem
			err := r.Scan(&it.Kind, &it.SourceID, &it.Amount, &it.Reference)
			return it, err
		}); err != nil {
			return nil, err
		}
	}
	return &st, nil
}

// Settle draws up what the cooperative owes an agent right now. It refuses
// when there is nothing outstanding, so a statement always means something.
func (s *Service) Settle(ctx context.Context, p *authz.Principal, agentID uuid.UUID, in SettleInput, m Meta) (*Settlement, error) {
	ownMoney := in.IncludeOwnMoney == nil || *in.IncludeOwnMoney
	commission := in.IncludeCommission == nil || *in.IncludeCommission
	if !ownMoney && !commission {
		return nil, httpx.FieldErr("include_own_money", "a statement must cover the agent's own money, their commission, or both")
	}
	var out *Settlement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		a, err := loadDetail(ctx, tx, p.OrgID, agentID)
		if err != nil {
			return err
		}
		if !canPayAgent(p, a) {
			return httpx.Forbidden("permission_denied", "You cannot draw up statements for this agent.")
		}
		sessionID, currency, err := session(ctx, tx, p.OrgID, in.SessionID)
		if err != nil {
			return err
		}

		// Read what is outstanding first; the settlement row has to exist
		// before its items can point at it.
		claims := map[string][]claim{}
		totals := map[string]money.Cents{}
		add := func(kind, sql string, args ...any) error {
			rows, total, err := gather(ctx, tx, sql, args...)
			if err != nil {
				return err
			}
			claims[kind] = rows
			totals[kind] = total
			return nil
		}
		if ownMoney {
			// Deliveries the agent paid for out of their own pocket, and cash
			// they paid afterwards, that no live statement covers yet.
			if err := add("own_money_delivery",
				`SELECT d.id, d.total_amount::text
				   FROM deliveries d
				  WHERE d.organization_id = $1 AND d.recorded_by_member_id = $2 AND d.session_id = $3
				    AND d.cash_paid_at_delivery AND d.cash_source = 'agent_own'
				    AND NOT EXISTS (SELECT 1 FROM agent_settlement_items i
				                     WHERE i.organization_id = d.organization_id AND i.kind = 'own_money_delivery'
				                       AND i.source_id = d.id AND NOT i.voided)
				  ORDER BY d.device_recorded_at`, p.OrgID, a.MemberID, sessionID); err != nil {
				return err
			}
			if err := add("own_money_payment",
				`SELECT pay.id, pay.amount::text
				   FROM farmer_cash_payments pay
				  WHERE pay.organization_id = $1 AND pay.paid_by_member_id = $2 AND pay.cash_source = 'agent_own'
				    AND EXISTS (SELECT 1 FROM farmer_cash_payment_items it
				                 JOIN deliveries d ON d.id = it.delivery_id AND d.organization_id = it.organization_id
				                WHERE it.payment_id = pay.id AND d.session_id = $3)
				    AND NOT EXISTS (SELECT 1 FROM agent_settlement_items i
				                     WHERE i.organization_id = pay.organization_id AND i.kind = 'own_money_payment'
				                       AND i.source_id = pay.id AND NOT i.voided)
				  ORDER BY pay.paid_at`, p.OrgID, a.MemberID, sessionID); err != nil {
				return err
			}
			// Transporters the agent paid out of their own pocket.
			if err := add("own_money_transporter_payment",
				`SELECT tp.id, tp.amount::text
				   FROM transporter_payments tp
				  WHERE tp.organization_id = $1 AND tp.paid_by_member_id = $2 AND tp.session_id = $3
				    AND tp.cash_source = 'agent_own'
				    AND NOT EXISTS (SELECT 1 FROM agent_settlement_items i
				                     WHERE i.organization_id = tp.organization_id
				                       AND i.kind = 'own_money_transporter_payment'
				                       AND i.source_id = tp.id AND NOT i.voided)
				  ORDER BY tp.paid_at`, p.OrgID, a.MemberID, sessionID); err != nil {
				return err
			}
		}
		if commission {
			if err := add("commission",
				`SELECT c.id, c.amount::text
				   FROM agent_commissions c
				  WHERE c.organization_id = $1 AND c.agent_id = $2 AND c.session_id = $3 AND c.status = 'earned'
				    AND NOT EXISTS (SELECT 1 FROM agent_settlement_items i
				                     WHERE i.organization_id = c.organization_id AND i.kind = 'commission'
				                       AND i.source_id = c.id AND NOT i.voided)
				  ORDER BY c.created_at`, p.OrgID, agentID, sessionID); err != nil {
				return err
			}
		}

		ownTotal := totals["own_money_delivery"] + totals["own_money_payment"] + totals["own_money_transporter_payment"]
		commissionTotal := totals["commission"]
		total := ownTotal + commissionTotal
		if total <= 0 {
			return httpx.Conflict("nothing_to_settle", "This agent has nothing outstanding for this season.")
		}

		settlementID := ids.New()
		if _, err := tx.Exec(ctx,
			`INSERT INTO agent_settlements (id, organization_id, agent_id, session_id, currency, own_money_amount,
			   commission_amount, total_amount, status, note, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6::numeric, $7::numeric, $8::numeric, 'pending_approval', $9, $10)`,
			settlementID, p.OrgID, agentID, sessionID, currency, ownTotal.String(), commissionTotal.String(),
			total.String(), optString(in.Note), p.UserID); err != nil {
			return err
		}
		for kind, rows := range claims {
			if err := writeItems(ctx, tx, p.OrgID, settlementID, kind, rows); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.settlement.create",
			EntityType: "agent_settlement", EntityID: settlementID, RequestID: m.RequestID,
			Data: map[string]any{"agent_id": agentID, "session_id": sessionID, "own_money": ownTotal.Format(currency),
				"commission": commissionTotal.Format(currency), "total": total.Format(currency)}}); err != nil {
			return err
		}
		out, err = loadSettlement(ctx, tx, p.OrgID, settlementID, true)
		return err
	})
	return out, err
}

// claim is one outstanding record a statement can cover.
type claim struct {
	id     uuid.UUID
	amount money.Cents
}

// gather reads (id, amount) rows and their total.
func gather(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]claim, money.Cents, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	type raw struct {
		id     uuid.UUID
		amount string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (raw, error) {
		var v raw
		err := r.Scan(&v.id, &v.amount)
		return v, err
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]claim, 0, len(list))
	var total money.Cents
	for _, v := range list {
		amount, err := money.ParseAmount(v.amount)
		if err != nil {
			return nil, 0, err
		}
		if amount <= 0 {
			continue // nothing to pay back for this one
		}
		out = append(out, claim{id: v.id, amount: amount})
		total += amount
	}
	return out, total, nil
}

// writeItems records what the statement covers. The unique index over live
// items refuses a record a statement already covers, which is how two
// accountants drawing up statements at once cannot pay the same money twice.
func writeItems(ctx context.Context, tx pgx.Tx, orgID, settlementID uuid.UUID, kind string, claims []claim) error {
	for _, c := range claims {
		if _, err := tx.Exec(ctx,
			`INSERT INTO agent_settlement_items (id, organization_id, settlement_id, kind, source_id, amount)
			 VALUES ($1, $2, $3, $4, $5, $6::numeric)`,
			ids.New(), orgID, settlementID, kind, c.id, c.amount.String()); err != nil {
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("already_claimed", "Somebody else just drew up a statement for this agent. Try again.")
			}
			return err
		}
	}
	return nil
}

// canPayAgent: organization-wide payment.create, or at a site the agent works at.
func canPayAgent(p *authz.Principal, a *Agent) bool {
	if p.Grants.HasOrgWide("payment.create") {
		return true
	}
	for _, as := range a.Assignments {
		if as.Active() && p.Grants.HasAt("payment.create", as.FacilityID) {
			return true
		}
	}
	return false
}

type DecisionInput struct {
	Reason string `json:"reason" binding:"max=500"`
}

// Approve lets the statement be paid. The person who drew it up cannot approve
// it: the four-eyes rule the cooperative's money depends on.
func (s *Service) Approve(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (*Settlement, error) {
	return s.decide(ctx, p, id, "approved", in, m)
}

// Reject sends it back and frees its items for the next statement.
func (s *Service) Reject(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (*Settlement, error) {
	if in.Reason == "" {
		return nil, httpx.FieldErr("reason", "say why the statement is refused")
	}
	return s.decide(ctx, p, id, "rejected", in, m)
}

func (s *Service) decide(ctx context.Context, p *authz.Principal, id uuid.UUID, status string, in DecisionInput, m Meta) (*Settlement, error) {
	var out *Settlement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		st, createdBy, err := loadForDecision(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if st.Status != "pending_approval" {
			return httpx.Conflict("invalid_status", "This statement is "+st.Status+".")
		}
		if createdBy == p.UserID {
			return httpx.Forbidden("four_eyes_required", "Somebody other than the person who drew it up must approve a statement.")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE agent_settlements SET status = $3, decided_by = $4, decided_at = now(), decision_reason = $5
			  WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID, status, p.UserID, optString(in.Reason)); err != nil {
			return err
		}
		if status == "rejected" {
			// Its deliveries, payments and accruals go back to being outstanding.
			if _, err := tx.Exec(ctx,
				`UPDATE agent_settlement_items SET voided = true WHERE settlement_id = $1 AND organization_id = $2`,
				id, p.OrgID); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.settlement." + status,
			EntityType: "agent_settlement", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"agent_id": st.AgentID, "total": st.TotalAmount, "reason": in.Reason}}); err != nil {
			return err
		}
		out, err = loadSettlement(ctx, tx, p.OrgID, id, true)
		return err
	})
	return out, err
}

// Pay records the money reaching the agent.
func (s *Service) Pay(ctx context.Context, p *authz.Principal, id uuid.UUID, in PayInput, m Meta) (*Settlement, error) {
	var out *Settlement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		st, _, err := loadForDecision(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if st.Status != "approved" {
			return httpx.Conflict("invalid_status", "Only an approved statement can be paid (this one is "+st.Status+").")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE agent_settlements SET status = 'paid', paid_by = $3, paid_at = now(), payout_method = $4,
			   payout_reference = $5
			  WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID, p.UserID, in.Method, optString(in.Reference)); err != nil {
			return err
		}
		// The books: everything owed to the agent, their own money and their commission, is paid out.
		total, err := money.ParseAmount(st.TotalAmount)
		if err != nil {
			return err
		}
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, SessionID: st.SessionID, Date: time.Now().UTC().Truncate(24 * time.Hour),
			Memo: "Agent statement paid: " + st.FullName, SourceType: "agent_settlement", SourceID: id, ActorID: p.UserID},
			ledger.OwedAgents, ledger.MethodAccount(in.Method), total); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "agent.settlement.paid",
			EntityType: "agent_settlement", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"agent_id": st.AgentID, "total": st.TotalAmount, "method": in.Method,
				"reference": in.Reference, "note": in.Note}}); err != nil {
			return err
		}
		out, err = loadSettlement(ctx, tx, p.OrgID, id, true)
		return err
	})
	return out, err
}

func loadForDecision(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*Settlement, uuid.UUID, error) {
	st, err := loadSettlement(ctx, tx, orgID, id, false)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, uuid.Nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, uuid.Nil, err
	}
	var createdBy uuid.UUID
	err = tx.QueryRow(ctx, `SELECT created_by FROM agent_settlements WHERE id = $1 AND organization_id = $2 FOR UPDATE`,
		id, orgID).Scan(&createdBy)
	return st, createdBy, err
}

type SettlementFilter struct {
	AgentID   *uuid.UUID
	SessionID *uuid.UUID
	Status    string
}

// Settlements lists statements, newest first.
func (s *Service) Settlements(ctx context.Context, p *authz.Principal, f SettlementFilter, page httpx.Page) (httpx.List[Settlement], error) {
	var items []Settlement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		all, allowed := p.Grants.FacilityScopeAny(moneyPermissions...)
		rows, err := tx.Query(ctx, settlementSelect+`
			 WHERE st.organization_id = $1
			   AND ($2::bool OR EXISTS (SELECT 1 FROM agent_assignments x
			                             WHERE x.agent_id = st.agent_id AND x.ended_at IS NULL AND x.facility_id = ANY ($3::uuid[])))
			   AND ($4::uuid IS NULL OR st.agent_id = $4)
			   AND ($5::uuid IS NULL OR st.session_id = $5)
			   AND ($6::text = '' OR st.status = $6)
			   AND ($7::uuid IS NULL OR st.id < $7)
			 ORDER BY st.id DESC LIMIT $8`,
			p.OrgID, all, db.UUIDStrings(allowed), f.AgentID, f.SessionID, f.Status, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Settlement, error) { return scanSettlement(r) })
		if err != nil {
			return err
		}
		ptrs := make([]*Settlement, len(items))
		for i := range items {
			ptrs[i] = &items[i]
		}
		return loadApprovers(ctx, tx, p.OrgID, ptrs)
	})
	return httpx.NewList(items, page.Limit, func(st Settlement) uuid.UUID { return st.ID }), err
}

// Statement is one settlement with everything it covers.
func (s *Service) Statement(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Settlement, error) {
	var out *Settlement
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		st, err := loadSettlement(ctx, tx, p.OrgID, id, true)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound
		}
		if err != nil {
			return err
		}
		a, err := loadDetail(ctx, tx, p.OrgID, st.AgentID)
		if err != nil {
			return err
		}
		// The agent sees their own statements; otherwise the cash permissions decide.
		if a.MemberID != p.MemberID && !canSeeMoney(p, a) {
			return httpx.ErrNotFound
		}
		out = st
		return nil
	})
	return out, err
}

// loadApprovers puts, on each statement still waiting, the finance managers who can approve it, so the
// person waiting can call them. Whoever drew it up is left out: they cannot approve their own.
func loadApprovers(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, sts []*Settlement) error {
	var all []approvals.Contact
	loaded := false
	for _, st := range sts {
		if st.Status != "pending_approval" {
			continue
		}
		if !loaded {
			var err error
			all, err = approvals.Approvers(ctx, tx, orgID, "cash.reimburse.approve", approvals.Scope{}, nil)
			if err != nil {
				return err
			}
			loaded = true
		}
		for _, c := range all {
			if c.ID != st.createdBy {
				st.Approvers = append(st.Approvers, c)
			}
		}
	}
	return nil
}
