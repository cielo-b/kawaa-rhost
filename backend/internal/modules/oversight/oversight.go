// Package oversight is what a regulator sees of the cooperatives it oversees.
//
// A regulator is an organization of its own; its people sign in to it, never to a
// cooperative. What it may read of each cooperative was granted when it was
// registered (table regulator_access), one kind of data at a time.
//
// Every read here checks the grant first, then runs in a READ ONLY transaction
// scoped to the cooperative, so the ordinary row-level security applies unchanged
// and nothing in this package can write to a cooperative.
package oversight

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
)

// The kinds of data a regulator can be granted. They match regulator_access.scope.
const (
	ScopePurchasesStock = "purchases_stock"
	ScopeFarmersMembers = "farmers_members"
	ScopePricesFinance  = "prices_finance"
	ScopeStatistics     = "statistics"
)

// onHand is the coffee each site holds, by form: what loads brought in plus the stock ledger (taken in by
// hand, sent out, converted, counted), the same sum the stock module makes. Reading the ledger alone would
// show a station that processes what it received as negative. $1 is the cooperative.
const onHand = `
  WITH moved AS (
    SELECT d.to_facility_id AS facility_id, d.coffee_form, l.grade_id, l.received_kg AS kg
      FROM dispatches d JOIN dispatch_lines l ON l.dispatch_id = d.id
     WHERE d.organization_id = $1 AND d.status = 'received' AND l.received_kg IS NOT NULL
    UNION ALL
    -- Kilos a load's categories do not account for (weighed only as a total).
    SELECT d.to_facility_id, d.coffee_form, NULL::uuid, d.received_kg - x.s
      FROM dispatches d
      LEFT JOIN LATERAL (SELECT COALESCE(sum(received_kg), 0) AS s FROM dispatch_lines WHERE dispatch_id = d.id) x ON true
     WHERE d.organization_id = $1 AND d.status = 'received' AND COALESCE(d.received_kg, 0) - x.s > 0.0005
    UNION ALL
    SELECT facility_id, coffee_form, grade_id, kg_delta FROM stock_movements WHERE organization_id = $1
  )`

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Cooperative struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	District *string   `json:"district"`
	Sector   *string   `json:"sector"`
	Scopes   []string  `json:"scopes"`
}

// Cooperatives lists the cooperatives this regulator may see, with what it may see of each.
func (s *Service) Cooperatives(ctx context.Context, p *authz.Principal) ([]Cooperative, error) {
	out := []Cooperative{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := requireOverseer(ctx, tx, p); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT o.id, o.code, o.name, o.district, o.sector, array_agg(a.scope ORDER BY a.scope)
			   FROM regulator_access a
			   JOIN organizations o ON o.id = a.cooperative_id
			  WHERE a.regulator_id = $1 AND o.status = 'active'
			  GROUP BY o.id ORDER BY o.name`, p.OrgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Cooperative, error) {
			var c Cooperative
			return c, r.Scan(&c.ID, &c.Code, &c.Name, &c.District, &c.Sector, &c.Scopes)
		})
		return err
	})
	return out, err
}

func requireRegulator(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE id = $1 AND type = 'regulator')`, orgID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.Forbidden("not_a_regulator", "Only a regulator can view other organizations.")
	}
	return nil
}

// The permissions of the regulator's own roles. Which cooperatives and which kinds of data are open
// is granted to the organization; these say what a person in it may do with that.
const (
	permView    = "oversight.view"
	permRecords = "oversight.records"
)

// requireOverseer is requireRegulator for a person who may view oversight at all.
func requireOverseer(ctx context.Context, tx pgx.Tx, p *authz.Principal) error {
	if err := requireRegulator(ctx, tx, p.OrgID); err != nil {
		return err
	}
	if !p.Grants.HasOrgWide(permView) {
		return httpx.Forbidden("permission_denied", "You do not have permission to view cooperatives.")
	}
	return nil
}

// needCard refuses a person without the permission for the card the data belongs to, so taking a card
// away also takes the detail behind it.
func needCard(p *authz.Principal, card string) error {
	if !p.Grants.HasOrgWide(card) {
		return httpx.Forbidden("permission_denied", "You do not have permission to view this.")
	}
	return nil
}

// read checks the regulator holds scope on the cooperative, then runs fn in a
// read-only transaction acting for that cooperative. A cooperative that does not
// exist and one that was never granted look the same, so ids cannot be probed.
func (s *Service) read(ctx context.Context, p *authz.Principal, coop uuid.UUID, scope string, fn func(tx pgx.Tx) error) error {
	return s.readAny(ctx, p, coop, []string{scope}, fn)
}

