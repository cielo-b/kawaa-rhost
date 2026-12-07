package stock

import (
	"context"
	"errors"
	"fmt"
	"kawaa/internal/platform/approvals"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

// Coffee leaves a station only once somebody who holds the stock approver role has agreed. The
// storekeeper's send-out or sale is a request; its kilos are reserved from then on, so they cannot
// be asked for twice, and the ledger changes only when the request is approved.

type reserve struct {
	grams int64
	sacks int
}

// reservedBy is what the requests waiting for approval hold back, by grade and coffee form. A
// request to leave out (the one being decided) is not counted against itself.
func reservedBy(ctx context.Context, tx pgx.Tx, orgID, facility, except uuid.UUID) (map[key]reserve, error) {
	rows, err := tx.Query(ctx,
		`SELECT l.grade_id, l.coffee_form, round(sum(l.kg) * 1000)::bigint, sum(l.sacks)::int
		   FROM stock_out_requests r JOIN stock_out_request_lines l ON l.request_id = r.id
		  WHERE r.organization_id = $1 AND r.facility_id = $2 AND r.status = 'pending' AND r.id <> $3
		  GROUP BY 1, 2`, orgID, facility, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[key]reserve{}
	for rows.Next() {
		var g *uuid.UUID
		var form string
		var r reserve
		if err := rows.Scan(&g, &form, &r.grams, &r.sacks); err != nil {
			return nil, err
		}
		out[keyOf(g, form)] = r
	}
	return out, rows.Err()
}

// available is what can still be asked for: what is held less what waiting requests hold back.
func available(b *bucket, r reserve) *bucket {
	if b == nil {
		return nil
	}
	c := *b
	c.outG += r.grams
	c.sacks -= r.sacks
	return &c
}

type OutRequestLine struct {
	LineNo     int        `json:"line_no"`
	GradeID    *uuid.UUID `json:"grade_id"`
	GradeName  *string    `json:"grade_name"`
	CoffeeForm string     `json:"coffee_form"`
	Kg         string     `json:"kg"`
	Sacks      int        `json:"sacks"`
	PricePerKg *string    `json:"price_per_kg"`
}

type OutRequest struct {
	ID         uuid.UUID `json:"id"`
	FacilityID uuid.UUID `json:"facility_id"`
	Purpose    string    `json:"purpose"`
	// Counterparty is where it goes, or who buys it.
	Counterparty *string          `json:"counterparty"`
	Reference    *string          `json:"reference"`
	Note         *string          `json:"note"`
	Currency     *string          `json:"currency"`
	CarrierName  *string          `json:"carrier_name"`
	CarrierPhone *string          `json:"carrier_phone"`
	CarrierPlate *string          `json:"carrier_plate"`
	Status       string           `json:"status"`
	Lines        []OutRequestLine `json:"lines"`
	TotalKg      string           `json:"total_kg"`
	TotalSacks   int              `json:"total_sacks"`
	Amount       *string          `json:"amount"`
	// Priced is true once every line of an approved sale has its price.
	Priced         bool       `json:"priced"`
	RequestedBy    *string    `json:"requested_by"`
	RequestedAt    time.Time  `json:"requested_at"`
	DecidedBy      *string    `json:"decided_by"`
	DecidedAt      *time.Time `json:"decided_at"`
	DecisionReason *string    `json:"decision_reason"`
	// Approvers are the stock approvers at the station to call while it waits; empty once decided.
	Approvers     []approvals.Contact `json:"approvers"`
	requestedByID uuid.UUID
}

const requestColumns = `r.id, r.facility_id, r.purpose, COALESCE(df.name, r.destination_other), r.reference, r.note, r.currency,
	r.carrier_name, r.carrier_phone, r.carrier_plate, r.status, ru.full_name, r.requested_at, du.full_name, r.decided_at, r.decision_reason, r.requested_by`
const requestFrom = ` FROM stock_out_requests r
	LEFT JOIN facilities df ON df.id = r.destination_facility_id
	LEFT JOIN users ru ON ru.id = r.requested_by
	LEFT JOIN users du ON du.id = r.decided_by`

func scanRequest(row pgx.Row) (OutRequest, error) {
	var r OutRequest
	err := row.Scan(&r.ID, &r.FacilityID, &r.Purpose, &r.Counterparty, &r.Reference, &r.Note, &r.Currency,
		&r.CarrierName, &r.CarrierPhone, &r.CarrierPlate, &r.Status, &r.RequestedBy, &r.RequestedAt, &r.DecidedBy, &r.DecidedAt, &r.DecisionReason, &r.requestedByID)
	r.Lines = []OutRequestLine{}
	r.Approvers = []approvals.Contact{}
	return r, err
}

// loadRequestLines fills in the lines and totals of the requests, with grade names.
func loadRequestLines(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, reqs []OutRequest, names gradeNames, showPrice bool) error {
	idx := map[uuid.UUID]int{}
	idList := make([]uuid.UUID, len(reqs))
	for i, r := range reqs {
		idx[r.ID] = i
		idList[i] = r.ID
	}
	if len(reqs) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx,
		`SELECT request_id, line_no, grade_id, coffee_form, kg::text, sacks, unit_price::text, round(kg * 1000)::bigint, round(kg * COALESCE(unit_price, 0) * 100)::bigint
		   FROM stock_out_request_lines WHERE organization_id = $1 AND request_id = ANY($2) ORDER BY request_id, line_no`, orgID, idList)
	if err != nil {
		return err
	}
	defer rows.Close()
	grams := make([]int64, len(reqs))
	unpriced := make([]bool, len(reqs))
	cents := make([]int64, len(reqs))
	for rows.Next() {
		var id uuid.UUID
		var l OutRequestLine
		var g, c int64
		if err := rows.Scan(&id, &l.LineNo, &l.GradeID, &l.CoffeeForm, &l.Kg, &l.Sacks, &l.PricePerKg, &g, &c); err != nil {
			return err
		}
		l.GradeName = names.name(l.GradeID)
		i := idx[id]
		if !showPrice {
			l.PricePerKg = nil
		} else if l.PricePerKg == nil {
			unpriced[i] = true
		}
		reqs[i].Lines = append(reqs[i].Lines, l)
		reqs[i].TotalSacks += l.Sacks
		grams[i] += g
		cents[i] += c
	}
	for i := range reqs {
		reqs[i].TotalKg = money.Grams(grams[i]).String()
		if showPrice && reqs[i].Purpose == "sale" && !unpriced[i] && len(reqs[i].Lines) > 0 {
			a := money.Cents(cents[i]).String()
			reqs[i].Amount = &a
		}
		reqs[i].Priced = showPrice && reqs[i].Purpose == "sale" && reqs[i].Status == "approved" && !unpriced[i] && len(reqs[i].Lines) > 0
	}
	return rows.Err()
}

// request records a send-out or sale as waiting for approval, and reserves its kilos.
func (s *Service) request(ctx context.Context, p *authz.Principal, facility, id uuid.UUID, o docOpts, lines []parsedLine, m Meta) (OutRequest, error) {
	var res OutRequest
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := lockStation(ctx, tx, p.OrgID, facility); err != nil {
			return err
		}
		if o.purpose != "sale" {
			var atMill bool
			if err := tx.QueryRow(ctx, `SELECT type = 'dry_mill' FROM facilities WHERE id = $1`, facility).Scan(&atMill); err != nil {
				return err
			}
			if atMill {
				return httpx.FieldErr("purpose", "a dry mill sells its coffee: record a sale to a buyer.")
			}
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		// The same request again returns what it did the first time.
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_out_requests WHERE id = $1 AND organization_id = $2)`, id, p.OrgID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			res, err = loadRequest(ctx, tx, p.OrgID, id, names, canSeePrice(p, facility))
			return err
		}
		if err := checkTargets(ctx, tx, p.OrgID, facility, &o); err != nil {
			return err
		}
		held, err := onHand(ctx, tx, p.OrgID, facility)
		if err != nil {
			return err
		}
		held2, err := reservedBy(ctx, tx, p.OrgID, facility, uuid.Nil)
		if err != nil {
			return err
		}
		for i, l := range lines {
			if err := gradeExists(ctx, tx, p.OrgID, l.k, fmt.Sprintf("lines[%d].grade_id", i)); err != nil {
				return err
			}
			if err := enoughFor(available(held[l.k], held2[l.k]), l.grams, l.sacks); err != nil {
				return err
			}
		}
		currency := ""
		if o.purpose == "sale" {
			if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&currency); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO stock_out_requests (id, organization_id, facility_id, purpose, destination_facility_id, destination_other, buyer_contact, reference, note, currency,
			                                 transporter_id, carrier_name, carrier_phone, carrier_plate, requested_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			id, p.OrgID, facility, o.purpose, o.dest, db.NullString(o.other), db.NullString(o.buyerContact), db.NullString(strings.TrimSpace(o.reference)), db.NullString(strings.TrimSpace(o.note)),
			db.NullString(currency), o.carrierID, db.NullString(o.carrierName), db.NullString(o.carrierPhone), db.NullString(o.carrierPlate), p.UserID); err != nil {
			return err
		}
		if o.purpose == "sale" {
			if err := rememberBuyer(ctx, tx, p.OrgID, p.UserID, o.other, o.buyerContact); err != nil {
				return err
			}
		}
		for i, l := range lines {
			var price any // a sale is priced afterwards, by a sales manager
			if _, err := tx.Exec(ctx,
				`INSERT INTO stock_out_request_lines (id, organization_id, request_id, line_no, grade_id, coffee_form, kg, sacks, unit_price)
				 VALUES ($1, $2, $3, $4, $5, $6, ($7::numeric / 1000), $8, ($9::numeric / 100))`,
				ids.New(), p.OrgID, id, i+1, l.k.gradeID(), l.k.form, l.grams, l.sacks, price); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.out.request", EntityType: "stock_out_request", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"facility_id": facility, "purpose": o.purpose, "lines": len(lines)}}); err != nil {
			return err
		}
		res, err = loadRequest(ctx, tx, p.OrgID, id, names, canSeePrice(p, facility))
		return err
	})
	return res, err
}

func loadRequest(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, names gradeNames, showPrice bool) (OutRequest, error) {
	r, err := scanRequest(tx.QueryRow(ctx, `SELECT `+requestColumns+requestFrom+` WHERE r.id = $1 AND r.organization_id = $2`, id, orgID))
	if err != nil {
		return r, err
	}
	reqs := []OutRequest{r}
	if err := loadRequestLines(ctx, tx, orgID, reqs, names, showPrice); err != nil {
		return r, err
	}
	if err := loadApprovers(ctx, tx, orgID, reqs); err != nil {
		return r, err
	}
	return reqs[0], nil
}

// OutRequests lists the send-outs and sales asked for at a station, waiting ones first, then the
// newest. Status narrows it to pending, approved or rejected.
func (s *Service) OutRequests(ctx context.Context, p *authz.Principal, facility uuid.UUID, status string, limit int) ([]OutRequest, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	out := []OutRequest{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+requestColumns+requestFrom+
			` WHERE r.organization_id = $1 AND r.facility_id = $2 AND ($3 = '' OR r.status = $3)
			  ORDER BY (r.status = 'pending') DESC, r.requested_at DESC, r.id LIMIT $4`, p.OrgID, facility, status, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRequest(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		if err := loadRequestLines(ctx, tx, p.OrgID, out, names, canSeePrice(p, facility)); err != nil {
			return err
		}
		return loadApprovers(ctx, tx, p.OrgID, out)
	})
	return out, err
}

// DecideOut approves or rejects a send-out or sale that waits. Only a holder of the stock approver
// role at the station can, and not on their own request. Approving checks the coffee is still there
// and writes the movements to the ledger, as the storekeeper who asked; rejecting frees the kilos.
func (s *Service) DecideOut(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (OutRequest, error) {
	var out OutRequest
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility, by uuid.UUID
		var status string
		if err := tx.QueryRow(ctx, `SELECT facility_id, requested_by, status FROM stock_out_requests WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).
			Scan(&facility, &by, &status); err != nil {
			return err
		}
		if err := need(p, "stock.out.approve", facility); err != nil {
			return err
		}
		if by == p.UserID {
			return httpx.Forbidden("own_request", "A send-out must be decided by somebody other than the person who asked for it.")
		}
		if status != "pending" {
			return httpx.Conflict("not_pending", "This request has already been decided.")
		}
		reason := strings.TrimSpace(in.Reason)
		if in.Decision == "reject" && reason == "" {
			return httpx.FieldErr("reason", "is required to reject a request.")
		}
		if err := lockStation(ctx, tx, p.OrgID, facility); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		if in.Decision == "approve" {
			req, err := loadRequest(ctx, tx, p.OrgID, id, names, canSeePrice(p, facility))
			if err != nil {
				return err
			}
			var destID, transporter *uuid.UUID
			var destOther, cname, cphone, cplate *string
			if err := tx.QueryRow(ctx, `SELECT destination_facility_id, destination_other, transporter_id, carrier_name, carrier_phone, carrier_plate FROM stock_out_requests WHERE id = $1`, id).
				Scan(&destID, &destOther, &transporter, &cname, &cphone, &cplate); err != nil {
				return err
			}
			o := docOpts{kind: "out", purpose: req.Purpose, dest: destID, reference: orEmpty(req.Reference), note: orEmpty(req.Note), carrierID: transporter,
				carrierName: orEmpty(cname), carrierPhone: orEmpty(cphone), carrierPlate: orEmpty(cplate)}
			if destOther != nil {
				o.other = *destOther
			}
			lrows, err := tx.Query(ctx, `SELECT grade_id, coffee_form, round(kg * 1000)::bigint, sacks, round(COALESCE(unit_price, 0) * 100)::bigint FROM stock_out_request_lines WHERE request_id = $1 ORDER BY line_no`, id)
			if err != nil {
				return err
			}
			var lines []parsedLine
			for lrows.Next() {
				var g *uuid.UUID
				var form string
				var pl parsedLine
				var price int64
				if err := lrows.Scan(&g, &form, &pl.grams, &pl.sacks, &price); err != nil {
					lrows.Close()
					return err
				}
				pl.k, pl.price = keyOf(g, form), money.Cents(price)
				lines = append(lines, pl)
			}
			lrows.Close()
			held, err := onHand(ctx, tx, p.OrgID, facility)
			if err != nil {
				return err
			}
			others, err := reservedBy(ctx, tx, p.OrgID, facility, id)
			if err != nil {
				return err
			}
			for _, l := range lines {
				if err := enoughFor(available(held[l.k], others[l.k]), l.grams, l.sacks); err != nil {
					return err
				}
			}
			// The ledger records it as moved by the storekeeper who asked, on the day it was approved.
			if err := insertMovements(ctx, tx, p.OrgID, facility, id, o, lines, by); err != nil {
				return err
			}
		}
		next := map[string]string{"approve": "approved", "reject": "rejected"}[in.Decision]
		if _, err := tx.Exec(ctx,
			`UPDATE stock_out_requests SET status = $2, decided_by = $3, decided_at = now(), decision_reason = $4 WHERE id = $1`,
			id, next, p.UserID, db.NullString(reason)); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.out." + in.Decision, EntityType: "stock_out_request", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"reason": reason}}); err != nil {
			return err
		}
		out, err = loadRequest(ctx, tx, p.OrgID, id, names, canSeePrice(p, facility))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

func orEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

type PriceLine struct {
	LineNo     int    `json:"line_no" binding:"required,gte=1"`
	PricePerKg string `json:"price_per_kg" binding:"required"`
}

type PricesInput struct {
	Lines []PriceLine `json:"lines" binding:"required,min=1,max=20,dive"`
	// DueOn is the date the buyer is to have paid by, agreed when the sale is priced. Left out, the date
	// is not touched; sent empty, it is cleared.
	DueOn *string `json:"due_on"`
}

// SetPrices sets what each line of a sale sold for. The storekeeper sends the coffee out without a
// price; a sales manager gives it afterwards, once the send-out is approved. Every line must be priced,
// and a price can be corrected later: each change is kept in the audit log with what it replaced.
func (s *Service) SetPrices(ctx context.Context, p *authz.Principal, id uuid.UUID, in PricesInput, m Meta) (OutRequest, error) {
	prices := map[int]money.Cents{}
	for i, l := range in.Lines {
		c, err := money.ParseAmount(l.PricePerKg)
		if err != nil {
			return OutRequest{}, httpx.FieldErr(fmt.Sprintf("lines[%d].price_per_kg", i), err.Error())
		}
		if c <= 0 {
			return OutRequest{}, httpx.FieldErr(fmt.Sprintf("lines[%d].price_per_kg", i), "must be more than zero.")
		}
		if _, dup := prices[l.LineNo]; dup {
			return OutRequest{}, httpx.FieldErr(fmt.Sprintf("lines[%d].line_no", i), "this line is priced twice.")
		}
		prices[l.LineNo] = c
	}
	var out OutRequest
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility uuid.UUID
		var purpose, status string
		if err := tx.QueryRow(ctx, `SELECT facility_id, purpose, status FROM stock_out_requests WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).
			Scan(&facility, &purpose, &status); err != nil {
			return err
		}
		if err := need(p, "stock.price.set", facility); err != nil {
			return err
		}
		if purpose != "sale" {
			return httpx.Conflict("not_a_sale", "Only a sale has a price.")
		}
		if status != "approved" {
			return httpx.Conflict("not_approved", "A sale is priced once it has been approved and the coffee has gone out.")
		}
		rows, err := tx.Query(ctx, `SELECT line_no, unit_price::text FROM stock_out_request_lines WHERE request_id = $1 ORDER BY line_no`, id)
		if err != nil {
			return err
		}
		was := map[int]*string{}
		for rows.Next() {
			var n int
			var pr *string
			if err := rows.Scan(&n, &pr); err != nil {
				rows.Close()
				return err
			}
			was[n] = pr
		}
		rows.Close()
		if len(prices) != len(was) {
			return httpx.FieldErr("lines", "give the price of every line of the sale.")
		}
		for n := range prices {
			if _, ok := was[n]; !ok {
				return httpx.FieldErr("lines", fmt.Sprintf("the sale has no line %d.", n))
			}
		}
		for n, c := range prices {
			if _, err := tx.Exec(ctx, `UPDATE stock_out_request_lines SET unit_price = ($3::numeric / 100) WHERE request_id = $1 AND line_no = $2`, id, n, int64(c)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_movements SET unit_price = ($4::numeric / 100) WHERE organization_id = $1 AND document_id = $2 AND line_no = $3`, p.OrgID, id, n, int64(c)); err != nil {
				return err
			}
		}
		if err := notBelowPaid(ctx, tx, p.OrgID, facility, id); err != nil {
			return err
		}
		if err := postSale(ctx, tx, p, id, facility); err != nil {
			return err
		}
		if in.DueOn != nil {
			if _, _, err := setDueDate(ctx, tx, p, id, in.DueOn, m); err != nil {
				return err
			}
		}
		replaced := map[string]any{}
		for n, pr := range was {
			if pr != nil {
				replaced[fmt.Sprint(n)] = *pr
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.sale.price", EntityType: "stock_out_request", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"lines": len(prices), "replaced": replaced}}); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		out, err = loadRequest(ctx, tx, p.OrgID, id, names, true)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// loadApprovers puts, on each waiting request, the people at its station who may approve it, so the
// storekeeper can call them. Whoever asked is left out: they cannot decide their own.
func loadApprovers(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, reqs []OutRequest) error {
	byStation := map[uuid.UUID][]approvals.Contact{}
	for i := range reqs {
		r := &reqs[i]
		if r.Status != "pending" {
			continue
		}
		all, ok := byStation[r.FacilityID]
		if !ok {
			var err error
			all, err = approvals.Approvers(ctx, tx, orgID, "stock.out.approve", approvals.Scope{Facility: &r.FacilityID}, nil)
			if err != nil {
				return err
			}
			byStation[r.FacilityID] = all
		}
		for _, c := range all {
			if c.ID != r.requestedByID {
				r.Approvers = append(r.Approvers, c)
			}
		}
	}
	return nil
}
