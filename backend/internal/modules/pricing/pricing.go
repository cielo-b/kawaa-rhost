// Package pricing manages coffee prices: versioned proposals per session, site,
// grade and payment terms, four-eyes approval, regulator reference prices, the
// price board, and the lookup that collection uses.
//
// Rule: if no approved price applies, there is no price. Nothing ever falls
// back to a default.
package pricing

import (
	"context"
	"errors"
	"fmt"
	"kawaa/internal/platform/approvals"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/approval"
	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

var pricesTable = approval.Table{Name: "coffee_prices", BelowReferenceColumn: "below_reference", VoteOwner: "coffee_price"}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Meta struct{ RequestID string }

type Price struct {
	ID                  uuid.UUID  `json:"id"`
	SessionID           uuid.UUID  `json:"session_id"`
	FacilityID          uuid.UUID  `json:"facility_id"`
	FacilityCode        string     `json:"facility_code"`
	GradeID             uuid.UUID  `json:"grade_id"`
	GradeCode           string     `json:"grade_code"`
	CoffeeForm          string     `json:"coffee_form"`
	PaymentTerms        string     `json:"payment_terms"`
	Version             int        `json:"version"`
	Currency            string     `json:"currency"`
	PricePerKg          string     `json:"price_per_kg"`
	DeferredDueDays     *int       `json:"deferred_due_days"`
	EffectiveFrom       time.Time  `json:"effective_from"`
	ReferencePricePerKg *string    `json:"reference_price_per_kg"`
	BelowReference      bool       `json:"below_reference"`
	Status              string     `json:"status"`
	Notes               *string    `json:"notes"`
	CreatedBy           *uuid.UUID `json:"created_by"`
	CreatedAt           time.Time  `json:"created_at"`
	DecidedBy           *uuid.UUID `json:"decided_by"`
	DecidedAt           *time.Time `json:"decided_at"`
	DecisionReason      *string    `json:"decision_reason"`
	// Approvals is how many people have approved it so far, when it needs more than one.
	Approvals int `json:"approvals"`
}

const priceSelect = `
SELECT p.id, p.session_id, p.facility_id, f.code, p.grade_id, g.code, g.coffee_form, p.payment_terms, p.version, p.currency,
       p.price_per_kg::text, p.deferred_due_days, p.effective_from, p.reference_price_per_kg::text, p.below_reference,
       p.status, p.notes, p.created_by, p.created_at, p.decided_by, p.decided_at, p.decision_reason,
       (SELECT count(*)::int FROM approval_votes v WHERE v.owner_type = 'coffee_price' AND v.owner_id = p.id)
  FROM coffee_prices p
  JOIN facilities f ON f.id = p.facility_id
  JOIN coffee_grades g ON g.id = p.grade_id`

func scanPrice(r pgx.Row) (Price, error) {
	var p Price
	err := r.Scan(&p.ID, &p.SessionID, &p.FacilityID, &p.FacilityCode, &p.GradeID, &p.GradeCode, &p.CoffeeForm,
		&p.PaymentTerms, &p.Version, &p.Currency, &p.PricePerKg, &p.DeferredDueDays, &p.EffectiveFrom,
		&p.ReferencePricePerKg, &p.BelowReference, &p.Status, &p.Notes, &p.CreatedBy, &p.CreatedAt,
		&p.DecidedBy, &p.DecidedAt, &p.DecisionReason, &p.Approvals)
	return p, err
}

func collect(rows pgx.Rows, err error) ([]Price, error) {
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Price, error) { return scanPrice(r) })
	if out == nil {
		out = []Price{}
	}
	return out, err
}

// ---------------------------------------------------------------------------
// Proposals
// ---------------------------------------------------------------------------

