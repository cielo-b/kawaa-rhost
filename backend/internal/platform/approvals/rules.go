package approvals

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Band is one rule as it is shown and set.
type Band struct {
	Kind       string  `json:"kind"`
	MinAmount  string  `json:"min_amount"`
	Required   int     `json:"required"`
	RequireAll bool    `json:"require_all"`
	Approvers  []Voter `json:"approvers"`
}

// Rules is every band the cooperative has set, lowest amount first within each kind.
type Rules struct {
	Currency string `json:"currency"`
	Items    []Band `json:"items"`
}

func denied() error {
	return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
}

func loadBands(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, kind string) ([]Band, error) {
	rows, err := tx.Query(ctx,
		`SELECT r.id, r.kind, r.min_amount::text, r.required, r.require_all FROM approval_rules r
		  WHERE r.organization_id = $1 AND ($2 = '' OR r.kind = $2) ORDER BY r.kind, r.min_amount`, orgID, kind)
	if err != nil {
		return nil, err
	}
	type row struct {
		id   uuid.UUID
		band Band
	}
	var found []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.band.Kind, &r.band.MinAmount, &r.band.Required, &r.band.RequireAll); err != nil {
			rows.Close()
			return nil, err
		}
		r.band.Approvers = []Voter{}
		found = append(found, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Band, 0, len(found))
	for _, r := range found {
		people, err := tx.Query(ctx,
			`SELECT u.id, u.full_name FROM approval_rule_approvers a JOIN users u ON u.id = a.user_id WHERE a.rule_id = $1 ORDER BY u.full_name`, r.id)
		if err != nil {
			return nil, err
		}
		for people.Next() {
			var v Voter
			if err := people.Scan(&v.ID, &v.Name); err != nil {
				people.Close()
				return nil, err
			}
			r.band.Approvers = append(r.band.Approvers, v)
		}
		people.Close()
		out = append(out, r.band)
	}
	return out, nil
}

// List returns every rule the cooperative has set.
func (s *Service) List(ctx context.Context, p *authz.Principal) (Rules, error) {
	out := Rules{Items: []Band{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&out.Currency); err != nil {
			return err
		}
		var err error
		out.Items, err = loadBands(ctx, tx, p.OrgID, "")
		return err
	})
	return out, err
}

// BandInput is one rule being set.
type BandInput struct {
	MinAmount   string      `json:"min_amount" binding:"required"`
	Required    int         `json:"required" binding:"required,min=1,max=10"`
	RequireAll  bool        `json:"require_all"`
	ApproverIDs []uuid.UUID `json:"approver_ids" binding:"max=30"`
}

// ReplaceInput sets every band of one kind at once; none puts it back to one approver.
type ReplaceInput struct {
	Bands  []BandInput `json:"bands" binding:"max=6,dive"`
	Reason string      `json:"reason" binding:"required,max=300"`
}

