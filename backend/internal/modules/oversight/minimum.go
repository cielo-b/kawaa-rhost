package oversight

// A regulator's own minimum price per kilo. It is not enforced on anybody: cooperatives never read
// it. It is what the regulator's report and price list are checked against, so that the regulator is
// warned. Only a regulator the platform administrator has allowed may keep one.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

const permSetMinimum = "oversight.minimum_price.manage"

type MinimumPrice struct {
	ID            uuid.UUID `json:"id"`
	CoffeeForm    string    `json:"coffee_form"`
	PricePerKg    string    `json:"price_per_kg"`
	Currency      string    `json:"currency"`
	EffectiveFrom time.Time `json:"effective_from"`
	Notes         *string   `json:"notes"`
	CreatedAt     time.Time `json:"created_at"`
}

type MinimumPrices struct {
	// Allowed says the platform administrator lets this regulator keep minimum prices.
	Allowed bool           `json:"allowed"`
	Items   []MinimumPrice `json:"items"`
}

type MinimumPriceInput struct {
	CoffeeForm    string     `json:"coffee_form" binding:"required,oneof=cherry wet_parchment dry_parchment green"`
	PricePerKg    string     `json:"price_per_kg" binding:"required,max=20"`
	EffectiveFrom *time.Time `json:"effective_from"`
	Notes         string     `json:"notes" binding:"max=500"`
}

const minimumSelect = `SELECT id, coffee_form, price_per_kg::text, currency, effective_from, notes, created_at FROM regulator_prices`

func allowedToSet(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT can_set_prices FROM organizations WHERE id = $1`, orgID).Scan(&ok)
	return ok, err
}

// MinimumPrices lists the regulator's own minimum prices, newest first.
func (s *Service) MinimumPrices(ctx context.Context, p *authz.Principal) (*MinimumPrices, error) {
	out := MinimumPrices{Items: []MinimumPrice{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := requireOverseer(ctx, tx, p); err != nil {
			return err
		}
		var err error
		if out.Allowed, err = allowedToSet(ctx, tx, p.OrgID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, minimumSelect+` WHERE regulator_id = $1 ORDER BY effective_from DESC, created_at DESC LIMIT 500`, p.OrgID)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[MinimumPrice])
		if items != nil {
			out.Items = items
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SetMinimumPrice records a new minimum in the regulator's currency. It may be dated back, for one
// published before it was typed in. Rows are added, never edited.
func (s *Service) SetMinimumPrice(ctx context.Context, p *authz.Principal, in MinimumPriceInput, requestID string) (*MinimumPrice, error) {
	price, err := money.ParseAmount(in.PricePerKg)
	if err != nil || price <= 0 {
		return nil, httpx.FieldErr("price_per_kg", "must be a positive decimal string")
	}
	effective := time.Now()
	if in.EffectiveFrom != nil {
		effective = *in.EffectiveFrom
	}
	var out MinimumPrice
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := requireRegulator(ctx, tx, p.OrgID); err != nil {
			return err
		}
		allowed, err := allowedToSet(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		if !allowed {
			return httpx.Forbidden("prices_not_allowed", "The platform administrator has not allowed this regulator to set prices.")
		}
		if !p.Grants.HasOrgWide(permSetMinimum) {
			return httpx.Forbidden("permission_denied", "You do not have permission to set the minimum price.")
		}
		id := ids.New()
		var note *string
		if n := strings.TrimSpace(in.Notes); n != "" {
			note = &n
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO regulator_prices (id, regulator_id, coffee_form, price_per_kg, currency, effective_from, notes, created_by)
			 SELECT $1, o.id, $3, $4::numeric, o.default_currency, $5, $6, $7 FROM organizations o WHERE o.id = $2`,
			id, p.OrgID, in.CoffeeForm, price.String(), effective, note, p.UserID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, minimumSelect+` WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[MinimumPrice]); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "regulator_price.create",
			EntityType: "regulator_price", EntityID: id, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// minimums is a regulator's minimum prices, carried as arrays into a query that runs for a
// cooperative, which cannot read them itself.
type minimums struct {
	forms, currencies, prices []string
	from                      []time.Time
}

// floorsSQL is those arrays as a table, from parameter n on.
func floorsSQL(n int) string {
	return fmt.Sprintf(`floors AS (SELECT * FROM unnest($%d::text[], $%d::text[], $%d::numeric[], $%d::timestamptz[]) AS f (form, currency, price, since))`,
		n, n+1, n+2, n+3)
}

func (m minimums) args() []any { return []any{m.forms, m.currencies, m.prices, m.from} }

// ownMinimums reads the minimums of the regulator asking; none where it is not allowed to keep them.
func (s *Service) ownMinimums(ctx context.Context, p *authz.Principal) (minimums, error) {
	m := minimums{forms: []string{}, currencies: []string{}, prices: []string{}, from: []time.Time{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		allowed, err := allowedToSet(ctx, tx, p.OrgID)
		if err != nil || !allowed {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT coffee_form, currency, price_per_kg::text, effective_from FROM regulator_prices
			WHERE regulator_id = $1 ORDER BY effective_from, created_at`, p.OrgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var form, currency, price string
			var since time.Time
			if err := rows.Scan(&form, &currency, &price, &since); err != nil {
				return err
			}
			m.forms, m.currencies = append(m.forms, form), append(m.currencies, currency)
			m.prices, m.from = append(m.prices, price), append(m.from, since)
		}
		return rows.Err()
	})
	return m, err
}