type PriceEntry struct {
	FacilityID      *uuid.UUID `json:"facility_id" binding:"required"`
	GradeID         *uuid.UUID `json:"grade_id" binding:"required"`
	PaymentTerms    string     `json:"payment_terms" binding:"omitempty,oneof=paid_now deferred"`
	PricePerKg      string     `json:"price_per_kg" binding:"required,max=20"`
	DeferredDueDays *int       `json:"deferred_due_days" binding:"omitempty,gte=1,lte=730"`
	// EffectiveFrom defaults to now. A price never takes effect before it is approved.
	EffectiveFrom *time.Time `json:"effective_from"`
	Notes         string     `json:"notes" binding:"max=500"`
}

type ProposeInput struct {
	Entries []PriceEntry `json:"entries" binding:"required,min=1,max=500,dive"`
}

type sessionInfo struct {
	status   string
	currency string
	sites    map[uuid.UUID]bool
	// approvalsRequired is how many other people must approve a price: 0 lets the proposer approve it.
	approvalsRequired int
}

func loadSession(ctx context.Context, tx pgx.Tx, orgID, sessionID uuid.UUID) (*sessionInfo, error) {
	si := &sessionInfo{sites: map[uuid.UUID]bool{}}
	err := tx.QueryRow(ctx, `SELECT s.status, s.currency, o.price_approvals_required
	    FROM coffee_sessions s JOIN organizations o ON o.id = s.organization_id
	   WHERE s.id = $1 AND s.organization_id = $2`,
		sessionID, orgID).Scan(&si.status, &si.currency, &si.approvalsRequired)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT facility_id FROM session_sites WHERE session_id = $1`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f uuid.UUID
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		si.sites[f] = true
	}
	return si, rows.Err()
}

// Propose creates price versions, pending approval unless the organization has
// turned that off. All entries are saved or none.
//
// Four-eyes is the default and stays the default: a proposal waits for somebody
// other than its proposer. A cooperative where one person is both the
// administrator and the finance officer has nobody to be that second person, so
// the cooperative's administrator can set price_approvals_required to 0 for it; a
// proposer who already holds pricing.approve then saves prices approved, in one
// step rather than two.
//
// Two things are deliberately not shortcut. The proposer must hold
// pricing.approve org-wide, so this grants nobody a power they did not have.
// And a price below the regulator's reference price still goes to pending
// however the organization is configured: that floor is a legal limit, not an
// internal control, and somebody has to confirm going under it on purpose.
func (s *Service) Propose(ctx context.Context, p *authz.Principal, sessionID uuid.UUID, in ProposeInput, m Meta) ([]Price, error) {
	var out []Price
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		si, err := loadSession(ctx, tx, p.OrgID, sessionID)
		if err != nil {
			return err
		}
		if si.status != "draft" && si.status != "open" {
			return httpx.Conflict("session_not_editable", "Prices can only be proposed for draft or open sessions.")
		}
		// Whether this proposal can approve itself at all. Decided once, from
		// the organization's rule and what the proposer holds.
		selfApprove := si.approvalsRequired == 0 && p.Grants.HasOrgWide("pricing.approve")
		autoApproved := make([]uuid.UUID, 0, len(in.Entries))
		seen := map[string]bool{}
		created := make([]uuid.UUID, 0, len(in.Entries))
		for i, e := range in.Entries {
			field := func(name string) string { return fmt.Sprintf("entries[%d].%s", i, name) }
			terms := e.PaymentTerms
			if terms == "" {
				terms = "paid_now"
			}
			key := e.FacilityID.String() + e.GradeID.String() + terms
			if seen[key] {
				return httpx.FieldErr(field("grade_id"), "duplicate site, grade and payment terms in this request")
			}
			seen[key] = true
			if !si.sites[*e.FacilityID] {
				return httpx.FieldErr(field("facility_id"), "site is not part of this session")
			}
			if !p.Grants.HasAt("pricing.create", *e.FacilityID) {
				return httpx.Forbidden("permission_denied", "You can only set prices for the sites your role covers.")
			}
			price, err := money.ParseAmount(e.PricePerKg)
			if err != nil {
				return httpx.FieldErr(field("price_per_kg"), err.Error())
			}
			if price <= 0 {
				return httpx.FieldErr(field("price_per_kg"), "must be greater than zero")
			}
			if (terms == "deferred") != (e.DeferredDueDays != nil) {
				return httpx.FieldErr(field("deferred_due_days"), "is required for deferred prices and not allowed otherwise")
			}
			var form, gradeStatus string
			err = tx.QueryRow(ctx, `SELECT coffee_form, CASE WHEN is_screen THEN 'screen' ELSE status END FROM coffee_grades WHERE id = $1 AND organization_id = $2`,
				*e.GradeID, p.OrgID).Scan(&form, &gradeStatus)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && gradeStatus != "active") {
				return httpx.FieldErr(field("grade_id"), "grade not found or inactive")
			}
			if err != nil {
				return err
			}
			effective := time.Now()
			if e.EffectiveFrom != nil && e.EffectiveFrom.After(effective) {
				effective = *e.EffectiveFrom
			}

			// Compare with the regulator's reference price for this form.
			var ref *string
			below := false
			var refCents money.Cents
			var refText string
			err = tx.QueryRow(ctx,
				`SELECT price_per_kg::text FROM reference_prices WHERE session_id = $1 AND coffee_form = $2 AND effective_from <= $3
				  ORDER BY effective_from DESC LIMIT 1`, sessionID, form, effective).Scan(&refText)
			if err == nil {
				ref = &refText
				refCents, _ = money.ParseAmount(refText)
				below = price < refCents
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}

			var version int
			if err := tx.QueryRow(ctx,
				`SELECT COALESCE(MAX(version), 0) + 1 FROM coffee_prices
				  WHERE session_id = $1 AND facility_id = $2 AND grade_id = $3 AND payment_terms = $4`,
				sessionID, *e.FacilityID, *e.GradeID, terms).Scan(&version); err != nil {
				return err
			}
			// A price under the regulator's floor is never approved on the way
			// in, whatever the organization's rule: that is a legal limit and
			// needs a deliberate confirmation.
			approveThis := selfApprove && !below
			status := "pending_approval"
			var decidedBy *uuid.UUID
			var decidedAt *time.Time
			if approveThis {
				now := time.Now()
				status = "approved"
				decidedBy, decidedAt = &p.UserID, &now
				// Approved records never take effect retroactively, matching
				// what the approval package does on an approval.
				if effective.Before(now) {
					effective = now
				}
			}
			id := ids.New()
			_, err = tx.Exec(ctx,
				`INSERT INTO coffee_prices (id, organization_id, session_id, facility_id, grade_id, payment_terms, version, currency,
				   price_per_kg, deferred_due_days, effective_from, reference_price_per_kg, below_reference, notes, created_by,
				   status, decided_by, decided_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11, $12::numeric, $13, $14, $15, $16, $17, $18)`,
				id, p.OrgID, sessionID, *e.FacilityID, *e.GradeID, terms, version, si.currency,
				price.String(), e.DeferredDueDays, effective, ref, below, optString(e.Notes), p.UserID,
				status, decidedBy, decidedAt)
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("concurrent_change", "Another price for the same site and grade was proposed at the same moment; retry.")
			}
			if err != nil {
				return err
			}
			created = append(created, id)
			if approveThis {
				autoApproved = append(autoApproved, id)
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "price.propose",
			EntityType: "coffee_session", EntityID: sessionID,
			Data:      map[string]any{"price_ids": created, "entries": in.Entries, "auto_approved": autoApproved},
			RequestID: m.RequestID}); err != nil {
			return err
		}
		// A separate entry, so "who approved this price" has one answer in the
		// audit log whether it was approved here or on the approvals screen.
		if len(autoApproved) > 0 {
			if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "price.approve",
				EntityType: "coffee_session", EntityID: sessionID,
				Data:      map[string]any{"price_ids": autoApproved, "self_approved": true},
				RequestID: m.RequestID}); err != nil {
				return err
			}
		}
		out, err = collect(tx.Query(ctx, priceSelect+` WHERE p.id = ANY ($1::uuid[]) ORDER BY f.code, g.sort_order, g.code, p.payment_terms`,
			db.UUIDStrings(created)))
		return err
	})
	return out, err
}

// Decide approves, rejects or withdraws pending prices (four-eyes rule).
func (s *Service) Decide(ctx context.Context, p *authz.Principal, action string, in approval.Input, m Meta) ([]Price, error) {
	var out []Price
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var required int
		if err := tx.QueryRow(ctx, `SELECT price_approvals_required FROM organizations WHERE id = $1`, p.OrgID).Scan(&required); err != nil {
			return err
		}
		// Approving and rejecting are the whole organization's; somebody pricing some sites may only
		// withdraw there.
		if action == approval.Withdraw && !p.Grants.HasOrgWide("pricing.create") {
			if err := requireSites(ctx, tx, p, in.IDs); err != nil {
				return err
			}
		}
		if err := approval.Decide(ctx, tx, pricesTable, p.OrgID, p.UserID, action, in, max(required, 1)); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "price." + action,
			EntityType: "coffee_price", Data: map[string]any{"price_ids": in.IDs, "reason": in.Reason,
				"confirm_below_reference": in.ConfirmBelowReference}, RequestID: m.RequestID}); err != nil {
			return err
		}
		var err error
		out, err = collect(tx.Query(ctx, priceSelect+` WHERE p.id = ANY ($1::uuid[]) ORDER BY f.code, g.code`, db.UUIDStrings(in.IDs)))
		return err
	})
	return out, err
}

// requireSites refuses unless the caller may price the site of every one of these prices.
func requireSites(ctx context.Context, tx pgx.Tx, p *authz.Principal, priceIDs []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT facility_id FROM coffee_prices WHERE organization_id = $1 AND id = ANY ($2::uuid[])`,
		p.OrgID, db.UUIDStrings(priceIDs))
	if err != nil {
		return err
	}
	sites, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, site := range sites {
		if !p.Grants.HasAt("pricing.create", site) {
			return httpx.Forbidden("permission_denied", "You can only withdraw prices for the sites your role covers.")
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Reading
// ---------------------------------------------------------------------------

type ListFilter struct {
	Status     string
	FacilityID *uuid.UUID
	GradeID    *uuid.UUID
}

// List returns every price version in a session (history), for the sites the
// caller may view.
func (s *Service) List(ctx context.Context, p *authz.Principal, sessionID uuid.UUID, f ListFilter) ([]Price, error) {
	all, allowed := p.Grants.FacilityScope("pricing.view")
	var out []Price
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = collect(tx.Query(ctx, priceSelect+`
		  WHERE p.session_id = $1 AND p.organization_id = $2
		    AND ($3::bool OR p.facility_id = ANY ($4::uuid[]))
		    AND ($5::text = '' OR p.status = $5)
		    AND ($6::uuid IS NULL OR p.facility_id = $6)
		    AND ($7::uuid IS NULL OR p.grade_id = $7)
		  ORDER BY f.code, g.sort_order, g.code, p.payment_terms, p.version DESC`,
			sessionID, p.OrgID, all, db.UUIDStrings(allowed), f.Status, f.FacilityID, f.GradeID))
		return err
	})
	return out, err
}

