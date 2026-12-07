package oversight

// The report on one cooperative: what a regulator needs to know first.
//
// Each section needs both the regulator's grant over the cooperative and the person's permission for
// that card, and is null without either. A warning belongs to a card and goes with it. Activity (bought, paid, sold, income,
// costs) follows the chosen season; debts, balances, stock, members and structure are as they stand
// today, because money still owed matters whichever season it came from.

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/modules/loans"
	"kawaa/internal/modules/stock"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

// How long money may be owed before the report raises it.
const (
	farmerWaitDays = 30
	workerWaitDays = 7
)

// The permission for each card of the report.
const (
	cardFarmerPayments = "oversight.farmer_payments.view"
	cardWorkers        = "oversight.workers.view"
	cardCoffee         = "oversight.coffee.view"
	cardFinance        = "oversight.finance.view"
	cardBuyers         = "oversight.buyers.view"
	cardMembers        = "oversight.members.view"
	cardStructure      = "oversight.structure.view"
)

// The kinds of warning.
const (
	WarnBelowReference  = "price_below_reference"
	WarnFarmersWaiting  = "farmers_waiting"
	WarnWorkersWaiting  = "workers_waiting"
	WarnBuyersOverdue   = "buyers_overdue"
	WarnWeightLosses    = "weight_losses"
	WarnCountDifference = "stock_count_differences"
	WarnLoansOverdue    = "loans_overdue"
	// The two below are checked against the regulator's own minimum price.
	WarnPaidBelowMinimum  = "paid_below_minimum"
	WarnPriceBelowMinimum = "price_below_minimum"
)

// Warning is something a regulator should look into. Only what is found is listed.
type Warning struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	// Amount is the money concerned and Kg the coffee, where the kind has one.
	Amount *string `json:"amount"`
	Kg     *string `json:"kg"`
	// Days is how long counts as too long, for the money owed.
	Days *int `json:"days"`
}

type FormPrice struct {
	CoffeeForm string `json:"coffee_form"`
	PricePerKg string `json:"price_per_kg"`
}

type FarmerPay struct {
	Bought        string      `json:"bought"`
	Paid          string      `json:"paid"`
	SecondPaid    string      `json:"second_payments"`
	Owed          string      `json:"owed"`
	FarmersOwed   int         `json:"farmers_owed"`
	OldestOwedOn  *string     `json:"oldest_owed_on"`
	AveragePrices []FormPrice `json:"average_prices"`
}

type WorkerPay struct {
	Paid         string  `json:"paid"`
	Owed         string  `json:"owed"`
	WorkersOwed  int     `json:"workers_owed"`
	OldestOwedOn *string `json:"oldest_owed_on"`
}

type CategoryAmount struct {
	Category string `json:"category"`
	Amount   string `json:"amount"`
}

type Books struct {
	SalesIncome  string `json:"sales_income"`
	OtherIncome  string `json:"other_income"`
	CoffeeBought string `json:"coffee_bought"`
	Costs        string `json:"costs"`
	// Result is income less the coffee bought and the costs. Coffee still in stock is not counted back,
	// so it is not an accounting surplus.
	Result       string           `json:"result"`
	Cash         string           `json:"cash"`
	Bank         string           `json:"bank"`
	MobileMoney  string           `json:"mobile_money"`
	Loans        string           `json:"loans"`
	OwedByBuyers string           `json:"owed_by_buyers"`
	TopExpenses  []CategoryAmount `json:"top_expenses"`
	// LoanList is the loan register, without what is repaid or cancelled.
	LoanList []OpenLoan `json:"loan_list"`
}

// OpenLoan is a loan still being repaid.
type OpenLoan struct {
	Lender      string  `json:"lender"`
	Principal   string  `json:"principal"`
	Outstanding string  `json:"outstanding"`
	DueOn       *string `json:"due_on"`
	Overdue     bool    `json:"overdue"`
}