// belowMinimum raises what the cooperative bought under the regulator's minimum, and the prices it
// is buying at now that are under it.
func belowMinimum(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, m minimums, out *Report) error {
	if len(m.forms) == 0 {
		return nil
	}
	var deliveries, prices int
	var kg, short string
	if err := tx.QueryRow(ctx,
		`WITH `+floorsSQL(3)+`,
		 under AS (
		   SELECT d.id, l.net_kg, (x.price - l.price_per_kg) * l.net_kg AS short
		     FROM delivery_lines l
		     JOIN deliveries d ON d.id = l.delivery_id AND d.organization_id = l.organization_id
		     JOIN LATERAL (SELECT price FROM floors f WHERE f.form = l.coffee_form AND f.currency = d.currency
		                    AND f.since <= d.device_recorded_at ORDER BY f.since DESC LIMIT 1) x ON l.price_per_kg < x.price
		    WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR d.session_id = $2)
		 ),
		 current AS (
		   SELECT DISTINCT ON (c.session_id, c.facility_id, c.grade_id, c.payment_terms) c.price_per_kg, c.currency, g.coffee_form
		     FROM coffee_prices c
		     JOIN coffee_grades g ON g.id = c.grade_id
		     JOIN coffee_sessions s ON s.id = c.session_id AND s.status = 'open'
		    WHERE c.organization_id = $1 AND c.status = 'approved' AND c.effective_from <= now()
		    ORDER BY c.session_id, c.facility_id, c.grade_id, c.payment_terms, c.effective_from DESC, c.version DESC
		 )
		 SELECT (SELECT count(DISTINCT id) FROM under)::int,
		        (SELECT COALESCE(sum(net_kg), 0) FROM under)::numeric(16, 3)::text,
		        (SELECT COALESCE(sum(short), 0) FROM under)::numeric(16, 2)::text,
		        (SELECT count(*) FROM current c
		           JOIN LATERAL (SELECT price FROM floors f WHERE f.form = c.coffee_form AND f.currency = c.currency
		                          AND f.since <= now() ORDER BY f.since DESC LIMIT 1) x ON c.price_per_kg < x.price)::int`,
		append([]any{coop, in.season}, m.args()...)...).Scan(&deliveries, &kg, &short, &prices); err != nil {
		return err
	}
	if deliveries > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnPaidBelowMinimum, Count: deliveries, Kg: &kg, Amount: &short})
	}
	if prices > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnPriceBelowMinimum, Count: prices})
	}
	return nil
}

func (h *Handler) minimumPrices(c *gin.Context) error {
	res, err := h.svc.MinimumPrices(c.Request.Context(), authz.From(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) setMinimumPrice(c *gin.Context) error {
	var in MinimumPriceInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.SetMinimumPrice(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}