// Lookup returns the approved price in force at a moment, or 404
// no_approved_price. It never falls back to a default.
func (s *Service) Lookup(ctx context.Context, p *authz.Principal, sessionID, facilityID, gradeID uuid.UUID, terms string, at time.Time) (*Price, error) {
	if !p.Grants.HasAt("pricing.view", facilityID) {
		return nil, httpx.Forbidden("permission_denied", "You cannot view prices for this site.")
	}
	var out Price
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = scanPrice(tx.QueryRow(ctx, priceSelect+`
		  WHERE p.organization_id = $1 AND p.session_id = $2 AND p.facility_id = $3 AND p.grade_id = $4
		    AND p.payment_terms = $5 AND p.status = 'approved' AND p.effective_from <= $6
		  ORDER BY p.effective_from DESC, p.version DESC LIMIT 1`,
			p.OrgID, sessionID, facilityID, gradeID, terms, at))
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("no_approved_price", "There is no approved price for this site, grade and payment terms at that time.")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

type BoardSite struct {
	FacilityID   uuid.UUID `json:"facility_id"`
	FacilityCode string    `json:"facility_code"`
	FacilityName string    `json:"facility_name"`
	SiteStatus   string    `json:"site_status"`
}

type BoardGrade struct {
	ID         uuid.UUID `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	CoffeeForm string    `json:"coffee_form"`
}

type BoardCell struct {
	FacilityID      uuid.UUID `json:"facility_id"`
	GradeID         uuid.UUID `json:"grade_id"`
	PaymentTerms    string    `json:"payment_terms"`
	PriceID         uuid.UUID `json:"price_id"`
	PricePerKg      string    `json:"price_per_kg"`
	Version         int       `json:"version"`
	EffectiveFrom   time.Time `json:"effective_from"`
	DeferredDueDays *int      `json:"deferred_due_days"`
	BelowReference  bool      `json:"below_reference"`
}

type Board struct {
	SessionID     uuid.UUID    `json:"session_id"`
	Currency      string       `json:"currency"`
	At            time.Time    `json:"at"`
	Sites         []BoardSite  `json:"sites"`
	Grades        []BoardGrade `json:"grades"`
	Prices        []BoardCell  `json:"prices"`
	PendingCount  int          `json:"pending_count"`
	MissingPrices int          `json:"missing_prices"` // site x grade pairs with no paid_now price
}

// Board returns the prices in force at a moment for every site the caller may
// view: the grid shown on the dashboard and downloaded by the field app.
func (s *Service) Board(ctx context.Context, p *authz.Principal, sessionID uuid.UUID, at time.Time) (*Board, error) {
	all, allowed := p.Grants.FacilityScope("pricing.view")
	b := &Board{SessionID: sessionID, At: at, Sites: []BoardSite{}, Grades: []BoardGrade{}, Prices: []BoardCell{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT currency FROM coffee_sessions WHERE id = $1 AND organization_id = $2`,
			sessionID, p.OrgID).Scan(&b.Currency); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT ss.facility_id, f.code, f.name, ss.status FROM session_sites ss JOIN facilities f ON f.id = ss.facility_id
			  WHERE ss.session_id = $1 AND ($2::bool OR ss.facility_id = ANY ($3::uuid[])) ORDER BY f.code`,
			sessionID, all, db.UUIDStrings(allowed))
		if err != nil {
			return err
		}
		if b.Sites, err = pgx.CollectRows(rows, pgx.RowToStructByPos[BoardSite]); err != nil {
			return err
		}
		siteIDs := make([]uuid.UUID, len(b.Sites))
		for i, s := range b.Sites {
			siteIDs[i] = s.FacilityID
		}
		rows, err = tx.Query(ctx,
			`SELECT id, code, name, coffee_form FROM coffee_grades WHERE organization_id = $1 AND status = 'active' AND NOT is_screen
			  ORDER BY array_position(ARRAY['cherry','wet_parchment','dry_parchment','green'], coffee_form), sort_order, code`, p.OrgID)
		if err != nil {
			return err
		}
		if b.Grades, err = pgx.CollectRows(rows, pgx.RowToStructByPos[BoardGrade]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx,
			`SELECT DISTINCT ON (facility_id, grade_id, payment_terms)
			        facility_id, grade_id, payment_terms, id, price_per_kg::text, version, effective_from, deferred_due_days, below_reference
			   FROM coffee_prices
			  WHERE session_id = $1 AND status = 'approved' AND effective_from <= $2 AND facility_id = ANY ($3::uuid[])
			  ORDER BY facility_id, grade_id, payment_terms, effective_from DESC, version DESC`,
			sessionID, at, db.UUIDStrings(siteIDs))
		if err != nil {
			return err
		}
		if b.Prices, err = pgx.CollectRows(rows, pgx.RowToStructByPos[BoardCell]); err != nil {
			return err
		}
		paidNow := map[string]bool{}
		for _, c := range b.Prices {
			if c.PaymentTerms == "paid_now" {
				paidNow[c.FacilityID.String()+c.GradeID.String()] = true
			}
		}
		for _, s := range b.Sites {
			for _, g := range b.Grades {
				if !paidNow[s.FacilityID.String()+g.ID.String()] {
					b.MissingPrices++
				}
			}
		}
		return tx.QueryRow(ctx,
			`SELECT count(*) FROM coffee_prices WHERE session_id = $1 AND status = 'pending_approval' AND facility_id = ANY ($2::uuid[])`,
			sessionID, db.UUIDStrings(siteIDs)).Scan(&b.PendingCount)
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// ---------------------------------------------------------------------------
// Reference prices
// ---------------------------------------------------------------------------

type ReferencePrice struct {
	ID            uuid.UUID  `json:"id"`
	CoffeeForm    string     `json:"coffee_form"`
	PricePerKg    string     `json:"price_per_kg"`
	Source        string     `json:"source"`
	EffectiveFrom time.Time  `json:"effective_from"`
	Notes         *string    `json:"notes"`
	CreatedBy     *uuid.UUID `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
}