// openLoans reads the loans still owed, and warns of those past their date.
func openLoans(ctx context.Context, tx pgx.Tx, coop uuid.UUID, b *Books, out *Report) error {
	all, err := loans.Read(ctx, tx, coop, nil)
	if err != nil {
		return err
	}
	var late int
	var owed money.Cents
	for _, l := range all {
		if l.Status != "open" && l.Status != "overdue" {
			continue
		}
		overdue := l.Status == "overdue"
		b.LoanList = append(b.LoanList, OpenLoan{Lender: l.Lender, Principal: l.Principal, Outstanding: l.Outstanding, DueOn: l.DueOn, Overdue: overdue})
		if overdue {
			c, err := money.ParseAmount(l.Outstanding)
			if err != nil {
				return err
			}
			late, owed = late+1, owed+c
		}
	}
	if late > 0 {
		amount := owed.String()
		out.Warnings = append(out.Warnings, Warning{Kind: WarnLoansOverdue, Count: late, Amount: &amount})
	}
	return nil
}

type CoffeeRow struct {
	CoffeeForm string  `json:"coffee_form"`
	GradeCode  *string `json:"grade_code"`
	GradeName  *string `json:"grade_name"`
	// BoughtKg came from farmers, for BoughtAmount; AddedKg was processed or taken into stock; SoldKg
	// went to buyers.
	BoughtKg     string `json:"bought_kg"`
	BoughtAmount string `json:"bought_amount"`
	AddedKg      string `json:"added_kg"`
	SoldKg       string `json:"sold_kg"`
	StockKg      string `json:"stock_kg"`
}

type Members struct {
	Total       int `json:"total"`
	Members     int `json:"members"`
	NonMembers  int `json:"non_members"`
	Applicants  int `json:"applicants"`
	Women       int `json:"women"`
	Men         int `json:"men"`
	OtherGender int `json:"other_gender"`
	// Delivering is how many of them brought coffee in the season.
	Delivering int `json:"delivering"`
}

type SiteCount struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type Structure struct {
	Sites  []SiteCount `json:"sites"`
	Agents int         `json:"agents"`
}

type Report struct {
	Currency      string           `json:"currency"`
	GeneratedAt   time.Time        `json:"generated_at"`
	Warnings      []Warning        `json:"warnings"`
	FarmerPayment *FarmerPay       `json:"farmer_payments"`
	Workers       *WorkerPay       `json:"workers"`
	Finance       *Books           `json:"finance"`
	Buyers        *stock.BuyerBook `json:"buyers"`
	Coffee        []CoffeeRow      `json:"coffee"`
	// Deliveries is how many times farmers brought coffee; it belongs to the coffee card.
	Deliveries *int       `json:"deliveries"`
	Members    *Members   `json:"members"`
	Structure  *Structure `json:"structure"`
}

// span is the dates of the chosen season, or all of time. to is exclusive.
type span struct {
	season   *uuid.UUID
	from, to time.Time
}

// reportRequest is what a report is built for. The grant must already have been checked.
type reportRequest struct {
	p      *authz.Principal
	coop   uuid.UUID
	scopes []string
	season *uuid.UUID
	own    minimums
	// brief works out the warnings and the figures of the overview, and leaves the rest empty.
	brief bool
}