// Replace sets the rules for one kind of approval. The change is audited with what it replaced, since it
// decides who can move money.
func (s *Service) Replace(ctx context.Context, p *authz.Principal, kind string, in ReplaceInput, requestID string) ([]Band, error) {
	if !p.Grants.HasOrgWide("approval.manage") {
		return nil, denied()
	}
	if _, err := kindName(kind); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, httpx.FieldErr("reason", "say why the rule is changing.")
	}
	type parsed struct {
		cents int64
		in    BandInput
	}
	bands := make([]parsed, 0, len(in.Bands))
	seen := map[int64]bool{}
	for _, b := range in.Bands {
		c, err := money.ParseAmount(b.MinAmount)
		if err != nil {
			return nil, httpx.FieldErr("bands", "an amount "+err.Error())
		}
		if seen[int64(c)] {
			return nil, httpx.FieldErr("bands", "two rules start at the same amount.")
		}
		seen[int64(c)] = true
		if b.RequireAll && len(b.ApproverIDs) == 0 {
			return nil, httpx.FieldErr("bands", "\"all of the list\" needs people on the list.")
		}
		if !b.RequireAll && len(b.ApproverIDs) > 0 && b.Required > len(b.ApproverIDs) {
			return nil, httpx.FieldErr("bands", "more approvals are needed than there are people on the list.")
		}
		bands = append(bands, parsed{int64(c), b})
	}
	sort.Slice(bands, func(i, j int) bool { return bands[i].cents < bands[j].cents })
	if len(bands) > 0 && bands[0].cents != 0 {
		return nil, httpx.FieldErr("bands", "the first rule must start at 0, so every amount is covered.")
	}

	var out []Band
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		// Whoever is named must be able to approve this kind across the cooperative, or the rule could
		// never be met.
		for _, b := range bands {
			for _, u := range b.in.ApproverIDs {
				var ok bool
				if err := tx.QueryRow(ctx,
					`SELECT EXISTS (SELECT 1 FROM organization_members m
					   JOIN `+effectiveGrants+` eg ON eg.member_id = m.id AND eg.facility_id IS NULL AND eg.permission_code = $3
					  WHERE m.organization_id = $1 AND m.user_id = $2 AND m.status = 'active')`,
					p.OrgID, u, Permission[kind]).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return httpx.FieldErr("approver_ids", "everyone on a list must be able to approve this across the cooperative.")
				}
			}
		}
		before, err := loadBands(ctx, tx, p.OrgID, kind)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM approval_rules WHERE organization_id = $1 AND kind = $2`, p.OrgID, kind); err != nil {
			return err
		}
		for _, b := range bands {
			id := ids.New()
			if _, err := tx.Exec(ctx,
				`INSERT INTO approval_rules (id, organization_id, kind, min_amount, required, require_all, created_by)
				 VALUES ($1, $2, $3, ($4::numeric / 100), $5, $6, $7)`,
				id, p.OrgID, kind, b.cents, b.in.Required, b.in.RequireAll, p.UserID); err != nil {
				return err
			}
			for _, u := range b.in.ApproverIDs {
				if _, err := tx.Exec(ctx, `INSERT INTO approval_rule_approvers (rule_id, organization_id, user_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
					id, p.OrgID, u); err != nil {
					return err
				}
			}
		}
		out, err = loadBands(ctx, tx, p.OrgID, kind)
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "approval.rules.change", EntityType: "organization",
			EntityID: p.OrgID, RequestID: requestID, Data: map[string]any{"kind": kind, "before": before, "after": out, "reason": reason}})
	})
	return out, err
}

// Candidates are the people who could be put on a list for a kind: active members who hold its
// approval permission across the cooperative.
func (s *Service) Candidates(ctx context.Context, p *authz.Principal, kind string) ([]Voter, error) {
	if !p.Grants.HasOrgWide("approval.manage") {
		return nil, denied()
	}
	if _, err := kindName(kind); err != nil {
		return nil, err
	}
	out := []Voter{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT DISTINCT u.id, u.full_name FROM organization_members m
			   JOIN users u ON u.id = m.user_id
			   JOIN `+effectiveGrants+` eg ON eg.member_id = m.id AND eg.facility_id IS NULL AND eg.permission_code = $2
			  WHERE m.organization_id = $1 AND m.status = 'active' ORDER BY u.full_name, u.id`, p.OrgID, Permission[kind])
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v Voter
			if err := rows.Scan(&v.ID, &v.Name); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Reading the rules is for whoever approves something, so they can see what is asked of them; changing
// them is the Director's.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/approval-rules", authz.RequireAny("approval.manage", "expense.approve", "payment.approve", "second_payment.approve"), httpx.Handle(h.list))
	r.GET("/approval-rules/candidates", authz.RequirePermission("approval.manage"), httpx.Handle(h.candidates))
	r.PUT("/approval-rules/:kind", authz.RequirePermission("approval.manage"), httpx.Handle(h.replace))
}

func (h *Handler) list(c *gin.Context) error {
	out, err := h.svc.List(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, out)
	return nil
}

func (h *Handler) candidates(c *gin.Context) error {
	items, err := h.svc.Candidates(c.Request.Context(), authz.From(c), c.Query("kind"))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}

func (h *Handler) replace(c *gin.Context) error {
	var in ReplaceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	items, err := h.svc.Replace(c.Request.Context(), authz.From(c), c.Param("kind"), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
	return nil
}
