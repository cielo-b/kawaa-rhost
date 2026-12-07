package organizations

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// WeightTolerance is the weight difference the cooperative allows before a
// weighing is flagged for a manager: a percentage of the sent weight, at least
// MinKg and at most MaxKg where those are set. It applies to loads sent to a
// washing station and to farmers' coffee carried to a site.
type WeightTolerance struct {
	Percent string  `json:"percent"`
	MinKg   *string `json:"min_kg"`
	MaxKg   *string `json:"max_kg"`
}

type WeightToleranceInput struct {
	Percent string `json:"percent" binding:"required,max=10"`
	// Empty or absent means no floor, and no ceiling.
	MinKg  string `json:"min_kg" binding:"max=20"`
	MaxKg  string `json:"max_kg" binding:"max=20"`
	Reason string `json:"reason" binding:"required,min=3,max=500"`
}

// The most the column accepts.
const maxPercentBP = 50 * 100

const toleranceColumns = `weight_variance_tolerance_percent::text, weight_variance_min_kg::text, weight_variance_max_kg::text`

func loadTolerance(ctx context.Context, tx pgx.Tx, p *authz.Principal, lock string) (WeightTolerance, error) {
	var t WeightTolerance
	err := tx.QueryRow(ctx, `SELECT `+toleranceColumns+` FROM organizations WHERE id = $1`+lock, p.OrgID).
		Scan(&t.Percent, &t.MinKg, &t.MaxKg)
	return t, err
}

func (s *Service) WeightTolerance(ctx context.Context, p *authz.Principal) (*WeightTolerance, error) {
	var out WeightTolerance
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = loadTolerance(ctx, tx, p, "")
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SetWeightTolerance changes the limit for weighings from now on. Raising it is
// how a loss could be made to disappear, so who, when, why and what it was
// before all go to the audit log.
func (s *Service) SetWeightTolerance(ctx context.Context, p *authz.Principal, in WeightToleranceInput, m Meta) (*WeightTolerance, error) {
	percent, err := money.ParsePercent(strings.TrimSpace(in.Percent))
	if err != nil || percent < 0 || percent > maxPercentBP {
		return nil, httpx.FieldErr("percent", "must be from 0 to 50, with at most two decimals")
	}
	weight := func(field, raw string) (*string, *money.Grams, error) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil, nil, nil
		}
		g, err := money.ParseWeight(raw)
		if err != nil || g < 0 || g > 1_000_000_000 {
			return nil, nil, httpx.FieldErr(field, "must be a weight in kg, e.g. 0.5, or empty")
		}
		text := g.String()
		return &text, &g, nil
	}
	minText, minGrams, err := weight("min_kg", in.MinKg)
	if err != nil {
		return nil, err
	}
	maxText, maxGrams, err := weight("max_kg", in.MaxKg)
	if err != nil {
		return nil, err
	}
	if minGrams != nil && maxGrams != nil && *minGrams > *maxGrams {
		return nil, httpx.FieldErr("max_kg", "must not be less than the minimum")
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) < 3 {
		return nil, httpx.FieldErr("reason", "say why the limit is changing")
	}

	var out WeightTolerance
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		was, err := loadTolerance(ctx, tx, p, " FOR UPDATE")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE organizations SET weight_variance_tolerance_percent = $2::numeric, weight_variance_min_kg = $3::numeric,
			   weight_variance_max_kg = $4::numeric, updated_at = now() WHERE id = $1`,
			p.OrgID, money.Cents(percent).String(), minText, maxText); err != nil {
			return err
		}
		if out, err = loadTolerance(ctx, tx, p, ""); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "organization.weight_tolerance",
			EntityType: "organization", EntityID: p.OrgID, RequestID: m.RequestID,
			Data: map[string]any{"from": was, "to": out, "reason": reason}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