// Report builds the report from the sections this regulator was granted.
func (s *Service) Report(ctx context.Context, p *authz.Principal, coop uuid.UUID, season *uuid.UUID) (*Report, error) {
	q := reportRequest{p: p, coop: coop, season: season}
	if err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := requireOverseer(ctx, tx, p); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT COALESCE(array_agg(scope), '{}') FROM regulator_access
			WHERE regulator_id = $1 AND cooperative_id = $2`, p.OrgID, coop).Scan(&q.scopes)
	}); err != nil {
		return nil, err
	}
	var err error
	if q.own, err = s.ownMinimums(ctx, p); err != nil {
		return nil, err
	}
	var out *Report
	err = s.readAny(ctx, p, coop, []string{ScopePurchasesStock, ScopeFarmersMembers, ScopePricesFinance, ScopeStatistics}, func(tx pgx.Tx) error {
		out, err = build(ctx, tx, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// build reads the report inside a transaction acting for the cooperative.
func build(ctx context.Context, tx pgx.Tx, q reportRequest) (*Report, error) {
	coop, season, own := q.coop, q.season, q.own
	has := func(any ...string) bool {
		return slices.ContainsFunc(any, func(x string) bool { return slices.Contains(q.scopes, x) })
	}
	may := q.p.Grants.HasOrgWide
	out := &Report{Warnings: []Warning{}}
	if err := tx.QueryRow(ctx, `SELECT default_currency, now() FROM organizations WHERE id = $1`, coop).
		Scan(&out.Currency, &out.GeneratedAt); err != nil {
		return nil, err
	}
	in, err := seasonSpan(ctx, tx, coop, season)
	if err != nil {
		return nil, err
	}
	if has(ScopePricesFinance) && may(cardFarmerPayments) {
		if err := belowMinimum(ctx, tx, coop, in, own, out); err != nil {
			return nil, err
		}
		if out.FarmerPayment, err = farmerPay(ctx, tx, coop, in, out, q.brief); err != nil {
			return nil, err
		}
	}
	if has(ScopePricesFinance) && may(cardWorkers) {
		if out.Workers, err = workerPay(ctx, tx, coop, in, out); err != nil {
			return nil, err
		}
	}
	if has(ScopePricesFinance) && may(cardFinance) {
		if out.Finance, err = books(ctx, tx, coop, in, q.brief); err != nil {
			return nil, err
		}
		if err := openLoans(ctx, tx, coop, out.Finance, out); err != nil {
			return nil, err
		}
	}
	if has(ScopePricesFinance) && may(cardBuyers) {
		book, err := stock.ReadBuyerBook(ctx, tx, coop, in.from, in.to)
		if err != nil {
			return nil, err
		}
		if !may(permRecords) {
			book.Items = []stock.BuyerLine{}
		}
		out.Buyers = &book
		if book.OverdueSales > 0 {
			out.Warnings = append(out.Warnings, Warning{Kind: WarnBuyersOverdue, Count: book.OverdueSales, Amount: &book.Total.Overdue})
		}
	}
	if has(ScopePurchasesStock, ScopeStatistics) && may(cardCoffee) {
		if out.Coffee, err = coffeeFor(ctx, tx, coop, in, q.brief); err != nil {
			return nil, err
		}
		if !q.brief {
			if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM deliveries
			WHERE organization_id = $1 AND status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR session_id = $2)`,
				coop, in.season).Scan(&out.Deliveries); err != nil {
				return nil, err
			}
		}
	}
	if has(ScopePurchasesStock) && may(cardCoffee) {
		if err := lossWarnings(ctx, tx, coop, in, out); err != nil {
			return nil, err
		}
	}
	if has(ScopeFarmersMembers, ScopeStatistics) && may(cardMembers) {
		if out.Members, err = members(ctx, tx, coop, in, q.brief); err != nil {
			return nil, err
		}
	}
	if has(ScopeStatistics) && may(cardStructure) && !q.brief {
		if out.Structure, err = structure(ctx, tx, coop); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func farmerPay(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, out *Report, brief bool) (*FarmerPay, error) {
	f := FarmerPay{AveragePrices: []FormPrice{}}
	var lateFarmers int
	var late string
	days := farmerWaitDays
	// What is still due on a delivery is its total less what agents and payment runs have paid on it.
	if err := tx.QueryRow(ctx,
		`WITH due AS (
		   SELECT d.farmer_id, d.session_id, d.device_recorded_at AS at,
		          d.total_amount
		          - COALESCE((SELECT sum(i.amount) FROM farmer_cash_payment_items i WHERE i.delivery_id = d.id), 0)
		          - COALESCE((SELECT sum(i.amount) FROM farmer_payment_items i WHERE i.delivery_id = d.id), 0) AS owed
		     FROM deliveries d
		    WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND NOT d.cash_paid_at_delivery
		 ), open AS (SELECT * FROM due WHERE owed > 0),
		 bought AS (
		   SELECT COALESCE(sum(total_amount), 0) AS total FROM deliveries
		    WHERE organization_id = $1 AND status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR session_id = $2)
		 )
		 SELECT (SELECT total FROM bought)::numeric(16, 2)::text,
		        ((SELECT total FROM bought) - COALESCE((SELECT sum(owed) FROM open WHERE $2::uuid IS NULL OR session_id = $2), 0))::numeric(16, 2)::text,
		        (SELECT COALESCE(sum(total_amount), 0) FROM farmer_payment_runs
		          WHERE organization_id = $1 AND kind = 'second' AND status = 'paid' AND ($2::uuid IS NULL OR session_id = $2))::numeric(16, 2)::text,
		        COALESCE(sum(owed), 0)::numeric(16, 2)::text,
		        count(DISTINCT farmer_id)::int,
		        min(at)::date::text,
		        (count(DISTINCT farmer_id) FILTER (WHERE at < now() - make_interval(days => $3)))::int,
		        COALESCE(sum(owed) FILTER (WHERE at < now() - make_interval(days => $3)), 0)::numeric(16, 2)::text
		   FROM open`, coop, in.season, days).
		Scan(&f.Bought, &f.Paid, &f.SecondPaid, &f.Owed, &f.FarmersOwed, &f.OldestOwedOn, &lateFarmers, &late); err != nil {
		return nil, err
	}
	if lateFarmers > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnFarmersWaiting, Count: lateFarmers, Amount: &late, Days: &days})
	}
	if !brief {
		rows, err := tx.Query(ctx,
			`SELECT l.coffee_form, round(sum(l.subtotal) / sum(l.net_kg), 2)::text
			   FROM delivery_lines l JOIN deliveries d ON d.id = l.delivery_id AND d.organization_id = l.organization_id
			  WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR d.session_id = $2)
			  GROUP BY l.coffee_form ORDER BY l.coffee_form`, coop, in.season)
		if err != nil {
			return nil, err
		}
		if f.AveragePrices, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FormPrice]); err != nil {
			return nil, err
		}
	}
	var prices int
	var kg string
	if err := tx.QueryRow(ctx,
		`SELECT (SELECT count(*) FROM coffee_prices WHERE organization_id = $1 AND status = 'approved' AND below_reference
		          AND ($2::uuid IS NULL OR session_id = $2))::int,
		        (SELECT COALESCE(sum(l.net_kg), 0) FROM delivery_lines l
		           JOIN deliveries d ON d.id = l.delivery_id AND d.organization_id = l.organization_id
		           JOIN coffee_prices c ON c.id = l.price_id
		          WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND c.below_reference
		            AND ($2::uuid IS NULL OR d.session_id = $2))::text`, coop, in.season).Scan(&prices, &kg); err != nil {
		return nil, err
	}
	if prices > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnBelowReference, Count: prices, Kg: &kg})
	}
	return &f, nil
}

