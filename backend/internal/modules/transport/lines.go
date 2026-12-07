package transport

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/money"
)

// The site sends a load as one total. The washing station weighs it by grade, as
// a farmer's coffee is weighed: that is what prices it (agents/station.go).

type LoadLineInput struct {
	GradeID *uuid.UUID `json:"grade_id" binding:"required"`
	Kg      string     `json:"kg" binding:"required,max=20"`
}

// LoadLine is the station's weight of one grade of a load. It is told to whoever
// is told the station's total.
type LoadLine struct {
	GradeID    uuid.UUID `json:"grade_id"`
	GradeCode  string    `json:"grade_code"`
	GradeName  string    `json:"grade_name"`
	ReceivedKg string    `json:"received_kg"`
}

// LinesJSON selects the lines of the load aliased d, as a JSON array.
const LinesJSON = `(SELECT COALESCE(jsonb_agg(jsonb_build_object(
         'grade_id', l.grade_id, 'grade_code', g.code, 'grade_name', g.name,
         'received_kg', l.received_kg::text) ORDER BY g.name), '[]'::jsonb)
       FROM dispatch_lines l JOIN coffee_grades g ON g.id = l.grade_id WHERE l.dispatch_id = d.id)`

type gradeWeight struct {
	gradeID uuid.UUID
	grams   money.Grams
}

// stationWeights reads what the station weighed: grade lines, whose sum is the
// total, or only the total (older apps). A total sent along with lines must
// agree with them. A grade may weigh nothing, and is then left out; the load
// may not.
func stationWeights(total string, lines []LoadLineInput) ([]gradeWeight, money.Grams, error) {
	out := make([]gradeWeight, 0, len(lines))
	seen := map[uuid.UUID]bool{}
	var sum money.Grams
	for _, l := range lines {
		if seen[*l.GradeID] {
			return nil, 0, httpx.FieldErr("lines", "must name each grade once")
		}
		seen[*l.GradeID] = true
		g, err := money.ParseWeight(l.Kg)
		if err != nil || g < 0 {
			return nil, 0, httpx.FieldErr("lines", "each grade needs a weight in kg, e.g. 62.5")
		}
		sum += g
		if g > 0 {
			out = append(out, gradeWeight{gradeID: *l.GradeID, grams: g})
		}
	}
	if total == "" && len(lines) > 0 {
		if sum <= 0 {
			return nil, 0, httpx.FieldErr("lines", "the load must weigh something")
		}
		return out, sum, nil
	}
	weight, err := money.ParseWeight(total)
	if err != nil || weight <= 0 {
		return nil, 0, httpx.FieldErr("received_kg", "must be a weight in kg above zero, e.g. 632")
	}
	if len(lines) > 0 && weight != sum {
		return nil, 0, httpx.FieldErr("received_kg", "must equal the sum of the grades")
	}
	return out, weight, nil
}

// saveLines stores the station's grades. Each must be the organization's and of
// the load's coffee form. A grade switched off since is accepted: the phone may
// have weighed it offline.
func saveLines(ctx context.Context, tx pgx.Tx, orgID, dispatchID uuid.UUID, form string, weights []gradeWeight) error {
	for _, w := range weights {
		tag, err := tx.Exec(ctx,
			`INSERT INTO dispatch_lines (dispatch_id, organization_id, grade_id, received_kg)
			 SELECT $1, $2, id, $4::numeric FROM coffee_grades WHERE id = $3 AND organization_id = $2 AND coffee_form = $5`,
			dispatchID, orgID, w.gradeID, w.grams.String(), form)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.FieldErr("lines", "must be grades of this kind of coffee")
		}
	}
	return nil
}