// readAny is read for a screen any one of several grants opens.
func (s *Service) readAny(ctx context.Context, p *authz.Principal, coop uuid.UUID, scopes []string, fn func(tx pgx.Tx) error) error {
	granted := false
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := requireOverseer(ctx, tx, p); err != nil {
			return err
		}
		return tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM regulator_access a JOIN organizations o ON o.id = a.cooperative_id
			                 WHERE a.regulator_id = $1 AND a.cooperative_id = $2 AND a.scope = ANY ($3::text[]) AND o.status = 'active')`,
			p.OrgID, coop, scopes).Scan(&granted)
	})
	if err != nil {
		return err
	}
	if !granted {
		return httpx.NotFound("cooperative_not_found", "No such cooperative, or you may not view this part of it.")
	}
	return s.inCooperative(ctx, p, coop, fn)
}

// inCooperative runs fn in a read-only transaction acting for the cooperative. The caller must
// already have checked the grant.
func (s *Service) inCooperative(ctx context.Context, p *authz.Principal, coop uuid.UUID, fn func(tx pgx.Tx) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only; nothing to commit
	if err := db.SetScope(ctx, tx, db.Scope{UserID: p.UserID, OrgID: coop}); err != nil {
		return err
	}
	return fn(tx)
}

type StockRow struct {
	Facility   string `json:"facility_name"`
	CoffeeForm string `json:"coffee_form"`
	// Category is the cooperative's own grade of the coffee (A1, A2, ...); null where it was not weighed by one.
	GradeCode *string `json:"grade_code"`
	GradeName *string `json:"grade_name"`
	Kg        string  `json:"kg"`
}

// Stock is what each site holds now, by form of coffee.
func (s *Service) Stock(ctx context.Context, p *authz.Principal, coop uuid.UUID) ([]StockRow, error) {
	out := []StockRow{}
	if err := needCard(p, cardCoffee); err != nil {
		return out, err
	}
	err := s.read(ctx, p, coop, ScopePurchasesStock, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			onHand+`SELECT f.name, m.coffee_form, g.code, g.name, sum(m.kg)::text
			   FROM moved m JOIN facilities f ON f.id = m.facility_id
			   LEFT JOIN coffee_grades g ON g.id = m.grade_id
			  GROUP BY f.name, m.coffee_form, g.code, g.name ORDER BY f.name, m.coffee_form, g.code NULLS LAST`, coop)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockRow, error) {
			var x StockRow
			return x, r.Scan(&x.Facility, &x.CoffeeForm, &x.GradeCode, &x.GradeName, &x.Kg)
		})
		return err
	})
	return out, err
}

type FarmerRow struct {
	ID               uuid.UUID `json:"id"`
	FarmerNumber     string    `json:"farmer_number"`
	FullName         string    `json:"full_name"`
	Gender           string    `json:"gender"`
	District         *string   `json:"district"`
	Sector           *string   `json:"sector"`
	MembershipStatus string    `json:"membership_status"`
}

// Farmers is the register without what identifies a person beyond a name: no
// phone, national id or payout account. Newest first, paged by cursor, and
// searchable by name or number.
func (s *Service) Farmers(ctx context.Context, p *authz.Principal, coop uuid.UUID, q string, page httpx.Page) (httpx.List[FarmerRow], error) {
	var out []FarmerRow
	for _, perm := range []string{cardMembers, permRecords} {
		if err := needCard(p, perm); err != nil {
			return httpx.NewList(out, page.Limit, func(f FarmerRow) uuid.UUID { return f.ID }), err
		}
	}
	err := s.read(ctx, p, coop, ScopeFarmersMembers, func(tx pgx.Tx) error {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(q)) + "%"
		rows, err := tx.Query(ctx,
			`SELECT id, farmer_number, full_name, gender, district, sector, membership_status
			   FROM farmers
			  WHERE organization_id = $1
			    AND ($2 = '%%' OR full_name ILIKE $2 OR farmer_number ILIKE $2)
			    AND ($3::uuid IS NULL OR id < $3)
			  ORDER BY id DESC LIMIT $4`, coop, like, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (FarmerRow, error) {
			var x FarmerRow
			return x, r.Scan(&x.ID, &x.FarmerNumber, &x.FullName, &x.Gender, &x.District, &x.Sector, &x.MembershipStatus)
		})
		return err
	})
	return httpx.NewList(out, page.Limit, func(f FarmerRow) uuid.UUID { return f.ID }), err
}

type PriceRow struct {
	GradeCode      string    `json:"grade_code"`
	GradeName      string    `json:"grade_name"`
	CoffeeForm     string    `json:"coffee_form"`
	PaymentTerms   string    `json:"payment_terms"`
	PricePerKg     string    `json:"price_per_kg"`
	Currency       string    `json:"currency"`
	EffectiveFrom  time.Time `json:"effective_from"`
	BelowReference bool      `json:"below_reference"`
	// BelowMinimum says it is under the regulator's own minimum: the one in force now for a price in
	// use in an open season, otherwise the one in force when the price took effect.
	BelowMinimum bool `json:"below_minimum"`
}

// Prices is the approved prices the cooperative pays, newest first.
func (s *Service) Prices(ctx context.Context, p *authz.Principal, coop uuid.UUID, season *uuid.UUID, limit int) ([]PriceRow, error) {
	out := []PriceRow{}
	if err := needCard(p, cardFarmerPayments); err != nil {
		return out, err
	}
	own, err := s.ownMinimums(ctx, p)
	if err != nil {
		return out, err
	}
	err = s.read(ctx, p, coop, ScopePricesFinance, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`WITH `+floorsSQL(4)+`,
			 priced AS (
			   SELECT g.code, g.name, g.coffee_form, c.payment_terms, c.price_per_kg, c.currency, c.effective_from, c.below_reference,
			          s.status = 'open' AND c.effective_from <= now() AND row_number() OVER (
			            PARTITION BY c.session_id, c.facility_id, c.grade_id, c.payment_terms, c.effective_from <= now()
			            ORDER BY c.effective_from DESC, c.version DESC) = 1 AS in_use
			     FROM coffee_prices c
			     JOIN coffee_grades g ON g.id = c.grade_id
			     JOIN coffee_sessions s ON s.id = c.session_id
			    WHERE c.organization_id = $1 AND c.status = 'approved' AND ($3::uuid IS NULL OR c.session_id = $3)
			 )
			 SELECT code, name, coffee_form, payment_terms, price_per_kg::text, currency, effective_from, below_reference,
			        COALESCE(price_per_kg < (SELECT price FROM floors f WHERE f.form = priced.coffee_form AND f.currency = priced.currency
			          AND f.since <= CASE WHEN in_use THEN now() ELSE priced.effective_from END ORDER BY f.since DESC LIMIT 1), false)
			   FROM priced ORDER BY effective_from DESC LIMIT $2`,
			append([]any{coop, limit, season}, own.args()...)...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PriceRow, error) {
			var x PriceRow
			return x, r.Scan(&x.GradeCode, &x.GradeName, &x.CoffeeForm, &x.PaymentTerms, &x.PricePerKg, &x.Currency, &x.EffectiveFrom, &x.BelowReference, &x.BelowMinimum)
		})
		return err
	})
	return out, err
}

type ExpenseRow struct {
	IncurredOn string `json:"incurred_on"`
	Category   string `json:"category"`
	Amount     string `json:"amount"`
}

type PaymentRunRow struct {
	PaidAt time.Time `json:"paid_at"`
	Kind   string    `json:"kind"`
	Total  string    `json:"total_amount"`
}

type Finance struct {
	Currency       string          `json:"currency"`
	ExpensesTotal  string          `json:"expenses_total"`
	PaidToFarmers  string          `json:"paid_to_farmers"`
	RecentExpenses []ExpenseRow    `json:"recent_expenses"`
	RecentPayments []PaymentRunRow `json:"recent_payments"`
}

// Finance is what the cooperative spent and what it paid its farmers: approved
// expenses and paid payment runs, with the latest of each. Not the cash book.
func (s *Service) Finance(ctx context.Context, p *authz.Principal, coop uuid.UUID, season *uuid.UUID) (*Finance, error) {
	f := Finance{RecentExpenses: []ExpenseRow{}, RecentPayments: []PaymentRunRow{}}
	if err := needCard(p, cardFinance); err != nil {
		return nil, err
	}
	err := s.read(ctx, p, coop, ScopePricesFinance, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT (SELECT default_currency FROM organizations WHERE id = $1),
			        (SELECT COALESCE(sum(amount), 0)::text FROM expenses WHERE organization_id = $1 AND status = 'approved' AND ($2::uuid IS NULL OR session_id = $2)),
			        (SELECT COALESCE(sum(total_amount), 0)::text FROM farmer_payment_runs WHERE organization_id = $1 AND status = 'paid' AND ($2::uuid IS NULL OR session_id = $2))`,
			coop, season).Scan(&f.Currency, &f.ExpensesTotal, &f.PaidToFarmers); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT e.incurred_on::text, c.name, e.amount::text FROM expenses e JOIN expense_categories c ON c.id = e.category_id
			  WHERE e.organization_id = $1 AND e.status = 'approved' AND ($2::uuid IS NULL OR e.session_id = $2) ORDER BY e.incurred_on DESC, e.id DESC LIMIT 50`, coop, season)
		if err != nil {
			return err
		}
		if f.RecentExpenses, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExpenseRow, error) {
			var x ExpenseRow
			return x, r.Scan(&x.IncurredOn, &x.Category, &x.Amount)
		}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx,
			`SELECT paid_at, kind, total_amount::text FROM farmer_payment_runs
			  WHERE organization_id = $1 AND status = 'paid' AND ($2::uuid IS NULL OR session_id = $2) ORDER BY paid_at DESC LIMIT 50`, coop, season)
		if err != nil {
			return err
		}
		f.RecentPayments, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PaymentRunRow, error) {
			var x PaymentRunRow
			return x, r.Scan(&x.PaidAt, &x.Kind, &x.Total)
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return &f, nil
}

type SeasonRow struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	StartsOn string    `json:"starts_on"`
	EndsOn   string    `json:"ends_on"`
	Status   string    `json:"status"`
}

// Seasons are the cooperative's buying seasons, latest first, for choosing which one to look at. Any
// grant on the cooperative opens them: a season says nothing beyond its name and dates.
func (s *Service) Seasons(ctx context.Context, p *authz.Principal, coop uuid.UUID) ([]SeasonRow, error) {
	out := []SeasonRow{}
	err := s.readAny(ctx, p, coop, []string{ScopePurchasesStock, ScopeFarmersMembers, ScopePricesFinance, ScopeStatistics}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT id, code, name, starts_on::text, ends_on::text, status FROM coffee_sessions
			  WHERE organization_id = $1 AND status <> 'draft' ORDER BY starts_on DESC, id DESC`, coop)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SeasonRow, error) {
			var x SeasonRow
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.StartsOn, &x.EndsOn, &x.Status)
		})
		return err
	})
	return out, err
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterTenant registers the routes; they run inside the regulator's own organization.
func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/oversight/cooperatives", httpx.Handle(h.cooperatives))
	r.GET("/oversight/summary", httpx.Handle(h.summary))
	r.GET("/oversight/minimum-prices", httpx.Handle(h.minimumPrices))
	r.POST("/oversight/minimum-prices", httpx.Handle(h.setMinimumPrice))
	r.GET("/oversight/cooperatives/:id/seasons", httpx.Handle(h.seasons))
	r.GET("/oversight/cooperatives/:id/stock", httpx.Handle(h.stock))
	r.GET("/oversight/cooperatives/:id/farmers", httpx.Handle(h.farmers))
	r.GET("/oversight/cooperatives/:id/prices", httpx.Handle(h.prices))
	r.GET("/oversight/cooperatives/:id/finance", httpx.Handle(h.finance))
	r.GET("/oversight/cooperatives/:id/report", httpx.Handle(h.report))
	r.GET("/oversight/cooperatives/:id/traceability", httpx.Handle(h.traceability))
}

func coopID(c *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("cooperative_not_found", "No such cooperative, or you may not view this part of it.")
	}
	return id, nil
}

func (h *Handler) cooperatives(c *gin.Context) error {
	res, err := h.svc.Cooperatives(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) stock(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Stock(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) farmers(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Farmers(c.Request.Context(), authz.From(c), id, c.Query("q"), page)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) prices(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	season, err := seasonParam(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Prices(c.Request.Context(), authz.From(c), id, season, 200)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}

func (h *Handler) finance(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	season, err := seasonParam(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Finance(c.Request.Context(), authz.From(c), id, season)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

// seasonParam reads the optional season_id; empty means every season.
func seasonParam(c *gin.Context) (*uuid.UUID, error) {
	raw := c.Query("season_id")
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, httpx.FieldErr("season_id", "must be a season id")
	}
	return &id, nil
}

func (h *Handler) seasons(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Seasons(c.Request.Context(), authz.From(c), id)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, gin.H{"items": res})
	return nil
}