func workerPay(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, out *Report) (*WorkerPay, error) {
	var w WorkerPay
	var lateWorkers int
	var late string
	days := workerWaitDays
	if err := tx.QueryRow(ctx,
		`SELECT (SELECT COALESCE(sum(amount), 0) FROM labour_payments WHERE organization_id = $1 AND paid_at >= $2 AND paid_at < $3)::numeric(16, 2)::text,
		        COALESCE(sum(amount), 0)::numeric(16, 2)::text,
		        count(DISTINCT worker_id)::int,
		        min(work_date)::text,
		        (count(DISTINCT worker_id) FILTER (WHERE work_date < current_date - $4::int))::int,
		        COALESCE(sum(amount) FILTER (WHERE work_date < current_date - $4::int), 0)::numeric(16, 2)::text
		   FROM labour_attendance WHERE organization_id = $1 AND payment_id IS NULL AND amount > 0`,
		coop, in.from, in.to, days).Scan(&w.Paid, &w.Owed, &w.WorkersOwed, &w.OldestOwedOn, &lateWorkers, &late); err != nil {
		return nil, err
	}
	if lateWorkers > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnWorkersWaiting, Count: lateWorkers, Amount: &late, Days: &days})
	}
	return &w, nil
}

// books reads the ledger. Flows are of the entries dated in the span; balances are of all of them.
func books(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, brief bool) (*Books, error) {
	b := Books{TopExpenses: []CategoryAmount{}, LoanList: []OpenLoan{}}
	if brief { // the overview shows the loans alone
		err := tx.QueryRow(ctx, `SELECT COALESCE(sum(l.credit - l.debit), 0)::numeric(16, 2)::text
			FROM ledger_accounts a JOIN ledger_lines l ON l.account_id = a.id
			WHERE a.organization_id = $1 AND a.system_key = $2`, coop, ledger.Loans).Scan(&b.Loans)
		return &b, err
	}
	from, to := in.from.Format("2006-01-02"), in.to.Format("2006-01-02")
	if err := tx.QueryRow(ctx,
		`WITH l AS (
		   SELECT a.kind, a.system_key AS key, l.debit - l.credit AS net,
		          e.entry_date >= $2::date AND e.entry_date < $3::date AS dated
		     FROM ledger_lines l
		     JOIN ledger_entries e ON e.id = l.entry_id
		     JOIN ledger_accounts a ON a.id = l.account_id
		    WHERE l.organization_id = $1
		 ), s AS (
		   SELECT COALESCE(-sum(net) FILTER (WHERE dated AND key = $4), 0) AS sales,
		          COALESCE(-sum(net) FILTER (WHERE dated AND kind = 'income' AND key IS DISTINCT FROM $4), 0) AS other,
		          (SELECT COALESCE(sum(total_amount), 0) FROM deliveries
		            WHERE organization_id = $1 AND status IN ('recorded', 'verified') AND ($5::uuid IS NULL OR session_id = $5)) AS bought,
		          COALESCE(sum(net) FILTER (WHERE dated AND kind IN ('cost', 'expense')), 0) AS costs,
		          COALESCE(sum(net) FILTER (WHERE key = $6), 0) AS cash,
		          COALESCE(sum(net) FILTER (WHERE key = $7), 0) AS bank,
		          COALESCE(sum(net) FILTER (WHERE key = $8), 0) AS momo,
		          COALESCE(-sum(net) FILTER (WHERE key = $9), 0) AS loans,
		          COALESCE(sum(net) FILTER (WHERE key = $10), 0) AS owed
		     FROM l
		 )
		 SELECT sales::numeric(16, 2)::text, other::numeric(16, 2)::text, bought::numeric(16, 2)::text, costs::numeric(16, 2)::text,
		        (sales + other - bought - costs)::numeric(16, 2)::text,
		        cash::numeric(16, 2)::text, bank::numeric(16, 2)::text, momo::numeric(16, 2)::text,
		        loans::numeric(16, 2)::text, owed::numeric(16, 2)::text
		   FROM s`,
		coop, from, to, ledger.Sales, in.season, ledger.Cash, ledger.Bank, ledger.MobileMoney, ledger.Loans, ledger.OwedByBuyers).
		Scan(&b.SalesIncome, &b.OtherIncome, &b.CoffeeBought, &b.Costs, &b.Result, &b.Cash, &b.Bank, &b.MobileMoney, &b.Loans, &b.OwedByBuyers); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx,
		`SELECT a.name, sum(l.debit - l.credit)::numeric(16, 2)::text
		   FROM ledger_lines l
		   JOIN ledger_entries e ON e.id = l.entry_id
		   JOIN ledger_accounts a ON a.id = l.account_id
		  WHERE l.organization_id = $1 AND a.kind IN ('cost', 'expense') AND e.entry_date >= $2::date AND e.entry_date < $3::date
		  GROUP BY a.id, a.name HAVING sum(l.debit - l.credit) > 0
		  ORDER BY sum(l.debit - l.credit) DESC, a.name LIMIT 5`, coop, from, to)
	if err != nil {
		return nil, err
	}
	if b.TopExpenses, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CategoryAmount]); err != nil {
		return nil, err
	}
	return &b, nil
}