type ReferenceInput struct {
	CoffeeForm    string     `json:"coffee_form" binding:"required,oneof=cherry wet_parchment dry_parchment green"`
	PricePerKg    string     `json:"price_per_kg" binding:"required,max=20"`
	Source        string     `json:"source" binding:"max=100"`
	EffectiveFrom *time.Time `json:"effective_from"`
	Notes         string     `json:"notes" binding:"max=500"`
}

const refSelect = `SELECT id, coffee_form, price_per_kg::text, source, effective_from, notes, created_by, created_at FROM reference_prices`

func (s *Service) AddReference(ctx context.Context, p *authz.Principal, sessionID uuid.UUID, in ReferenceInput, m Meta) (*ReferencePrice, error) {
	price, err := money.ParseAmount(in.PricePerKg)
	if err != nil || price <= 0 {
		return nil, httpx.FieldErr("price_per_kg", "must be a positive decimal string")
	}
	effective := time.Now()
	if in.EffectiveFrom != nil {
		effective = *in.EffectiveFrom
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = "NAEB"
	}
	var out ReferencePrice
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		id := ids.New()
		_, err := tx.Exec(ctx,
			`INSERT INTO reference_prices (id, organization_id, session_id, coffee_form, price_per_kg, source, effective_from, notes, created_by)
			 VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8, $9)`,
			id, p.OrgID, sessionID, in.CoffeeForm, price.String(), source, effective, optString(in.Notes), p.UserID)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, refSelect+` WHERE id = $1`, id).Scan(&out.ID, &out.CoffeeForm, &out.PricePerKg, &out.Source,
			&out.EffectiveFrom, &out.Notes, &out.CreatedBy, &out.CreatedAt); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "reference_price.create",
			EntityType: "coffee_session", EntityID: sessionID, Data: in, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) ListReferences(ctx context.Context, p *authz.Principal, sessionID uuid.UUID) ([]ReferencePrice, error) {
	var out []ReferencePrice
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, refSelect+` WHERE session_id = $1 AND organization_id = $2 ORDER BY coffee_form, effective_from DESC`,
			sessionID, p.OrgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ReferencePrice])
		return err
	})
	if out == nil {
		out = []ReferencePrice{}
	}
	return out, err
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// Approvers lists the people who hold pricing.approve for the whole organization.
func (s *Service) Approvers(ctx context.Context, p *authz.Principal) ([]approvals.Contact, error) {
	var out []approvals.Contact
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = approvals.Approvers(ctx, tx, p.OrgID, "pricing.approve", approvals.Scope{OrgWide: true}, nil)
		return err
	})
	return out, err
}
