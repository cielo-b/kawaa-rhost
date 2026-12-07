package expenses

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
)

// StarterKind is one of the usual kinds of expense a coffee cooperative has.
type StarterKind struct {
	Name      string
	Treatment string
}

// Starter is the usual set of kinds of expense, so a cooperative does not begin with an empty list.
//
// Overhead is written off in the period it is spent. What goes into the cost of the coffee is added
// to its value instead. Daily workers, the agents' commission and the transport of cherry from the
// farms are not here: they are posted by their own screens and have accounts of their own.
var Starter = []StarterKind{
	{"Fuel: delivering coffee to buyers", "overhead"},
	{"Electricity and water", "overhead"},
	{"Repairs and maintenance", "overhead"},
	{"Airtime and internet", "overhead"},
	{"Office rent", "overhead"},
	{"Salaries and allowances", "overhead"},
	{"Stationery and printing", "overhead"},
	{"Bank and mobile money charges", "overhead"},
	{"Taxes, levies and licences", "overhead"},
	{"Insurance", "overhead"},
	{"Security", "overhead"},
	{"Meetings and training", "overhead"},
	{"Farmer support and extension", "overhead"},
	{"Other expenses", "overhead"},
	{"Sacks and packaging", "cost_of_coffee"},
	{"Processing supplies and chemicals", "cost_of_coffee"},
	{"Quality testing and cupping", "cost_of_coffee"},
}

// AddStarterCategories adds the usual kinds of expense that the cooperative does not have yet. A kind
// already there, under the same name in any capitals, is left as it is, so it is safe to ask twice and
// never overwrites a kind the Director has made their own. It answers with only what it added.
func (s *Service) AddStarterCategories(ctx context.Context, p *authz.Principal, m Meta) ([]Category, error) {
	added := []Category{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT lower(name) FROM expense_categories WHERE organization_id = $1`, p.OrgID)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			have[n] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, k := range Starter {
			if have[strings.ToLower(k.Name)] {
				continue
			}
			id, err := insertCategory(ctx, tx, p, k.Name, k.Treatment, m)
			if err != nil {
				return err
			}
			c, err := scanCategory(tx.QueryRow(ctx, `SELECT `+categoryColumns+categoryFrom+` WHERE c.id = $1`, id))
			if err != nil {
				return err
			}
			added = append(added, c)
		}
		return nil
	})
	return added, err
}