func coffee(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span) ([]CoffeeRow, error) {
	rows, err := tx.Query(ctx,
		onHand+`,
		 bought AS (
		   SELECT l.coffee_form AS form, l.grade_id, sum(l.net_kg) AS kg, sum(l.subtotal) AS amount
		     FROM delivery_lines l JOIN deliveries d ON d.id = l.delivery_id AND d.organization_id = l.organization_id
		    WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR d.session_id = $2)
		    GROUP BY 1, 2
		 ),
		 -- Netted within each document, so bagging, which moves coffee onto itself, adds nothing.
		 documents AS (
		   SELECT coffee_form AS form, grade_id, sum(kg_delta) AS kg FROM stock_movements
		    WHERE organization_id = $1 AND kind IN ('in', 'convert') AND moved_at >= $3 AND moved_at < $4
		      -- Parchment a dry mill received was already counted where it was bagged.
		      AND document_id NOT IN (SELECT id FROM dry_mill_documents WHERE organization_id = $1 AND kind = 'receipt')
		    GROUP BY document_id, coffee_form, grade_id
		 ),
		 added AS (SELECT form, grade_id, sum(kg) AS kg FROM documents WHERE kg > 0 GROUP BY 1, 2),
		 sold AS (
		   SELECT l.coffee_form AS form, l.grade_id, sum(l.kg) AS kg
		     FROM stock_out_requests r JOIN stock_out_request_lines l ON l.request_id = r.id
		    WHERE r.organization_id = $1 AND r.purpose = 'sale' AND r.status = 'approved' AND r.decided_at >= $3 AND r.decided_at < $4
		    GROUP BY 1, 2
		 ),
		 held AS (SELECT coffee_form AS form, grade_id, sum(kg) AS kg FROM moved GROUP BY 1, 2),
		 every AS (
		   SELECT form, grade_id, kg AS bought, amount, 0 AS added, 0 AS sold, 0 AS held FROM bought
		   UNION ALL SELECT form, grade_id, 0, 0, kg, 0, 0 FROM added
		   UNION ALL SELECT form, grade_id, 0, 0, 0, kg, 0 FROM sold
		   UNION ALL SELECT form, grade_id, 0, 0, 0, 0, kg FROM held
		 )
		 SELECT e.form, g.code, g.name, sum(e.bought)::numeric(16, 3)::text, sum(e.amount)::numeric(16, 2)::text, sum(e.added)::numeric(16, 3)::text,
		        sum(e.sold)::numeric(16, 3)::text, sum(e.held)::numeric(16, 3)::text
		   FROM every e LEFT JOIN coffee_grades g ON g.id = e.grade_id
		  GROUP BY e.form, g.code, g.name, g.sort_order
		 HAVING sum(e.bought) <> 0 OR sum(e.added) <> 0 OR sum(e.sold) <> 0 OR sum(e.held) <> 0
		  ORDER BY array_position(ARRAY['cherry', 'wet_parchment', 'dry_parchment', 'green'], e.form), g.sort_order, g.code NULLS LAST`,
		coop, in.season, in.from, in.to)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CoffeeRow])
	if out == nil {
		out = []CoffeeRow{}
	}
	return out, err
}

// coffeeFor is the coffee table, or for the overview only what was bought, in a single row.
func coffeeFor(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, brief bool) ([]CoffeeRow, error) {
	if !brief {
		return coffee(ctx, tx, coop, in)
	}
	var total CoffeeRow
	err := tx.QueryRow(ctx, `SELECT COALESCE(sum(total_net_kg), 0)::numeric(16, 3)::text FROM deliveries
		WHERE organization_id = $1 AND status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR session_id = $2)`,
		coop, in.season).Scan(&total.BoughtKg)
	return []CoffeeRow{total}, err
}

// lossWarnings raises coffee that went missing: between two weighings, or between the books and a count.
func lossWarnings(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, out *Report) error {
	var loads, counts int
	var lost, differs string
	if err := tx.QueryRow(ctx,
		`WITH flagged AS (
		   SELECT v.variance_kg AS kg FROM weight_variances v JOIN deliveries d ON d.id = v.delivery_id
		    WHERE v.organization_id = $1 AND v.status IN ('flagged', 'transporter_liable') AND ($2::uuid IS NULL OR d.session_id = $2)
		   UNION ALL
		   SELECT variance_kg FROM dispatches
		    WHERE organization_id = $1 AND variance_status IN ('flagged', 'transporter_liable') AND ($2::uuid IS NULL OR session_id = $2)
		 ), off AS (
		   SELECT abs(diff_kg) AS kg FROM stock_counts
		    WHERE organization_id = $1 AND status <> 'rejected' AND abs(diff_kg) > allowed_kg AND counted_at >= $3 AND counted_at < $4
		 )
		 SELECT (SELECT count(*) FROM flagged WHERE kg > 0)::int,
		        (SELECT COALESCE(sum(kg), 0) FROM flagged WHERE kg > 0)::numeric(16, 3)::text,
		        (SELECT count(*) FROM off)::int,
		        (SELECT COALESCE(sum(kg), 0) FROM off)::numeric(16, 3)::text`,
		coop, in.season, in.from, in.to).Scan(&loads, &lost, &counts, &differs); err != nil {
		return err
	}
	if loads > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnWeightLosses, Count: loads, Kg: &lost})
	}
	if counts > 0 {
		out.Warnings = append(out.Warnings, Warning{Kind: WarnCountDifference, Count: counts, Kg: &differs})
	}
	return nil
}

func members(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, brief bool) (*Members, error) {
	var m Members
	if brief {
		err := tx.QueryRow(ctx, `SELECT count(*)::int FROM farmers WHERE organization_id = $1 AND status NOT IN ('merged', 'exited')`,
			coop).Scan(&m.Total)
		return &m, err
	}
	err := tx.QueryRow(ctx,
		`SELECT count(*)::int,
		        (count(*) FILTER (WHERE membership_status = 'member'))::int,
		        (count(*) FILTER (WHERE membership_status = 'non_member'))::int,
		        (count(*) FILTER (WHERE membership_status = 'applicant'))::int,
		        (count(*) FILTER (WHERE gender = 'female'))::int,
		        (count(*) FILTER (WHERE gender = 'male'))::int,
		        (count(*) FILTER (WHERE gender NOT IN ('female', 'male')))::int,
		        (count(*) FILTER (WHERE EXISTS (SELECT 1 FROM deliveries d WHERE d.farmer_id = f.id AND d.organization_id = $1
		           AND d.status IN ('recorded', 'verified') AND ($2::uuid IS NULL OR d.session_id = $2))))::int
		   FROM farmers f WHERE f.organization_id = $1 AND f.status NOT IN ('merged', 'exited')`, coop, in.season).
		Scan(&m.Total, &m.Members, &m.NonMembers, &m.Applicants, &m.Women, &m.Men, &m.OtherGender, &m.Delivering)
	return &m, err
}

func structure(ctx context.Context, tx pgx.Tx, coop uuid.UUID) (*Structure, error) {
	var st Structure
	rows, err := tx.Query(ctx,
		`SELECT t.type, count(f.id)::int
		   FROM unnest(ARRAY['collection_site', 'washing_station', 'dry_mill', 'warehouse', 'office']) WITH ORDINALITY AS t (type, n)
		   LEFT JOIN facilities f ON f.type = t.type AND f.organization_id = $1 AND f.status = 'active'
		  GROUP BY t.type, t.n ORDER BY t.n`, coop)
	if err != nil {
		return nil, err
	}
	if st.Sites, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SiteCount]); err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `SELECT count(*)::int FROM field_agents WHERE organization_id = $1 AND status = 'active'`, coop).Scan(&st.Agents)
	return &st, err
}

func (h *Handler) report(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	season, err := seasonParam(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Report(c.Request.Context(), authz.From(c), id, season)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
