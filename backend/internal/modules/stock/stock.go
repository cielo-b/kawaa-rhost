// Package stock keeps the coffee a washing station holds: what came in, what
// was sent out, and what the storekeeper counted.
//
// Coffee comes in on the loads the receptionist weighs; they are counted straight
// from the weighings (by grade), never copied, so correcting a weighing corrects
// the stock too. The storekeeper may also take coffee in by hand, sends it out
// to a dry mill, a warehouse or elsewhere, and counts what is there. A count
// that differs from the books is put right in the books: at once if the
// difference is within the limit the administrator has set, otherwise when
// somebody other than the counter approves it.
//
// Every request carries an id made on the phone and the server treats a repeat
// as the same request, so sending again after a dropped connection can never
// send coffee out or record a count twice.
package stock

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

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

type Meta struct{ RequestID string }

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

var forms = map[string]bool{"cherry": true, "wet_parchment": true, "dry_parchment": true, "green": true}

func need(p *authz.Principal, perm string, station uuid.UUID) error {
	if !p.Grants.HasAt(perm, station) {
		return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
	}
	return nil
}

// checkStation says the facility is a washing station of this organization.
func checkStation(ctx context.Context, tx pgx.Tx, orgID, facilityID uuid.UUID, lock bool) error {
	q := `SELECT type FROM facilities WHERE id = $1 AND organization_id = $2`
	if lock {
		q += ` FOR UPDATE`
	}
	var kind string
	err := tx.QueryRow(ctx, q, facilityID, orgID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr("facility_id", "No such facility.")
	}
	if err != nil {
		return err
	}
	if kind == "dry_mill" {
		var has bool
		if err := tx.QueryRow(ctx, `SELECT has_dry_mill FROM organizations WHERE id = $1`, orgID).Scan(&has); err != nil {
			return err
		}
		if has {
			return nil
		}
	}
	if kind != "washing_station" {
		return httpx.FieldErr("facility_id", "Stock is kept at a washing station or the cooperative's dry mill.")
	}
	return nil
}

// lockStation is checkStation and also locks the facility, so two people moving or
// counting at once are dealt with one at a time and cannot together send out more
// than is there.
func lockStation(ctx context.Context, tx pgx.Tx, orgID, facilityID uuid.UUID) error {
	return checkStation(ctx, tx, orgID, facilityID, true)
}

type key struct {
	grade uuid.UUID // uuid.Nil: not by grade
	form  string
}

func keyOf(g *uuid.UUID, form string) key {
	if g == nil {
		return key{form: form}
	}
	return key{grade: *g, form: form}
}

func (k key) gradeID() *uuid.UUID {
	if k.grade == uuid.Nil {
		return nil
	}
	g := k.grade
	return &g
}

type bucket struct {
	// Grams: taken in (loads, by hand, bagged), sent out (positive), used up by bagging
	// (cherry that became dried coffee, positive), adjusted by counts (signed).
	inG, outG, usedG, adjG int64
	sacks                  int
	sacksKnown             bool // a count has been accepted, or the coffee was bagged, for this line
}

func (b *bucket) onHandG() int64 { return b.inG - b.outG - b.usedG + b.adjG }

// onHand is everything the station holds, by grade and coffee form.
func onHand(ctx context.Context, tx pgx.Tx, orgID, facilityID uuid.UUID) (map[key]*bucket, error) {
	out := map[key]*bucket{}
	at := func(k key) *bucket {
		if out[k] == nil {
			out[k] = &bucket{}
		}
		return out[k]
	}
	// Loads, by grade.
	rows, err := tx.Query(ctx,
		`SELECT l.grade_id, d.coffee_form, round(sum(l.received_kg) * 1000)::bigint
		   FROM dispatches d JOIN dispatch_lines l ON l.dispatch_id = d.id
		  WHERE d.organization_id = $1 AND d.to_facility_id = $2 AND d.status = 'received' AND l.received_kg IS NOT NULL
		  GROUP BY 1, 2`, orgID, facilityID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g uuid.UUID
		var form string
		var grams int64
		if err := rows.Scan(&g, &form, &grams); err != nil {
			rows.Close()
			return nil, err
		}
		at(key{g, form}).inG += grams
	}
	rows.Close()
	// Kilos a load's grades do not account for (weighed only as a total).
	rows, err = tx.Query(ctx,
		`SELECT d.coffee_form, round(sum(d.received_kg - COALESCE(x.s, 0)) * 1000)::bigint
		   FROM dispatches d
		   LEFT JOIN LATERAL (SELECT sum(received_kg) AS s FROM dispatch_lines WHERE dispatch_id = d.id) x ON true
		  WHERE d.organization_id = $1 AND d.to_facility_id = $2 AND d.status = 'received'
		    AND d.received_kg - COALESCE(x.s, 0) > 0.0005
		  GROUP BY 1`, orgID, facilityID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var form string
		var grams int64
		if err := rows.Scan(&form, &grams); err != nil {
			rows.Close()
			return nil, err
		}
		at(key{form: form}).inG += grams
	}
	rows.Close()
	// The ledger.
	// A grading row with sacks adds dried coffee; one without uses up the cherry it came from:
	// kept apart from other ins and outs.
	rows, err = tx.Query(ctx,
		`SELECT grade_id, coffee_form,
		        CASE WHEN kind = 'convert' AND sacks_delta > 0 THEN 'in' WHEN kind = 'convert' THEN 'used' ELSE kind END AS k,
		        round(sum(kg_delta) * 1000)::bigint, sum(sacks_delta)::int
		   FROM stock_movements WHERE organization_id = $1 AND facility_id = $2 GROUP BY 1, 2, 3`, orgID, facilityID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g *uuid.UUID
		var form, kind string
		var grams int64
		var sacks int
		if err := rows.Scan(&g, &form, &kind, &grams, &sacks); err != nil {
			rows.Close()
			return nil, err
		}
		b := at(keyOf(g, form))
		switch kind {
		case "in":
			b.inG += grams
		case "out":
			b.outG += -grams
		case "used":
			b.usedG += -grams
		default:
			b.adjG += grams
		}
		b.sacks += sacks
	}
	rows.Close()
	// Sacks are known once a count of the line has been accepted, or the coffee was bagged.
	rows, err = tx.Query(ctx,
		`SELECT grade_id, coffee_form FROM stock_counts WHERE organization_id = $1 AND facility_id = $2 AND status = 'accepted'
		 UNION
		 SELECT grade_id, coffee_form FROM stock_movements WHERE organization_id = $1 AND facility_id = $2 AND kind = 'convert' AND sacks_delta > 0`, orgID, facilityID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g *uuid.UUID
		var form string
		if err := rows.Scan(&g, &form); err != nil {
			rows.Close()
			return nil, err
		}
		at(keyOf(g, form)).sacksKnown = true
	}
	rows.Close()
	return out, nil
}

type gradeNames map[uuid.UUID]string

func loadGradeNames(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) (gradeNames, error) {
	rows, err := tx.Query(ctx, `SELECT id, name FROM coffee_grades WHERE organization_id = $1`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := gradeNames{}
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

func (g gradeNames) name(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	n, ok := g[*id]
	if !ok {
		return nil
	}
	return &n
}

// --- What is on hand ---------------------------------------------------------

type OnHandLine struct {
	GradeID    *uuid.UUID `json:"grade_id"`
	GradeName  *string    `json:"grade_name"`
	CoffeeForm string     `json:"coffee_form"`
	Kg         string     `json:"kg"`
	// Sacks on hand; null until a count of this line has been accepted, because loads
	// record sacks only as a total.
	Sacks *int `json:"sacks"`
	// How the kilos came about.
	InKg  string `json:"in_kg"`
	OutKg string `json:"out_kg"`
	// UsedKg is cherry that became dried coffee when it was bagged.
	UsedKg     string `json:"used_kg"`
	AdjustedKg string `json:"adjusted_kg"`
	// ReservedKg and ReservedSacks are what send-outs and sales waiting for approval have set
	// aside: still on the books, but not available to ask for again.
	ReservedKg    string `json:"reserved_kg"`
	ReservedSacks int    `json:"reserved_sacks"`
}

type OnHandResult struct {
	FacilityID uuid.UUID    `json:"facility_id"`
	Lines      []OnHandLine `json:"lines"`
	TotalKg    string       `json:"total_kg"`
}

func (s *Service) OnHand(ctx context.Context, p *authz.Principal, facility uuid.UUID) (OnHandResult, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return OnHandResult{}, err
	}
	res := OnHandResult{FacilityID: facility, Lines: []OnHandLine{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		held, err := onHand(ctx, tx, p.OrgID, facility)
		if err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		held2, err := reservedBy(ctx, tx, p.OrgID, facility, uuid.Nil)
		if err != nil {
			return err
		}
		for k := range held2 {
			if held[k] == nil {
				held[k] = &bucket{}
			}
		}
		var total int64
		for k, b := range held {
			if b.inG == 0 && b.outG == 0 && b.usedG == 0 && b.adjG == 0 && !b.sacksKnown && held2[k].grams == 0 {
				continue
			}
			line := OnHandLine{
				GradeID: k.gradeID(), CoffeeForm: k.form, Kg: money.Grams(b.onHandG()).String(),
				InKg: money.Grams(b.inG).String(), OutKg: money.Grams(b.outG).String(), UsedKg: money.Grams(b.usedG).String(), AdjustedKg: signed(b.adjG),
				ReservedKg: money.Grams(held2[k].grams).String(), ReservedSacks: held2[k].sacks,
			}
			line.GradeName = names.name(line.GradeID)
			if b.sacksKnown {
				n := b.sacks
				line.Sacks = &n
			}
			total += b.onHandG()
			res.Lines = append(res.Lines, line)
		}
		sort.Slice(res.Lines, func(i, j int) bool {
			a, b := res.Lines[i], res.Lines[j]
			an, bn := derefStr(a.GradeName), derefStr(b.GradeName)
			if an != bn {
				return an < bn
			}
			return a.CoffeeForm < b.CoffeeForm
		})
		res.TotalKg = money.Grams(total).String()
		return nil
	})
	return res, err
}

func derefStr(s *string) string {
	if s == nil {
		return "￿" // not by grade: last
	}
	return *s
}

// signed formats grams with an explicit minus sign for a negative amount.
func signed(g int64) string {
	if g < 0 {
		return "-" + money.Grams(-g).String()
	}
	return money.Grams(g).String()
}

// --- Movements ---------------------------------------------------------------

type Movement struct {
	ID           uuid.UUID  `json:"id"`
	At           time.Time  `json:"at"`
	Kind         string     `json:"kind"`   // in, out, adjust, convert
	Source       string     `json:"source"` // load, manual, grading, cherry_used, send_out, sale, count
	GradeID      *uuid.UUID `json:"grade_id"`
	GradeName    *string    `json:"grade_name"`
	CoffeeForm   string     `json:"coffee_form"`
	Kg           string     `json:"kg"` // signed: negative when it went out
	Sacks        int        `json:"sacks"`
	Counterparty *string    `json:"counterparty"` // the site a load came from, or where an out went
	Reference    *string    `json:"reference"`
	Note         *string    `json:"note"`
	By           *string    `json:"by"`
	DocumentID   *uuid.UUID `json:"document_id"`
	// PricePerKg and Currency are set on a sale.
	PricePerKg *string `json:"price_per_kg"`
	Currency   *string `json:"currency"`
	// Who carried it out, on coffee that went out. A registered transporter has a TransporterID;
	// somebody typed in has only the name, and perhaps a phone and a plate.
	TransporterID *uuid.UUID `json:"transporter_id"`
	CarrierName   *string    `json:"carrier_name"`
	CarrierPhone  *string    `json:"carrier_phone"`
	CarrierPlate  *string    `json:"carrier_plate"`
}

// sourceOf says what a ledger row was. A conversion row with sacks is dried coffee weighed into
// its category (the grading); one without is the cherry it used up.
func sourceOf(kind string, purpose *string, fromCount bool, sacks int, form string, goingOut bool) string {
	switch {
	case fromCount:
		return "count"
	case kind == "out" && purpose != nil && *purpose == "sale":
		return "sale"
	case kind == "out":
		return "send_out"
	case kind == "convert" && form == "dry_parchment" && goingOut:
		return "milled" // parchment put through the dry mill
	case kind == "convert" && sacks == 0:
		return "cherry_used"
	case kind == "convert":
		return "grading"
	default:
		return "manual"
	}
}

// Movements lists what came in (loads and by hand), went out and was adjusted
// between two dates, newest first.
func (s *Service) Movements(ctx context.Context, p *authz.Principal, facility uuid.UUID, from, to time.Time, kind string) ([]Movement, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return nil, err
	}
	out := []Movement{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		seePrice := canSeePrice(p, facility)
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		// The ledger.
		rows, err := tx.Query(ctx,
			`SELECT m.id, m.moved_at, m.kind, m.grade_id, m.coffee_form, m.kg_delta::text, m.sacks_delta,
			        COALESCE(df.name, m.destination_other), m.reference, m.note, u.full_name, m.document_id, m.count_id IS NOT NULL,
			        m.purpose, m.unit_price::text, m.currency,
			        m.transporter_id, m.carrier_name, m.carrier_phone, m.carrier_plate
			   FROM stock_movements m
			   LEFT JOIN facilities df ON df.id = m.destination_facility_id
			   LEFT JOIN users u ON u.id = m.moved_by
			  WHERE m.organization_id = $1 AND m.facility_id = $2 AND m.moved_at >= $3 AND m.moved_at < $4
			  ORDER BY m.moved_at DESC LIMIT 1000`, p.OrgID, facility, from, to)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m Movement
			var fromCount bool
			var purpose *string
			if err := rows.Scan(&m.ID, &m.At, &m.Kind, &m.GradeID, &m.CoffeeForm, &m.Kg, &m.Sacks, &m.Counterparty, &m.Reference, &m.Note, &m.By, &m.DocumentID, &fromCount,
				&purpose, &m.PricePerKg, &m.Currency, &m.TransporterID, &m.CarrierName, &m.CarrierPhone, &m.CarrierPlate); err != nil {
				rows.Close()
				return err
			}
			m.Source = sourceOf(m.Kind, purpose, fromCount, m.Sacks, m.CoffeeForm, strings.HasPrefix(m.Kg, "-"))
			m.GradeName = names.name(m.GradeID)
			if !seePrice {
				m.PricePerKg, m.Currency = nil, nil
			}
			out = append(out, m)
		}
		rows.Close()
		// The loads weighed in: each grade, then what was weighed only as a total.
		for _, q := range []string{
			`SELECT d.id, d.received_at, l.grade_id, d.coffee_form, l.received_kg::text, f.name, d.slip_number
			   FROM dispatches d
			   JOIN dispatch_lines l ON l.dispatch_id = d.id AND l.received_kg > 0
			   JOIN facilities f ON f.id = d.from_facility_id
			  WHERE d.organization_id = $1 AND d.to_facility_id = $2 AND d.status = 'received'
			    AND d.received_at >= $3 AND d.received_at < $4
			  ORDER BY d.received_at DESC LIMIT 1000`,
			`SELECT d.id, d.received_at, NULL::uuid, d.coffee_form, (d.received_kg - COALESCE(x.s, 0))::text, f.name, d.slip_number
			   FROM dispatches d
			   JOIN facilities f ON f.id = d.from_facility_id
			   LEFT JOIN LATERAL (SELECT sum(received_kg) AS s FROM dispatch_lines WHERE dispatch_id = d.id) x ON true
			  WHERE d.organization_id = $1 AND d.to_facility_id = $2 AND d.status = 'received'
			    AND d.received_at >= $3 AND d.received_at < $4 AND d.received_kg - COALESCE(x.s, 0) > 0.0005
			  ORDER BY d.received_at DESC LIMIT 1000`,
		} {
			lrows, err := tx.Query(ctx, q, p.OrgID, facility, from, to)
			if err != nil {
				return err
			}
			for lrows.Next() {
				m := Movement{Kind: "in", Source: "load"}
				var slip, site string
				if err := lrows.Scan(&m.ID, &m.At, &m.GradeID, &m.CoffeeForm, &m.Kg, &site, &slip); err != nil {
					lrows.Close()
					return err
				}
				m.Counterparty, m.Reference = &site, &slip
				m.GradeName = names.name(m.GradeID)
				out = append(out, m)
			}
			lrows.Close()
		}
		return nil
	})
	if kind != "" {
		filtered := out[:0]
		for _, m := range out {
			if m.Kind == kind {
				filtered = append(filtered, m)
			}
		}
		out = filtered
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, err
}

// --- In and out ---------------------------------------------------------------

type LineInput struct {
	GradeID    *uuid.UUID `json:"grade_id"`
	CoffeeForm string     `json:"coffee_form" binding:"required,oneof=cherry wet_parchment dry_parchment green"`
	Kg         string     `json:"kg" binding:"required"`
	Sacks      int        `json:"sacks" binding:"gte=0,lte=100000"`
	// PricePerKg is what a kilo sold for; required on a sale, not allowed otherwise.
	PricePerKg string `json:"price_per_kg"`
}

type parsedLine struct {
	k     key
	grams int64
	sacks int
	price money.Cents // per kg, on a sale
}

// parseLines reads the typed lines. For a sale every line needs a price per kg; otherwise none may have one.
func parseLines(lines []LineInput, positive, sale bool) ([]parsedLine, error) {
	if len(lines) == 0 || len(lines) > 20 {
		return nil, httpx.FieldErr("lines", "needs between 1 and 20 lines.")
	}
	seen := map[key]bool{}
	out := make([]parsedLine, 0, len(lines))
	for i, l := range lines {
		field := fmt.Sprintf("lines[%d].kg", i)
		g, err := money.ParseWeight(l.Kg)
		if err != nil {
			return nil, httpx.FieldErr(field, err.Error())
		}
		if positive && g <= 0 {
			return nil, httpx.FieldErr(field, "must be more than zero.")
		}
		k := keyOf(l.GradeID, l.CoffeeForm)
		if seen[k] {
			return nil, httpx.FieldErr(fmt.Sprintf("lines[%d]", i), "this grade and coffee type is given twice.")
		}
		seen[k] = true
		pl := parsedLine{k: k, grams: int64(g), sacks: l.Sacks}
		priceField := fmt.Sprintf("lines[%d].price_per_kg", i)
		switch {
		case sale:
			price, err := money.ParseAmount(l.PricePerKg)
			if err != nil {
				return nil, httpx.FieldErr(priceField, "give the price per kg this sold for: "+err.Error())
			}
			if price <= 0 {
				return nil, httpx.FieldErr(priceField, "must be more than zero.")
			}
			pl.price = price
		case strings.TrimSpace(l.PricePerKg) != "":
			return nil, httpx.FieldErr(priceField, "prices are not given when coffee goes out: a sales manager sets them afterwards.")
		}
		out = append(out, pl)
	}
	return out, nil
}

type MoveResult struct {
	DocumentID uuid.UUID  `json:"document_id"`
	Movements  []Movement `json:"movements"`
}

// documentMovements reads back a document's lines, for a repeat of a request.
func documentMovements(ctx context.Context, tx pgx.Tx, orgID, doc uuid.UUID, names gradeNames) ([]Movement, error) {
	rows, err := tx.Query(ctx,
		`SELECT m.id, m.moved_at, m.kind, m.grade_id, m.coffee_form, m.kg_delta::text, m.sacks_delta,
		        COALESCE(df.name, m.destination_other), m.reference, m.note, u.full_name, m.purpose, m.unit_price::text, m.currency,
		        m.transporter_id, m.carrier_name, m.carrier_phone, m.carrier_plate
		   FROM stock_movements m LEFT JOIN facilities df ON df.id = m.destination_facility_id LEFT JOIN users u ON u.id = m.moved_by
		  WHERE m.organization_id = $1 AND m.document_id = $2 ORDER BY m.line_no`, orgID, doc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Movement{}
	for rows.Next() {
		m := Movement{DocumentID: &doc}
		var purpose *string
		if err := rows.Scan(&m.ID, &m.At, &m.Kind, &m.GradeID, &m.CoffeeForm, &m.Kg, &m.Sacks, &m.Counterparty, &m.Reference, &m.Note, &m.By,
			&purpose, &m.PricePerKg, &m.Currency, &m.TransporterID, &m.CarrierName, &m.CarrierPhone, &m.CarrierPlate); err != nil {
			return nil, err
		}
		m.Source = sourceOf(m.Kind, purpose, false, m.Sacks, m.CoffeeForm, strings.HasPrefix(m.Kg, "-"))
		m.GradeName = names.name(m.GradeID)
		out = append(out, m)
	}
	return out, rows.Err()
}

type InInput struct {
	ID         uuid.UUID   `json:"id" binding:"required"`
	FacilityID uuid.UUID   `json:"facility_id" binding:"required"`
	Reference  string      `json:"reference" binding:"omitempty,max=60"`
	Note       string      `json:"note" binding:"required,max=300"`
	Lines      []LineInput `json:"lines" binding:"required,dive"`
}

// In takes coffee into the station by hand: coffee that did not come on a load.
// The note says where from, so the books can be explained.
func (s *Service) In(ctx context.Context, p *authz.Principal, in InInput, m Meta) (MoveResult, error) {
	if err := need(p, "stock.move", in.FacilityID); err != nil {
		return MoveResult{}, err
	}
	if strings.TrimSpace(in.Note) == "" {
		return MoveResult{}, httpx.FieldErr("note", "say where the coffee came from.")
	}
	lines, err := parseLines(in.Lines, true, false)
	if err != nil {
		return MoveResult{}, err
	}
	return s.record(ctx, p, in.FacilityID, in.ID, docOpts{kind: "in", reference: in.Reference, note: in.Note}, lines, m)
}

type OutInput struct {
	ID         uuid.UUID `json:"id" binding:"required"`
	FacilityID uuid.UUID `json:"facility_id" binding:"required"`
	// Purpose is transfer (to one of the cooperative's own places, or somewhere named) or a
	// sale (to a buyer, at a price per kg on each line). It defaults to transfer.
	Purpose string `json:"purpose" binding:"omitempty,oneof=transfer sale"`
	// A transfer goes to a site of the cooperative, or to somewhere else, named.
	DestinationFacilityID *uuid.UUID `json:"destination_facility_id"`
	DestinationOther      string     `json:"destination_other" binding:"omitempty,max=120"`
	// A sale goes to a buyer.
	Buyer string `json:"buyer" binding:"omitempty,max=120"`
	// BuyerContact is how to reach the buyer (a phone or an email); kept so the buyer can be chosen
	// again with it. Optional, and only for a sale.
	BuyerContact string `json:"buyer_contact" binding:"omitempty,max=120"`
	Reference    string `json:"reference" binding:"omitempty,max=60"`
	Note         string `json:"note" binding:"omitempty,max=300"`
	// Who carries it out: a registered transporter (TransporterID), or somebody typed in who has
	// no account here (CarrierName, and perhaps a phone and a plate), not both. Optional.
	TransporterID *uuid.UUID  `json:"transporter_id"`
	CarrierName   string      `json:"carrier_name" binding:"omitempty,max=120"`
	CarrierPhone  string      `json:"carrier_phone" binding:"omitempty,max=30"`
	CarrierPlate  string      `json:"carrier_plate" binding:"omitempty,max=30"`
	Lines         []LineInput `json:"lines" binding:"required,dive"`
}

// Out asks to send coffee out of the station, as a transfer or a sale. It waits for somebody who holds
// the stock approver role to approve it; meanwhile its kilos are reserved. It cannot ask for more than is
// there and not already reserved.
func (s *Service) Out(ctx context.Context, p *authz.Principal, in OutInput, m Meta) (OutRequest, error) {
	if err := need(p, "stock.move", in.FacilityID); err != nil {
		return OutRequest{}, err
	}
	sale := in.Purpose == "sale"
	opts := docOpts{kind: "out", purpose: "transfer", reference: in.Reference, note: in.Note}
	if sale {
		buyer := strings.TrimSpace(in.Buyer)
		if buyer == "" {
			return OutRequest{}, httpx.FieldErr("buyer", "name who it is sold to.")
		}
		if in.DestinationFacilityID != nil || strings.TrimSpace(in.DestinationOther) != "" {
			return OutRequest{}, httpx.FieldErr("destination_facility_id", "a sale goes to a buyer, not to a site: use transfer for that.")
		}
		opts.purpose, opts.other, opts.buyerContact = "sale", buyer, strings.TrimSpace(in.BuyerContact)
	} else {
		other := strings.TrimSpace(in.DestinationOther)
		if (in.DestinationFacilityID == nil) == (other == "") {
			return OutRequest{}, httpx.FieldErr("destination_facility_id", "choose where it goes: one of your sites, or name somewhere else.")
		}
		if strings.TrimSpace(in.Buyer) != "" || strings.TrimSpace(in.BuyerContact) != "" {
			return OutRequest{}, httpx.FieldErr("buyer", "a buyer is only for a sale.")
		}
		opts.dest, opts.other = in.DestinationFacilityID, other
	}
	typed := strings.TrimSpace(in.CarrierName) != "" || strings.TrimSpace(in.CarrierPhone) != "" || strings.TrimSpace(in.CarrierPlate) != ""
	if in.TransporterID != nil && typed {
		return OutRequest{}, httpx.FieldErr("transporter_id", "choose a registered transporter, or type who carries it, not both.")
	}
	if in.TransporterID == nil && typed && strings.TrimSpace(in.CarrierName) == "" {
		return OutRequest{}, httpx.FieldErr("carrier_name", "name who carries it when you give their phone or plate.")
	}
	opts.carrierID = in.TransporterID
	opts.carrierName, opts.carrierPhone, opts.carrierPlate = strings.TrimSpace(in.CarrierName), strings.TrimSpace(in.CarrierPhone), strings.TrimSpace(in.CarrierPlate)
	lines, err := parseLines(in.Lines, true, false)
	if err != nil {
		return OutRequest{}, err
	}
	return s.request(ctx, p, in.FacilityID, in.ID, opts, lines, m)
}

// docOpts is what a document of in or out movements shares across its lines.
type docOpts struct {
	kind    string // in, out
	purpose string // transfer or sale, for an out
	dest    *uuid.UUID
	other   string // a named place, or the buyer of a sale
	// buyerContact is how to reach the buyer of a sale.
	buyerContact string
	reference    string
	note         string
	// The carrier of an out: a registered transporter, or typed in. The name, phone and plate
	// are kept as they were that day.
	carrierID    *uuid.UUID
	carrierName  string
	carrierPhone string
	carrierPlate string
}

// checkTargets checks where an out goes (a site of the cooperative) and who carries it, and fills in
// a registered carrier's name, phone and plate as they are today.
func checkTargets(ctx context.Context, tx pgx.Tx, orgID, facility uuid.UUID, o *docOpts) error {
	if o.dest != nil {
		var kindOf, status string
		err := tx.QueryRow(ctx, `SELECT type, status FROM facilities WHERE id = $1 AND organization_id = $2`, *o.dest, orgID).Scan(&kindOf, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.FieldErr("destination_facility_id", "No such site.")
		}
		if err != nil {
			return err
		}
		if *o.dest == facility || kindOf != "dry_mill" || status != "active" {
			return httpx.FieldErr("destination_facility_id", "choose an active dry mill.")
		}
	}
	if o.carrierID != nil {
		// A registered transporter: their name, phone and plate as they are today.
		var name string
		var phone, plate *string
		var status string
		err := tx.QueryRow(ctx, `SELECT name, phone, plate_number, status FROM transporters WHERE id = $1 AND organization_id = $2`, *o.carrierID, orgID).Scan(&name, &phone, &plate, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.FieldErr("transporter_id", "No such transporter.")
		}
		if err != nil {
			return err
		}
		if status != "active" {
			return httpx.FieldErr("transporter_id", "This transporter is no longer active.")
		}
		o.carrierName, o.carrierPhone, o.carrierPlate = name, "", ""
		if phone != nil {
			o.carrierPhone = *phone
		}
		if plate != nil {
			o.carrierPlate = *plate
		}
	}
	return nil
}

// insertMovements writes a document of in or out movements to the ledger.
func insertMovements(ctx context.Context, tx pgx.Tx, orgID, facility, doc uuid.UUID, o docOpts, lines []parsedLine, movedBy uuid.UUID) error {
	currency := ""
	if o.purpose == "sale" {
		if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, orgID).Scan(&currency); err != nil {
			return err
		}
	}
	for i, l := range lines {
		delta, sacks := l.grams, l.sacks
		if o.kind == "out" {
			delta, sacks = -delta, -sacks
		}
		var price any // a sale leaves without one: a sales manager sets it afterwards
		if o.purpose == "sale" && l.price > 0 {
			price = int64(l.price)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO stock_movements (id, organization_id, facility_id, document_id, line_no, kind, grade_id, coffee_form,
			                              kg_delta, sacks_delta, destination_facility_id, destination_other, reference, note, moved_by,
			                              purpose, unit_price, currency, transporter_id, carrier_name, carrier_phone, carrier_plate)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, ($9::numeric / 1000), $10, $11, $12, $13, $14, $15, $16, ($17::numeric / 100), $18, $19, $20, $21, $22)`,
			ids.New(), orgID, facility, doc, i+1, o.kind, l.k.gradeID(), l.k.form, delta, sacks,
			o.dest, db.NullString(o.other), db.NullString(strings.TrimSpace(o.reference)), db.NullString(strings.TrimSpace(o.note)), movedBy,
			db.NullString(o.purpose), price, db.NullString(currency), o.carrierID, db.NullString(o.carrierName), db.NullString(o.carrierPhone), db.NullString(o.carrierPlate)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) record(ctx context.Context, p *authz.Principal, facility, doc uuid.UUID, o docOpts, lines []parsedLine, m Meta) (MoveResult, error) {
	res := MoveResult{DocumentID: doc}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := lockStation(ctx, tx, p.OrgID, facility); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		// The same request again returns what it did the first time.
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_movements WHERE document_id = $1 AND organization_id = $2)`, doc, p.OrgID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			res.Movements, err = documentMovements(ctx, tx, p.OrgID, doc, names)
			return err
		}
		if err := checkTargets(ctx, tx, p.OrgID, facility, &o); err != nil {
			return err
		}
		held, err := onHand(ctx, tx, p.OrgID, facility)
		if err != nil {
			return err
		}
		for i, l := range lines {
			if err := gradeExists(ctx, tx, p.OrgID, l.k, fmt.Sprintf("lines[%d].grade_id", i)); err != nil {
				return err
			}
			if o.kind == "out" {
				if err := enoughFor(held[l.k], l.grams, l.sacks); err != nil {
					return err
				}
			}
		}
		if err := insertMovements(ctx, tx, p.OrgID, facility, doc, o, lines, p.UserID); err != nil {
			return err
		}
		action := "stock." + o.kind
		if o.purpose == "sale" {
			action = "stock.sale"
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action, EntityType: "facility", EntityID: facility,
			RequestID: m.RequestID, Data: map[string]any{"document_id": doc, "lines": len(lines), "destination": o.other, "destination_facility_id": o.dest}}); err != nil {
			return err
		}
		res.Movements, err = documentMovements(ctx, tx, p.OrgID, doc, names)
		return err
	})
	return res, err
}

func gradeExists(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, k key, field string) error {
	if k.grade == uuid.Nil {
		return nil
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coffee_grades WHERE id = $1 AND organization_id = $2)`, k.grade, orgID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.FieldErr(field, "No such grade.")
	}
	return nil
}

// enoughFor refuses to send out more than is held, in kilos, and in sacks once the sacks are known.
func enoughFor(b *bucket, grams int64, sacks int) error {
	have := int64(0)
	if b != nil {
		have = b.onHandG()
	}
	if b == nil || grams > have {
		return httpx.Conflict("not_enough_stock", fmt.Sprintf("Only %s kg is held, so %s kg cannot be used.", money.Grams(have), money.Grams(grams)))
	}
	if b.sacksKnown && sacks > b.sacks {
		return httpx.Conflict("not_enough_sacks", fmt.Sprintf("Only %d sacks are held, so %d cannot be used.", b.sacks, sacks))
	}
	return nil
}

// --- Bagging -------------------------------------------------------------------

type BagLine struct {
	GradeID *uuid.UUID `json:"grade_id"`
	// Kg and Sacks are the dried coffee put in sacks: how many sacks, and the kilos in them.
	Kg    string `json:"kg" binding:"required"`
	Sacks int    `json:"sacks" binding:"gte=1,lte=100000"`
	// CherryKg is how much cherry of this grade it came from, when the storekeeper knows:
	// it is taken off the cherry stock, and the yield can then be seen. Optional.
	CherryKg string `json:"cherry_kg"`
}

type BagInput struct {
	ID         uuid.UUID `json:"id" binding:"required"`
	FacilityID uuid.UUID `json:"facility_id" binding:"required"`
	Note       string    `json:"note" binding:"omitempty,max=300"`
	Lines      []BagLine `json:"lines" binding:"required,dive"`
}

// Bag records dried coffee put in sacks. The coffee is pulped by machine and dried on
// beds; this is when it enters the stock, by sacks and the kilos in them. When the cherry
// it came from is given, that leaves the cherry stock, so the books do not keep cherry
// that has been processed.
func (s *Service) Bag(ctx context.Context, p *authz.Principal, in BagInput, m Meta) (MoveResult, error) {
	if err := need(p, "stock.move", in.FacilityID); err != nil {
		return MoveResult{}, err
	}
	if len(in.Lines) == 0 || len(in.Lines) > 20 {
		return MoveResult{}, httpx.FieldErr("lines", "needs between 1 and 20 lines.")
	}
	type bagged struct {
		k      key
		grams  int64
		sacks  int
		cherry int64
	}
	todo := make([]bagged, 0, len(in.Lines))
	seen := map[key]bool{}
	for i, l := range in.Lines {
		g, err := money.ParseWeight(l.Kg)
		if err != nil {
			return MoveResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d].kg", i), err.Error())
		}
		if g <= 0 {
			return MoveResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d].kg", i), "must be more than zero.")
		}
		k := keyOf(l.GradeID, "dry_parchment")
		if seen[k] {
			return MoveResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d]", i), "this category is given twice.")
		}
		seen[k] = true
		b := bagged{k: k, grams: int64(g), sacks: l.Sacks}
		if strings.TrimSpace(l.CherryKg) != "" {
			c, err := money.ParseWeight(l.CherryKg)
			if err != nil {
				return MoveResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d].cherry_kg", i), err.Error())
			}
			if c <= 0 {
				return MoveResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d].cherry_kg", i), "must be more than zero, or left empty.")
			}
			b.cherry = int64(c)
		}
		todo = append(todo, b)
	}
	res := MoveResult{DocumentID: in.ID}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := lockStation(ctx, tx, p.OrgID, in.FacilityID); err != nil {
			return err
		}
		var atMill bool
		if err := tx.QueryRow(ctx, `SELECT type = 'dry_mill' FROM facilities WHERE id = $1`, in.FacilityID).Scan(&atMill); err != nil {
			return err
		}
		if atMill {
			return httpx.FieldErr("facility_id", "Dried coffee is bagged at a washing station.")
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_movements WHERE document_id = $1 AND organization_id = $2)`, in.ID, p.OrgID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			res.Movements, err = documentMovements(ctx, tx, p.OrgID, in.ID, names)
			return err
		}
		held, err := onHand(ctx, tx, p.OrgID, in.FacilityID)
		if err != nil {
			return err
		}
		line := 0
		put := func(k key, delta int64, sacks int) error {
			line++
			_, err := tx.Exec(ctx,
				`INSERT INTO stock_movements (id, organization_id, facility_id, document_id, line_no, kind, grade_id, coffee_form,
				                              kg_delta, sacks_delta, note, moved_by)
				 VALUES ($1, $2, $3, $4, $5, 'convert', $6, $7, ($8::numeric / 1000), $9, $10, $11)`,
				ids.New(), p.OrgID, in.FacilityID, in.ID, line, k.gradeID(), k.form, delta, sacks, db.NullString(strings.TrimSpace(in.Note)), p.UserID)
			return err
		}
		for i, b := range todo {
			if err := gradeExists(ctx, tx, p.OrgID, b.k, fmt.Sprintf("lines[%d].grade_id", i)); err != nil {
				return err
			}
			if b.cherry > 0 {
				cherry := key{grade: b.k.grade, form: "cherry"}
				if err := enoughFor(held[cherry], b.cherry, 0); err != nil {
					return err
				}
				if err := put(cherry, -b.cherry, 0); err != nil {
					return err
				}
				held[cherry].usedG += b.cherry // what the next line of this bagging sees
			}
			if err := put(b.k, b.grams, b.sacks); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.bag", EntityType: "facility", EntityID: in.FacilityID,
			RequestID: m.RequestID, Data: map[string]any{"document_id": in.ID, "lines": len(todo)}}); err != nil {
			return err
		}
		res.Movements, err = documentMovements(ctx, tx, p.OrgID, in.ID, names)
		return err
	})
	return res, err
}

// --- Sales ---------------------------------------------------------------------

type SaleLine struct {
	ID         uuid.UUID  `json:"id"`
	At         time.Time  `json:"at"`
	Buyer      string     `json:"buyer"`
	GradeID    *uuid.UUID `json:"grade_id"`
	GradeName  *string    `json:"grade_name"`
	CoffeeForm string     `json:"coffee_form"`
	Kg         string     `json:"kg"` // positive: what was sold
	Sacks      int        `json:"sacks"`
	PricePerKg string     `json:"price_per_kg"`
	Amount     string     `json:"amount"` // kg x price per kg
	Reference  *string    `json:"reference"`
	By         *string    `json:"by"`
	// Who carried it out.
	CarrierName  *string `json:"carrier_name"`
	CarrierPhone *string `json:"carrier_phone"`
	CarrierPlate *string `json:"carrier_plate"`
}

type SaleByGrade struct {
	GradeID    *uuid.UUID `json:"grade_id"`
	GradeName  *string    `json:"grade_name"`
	CoffeeForm string     `json:"coffee_form"`
	Kg         string     `json:"kg"`
	Amount     string     `json:"amount"`
	// AvgPricePerKg is the amount over the kilos: what a kilo of this grade sold for on average.
	AvgPricePerKg string `json:"avg_price_per_kg"`
}

type Sales struct {
	FacilityID uuid.UUID     `json:"facility_id"`
	Currency   string        `json:"currency"`
	Items      []SaleLine    `json:"items"`
	TotalKg    string        `json:"total_kg"`
	TotalSacks int           `json:"total_sacks"`
	Amount     string        `json:"amount"`
	AvgPerKg   *string       `json:"avg_price_per_kg"`
	ByGrade    []SaleByGrade `json:"by_grade"`
	// UnpricedKg is what was sold but has no price yet: a sales manager sets it. It is not in the figures above.
	UnpricedKg    string `json:"unpriced_kg"`
	UnpricedLines int    `json:"unpriced_lines"`
}

// Sales lists what the station sold between two dates, newest first, with what it
// came to and what a kilo sold for on average, overall and by grade.
func (s *Service) Sales(ctx context.Context, p *authz.Principal, facility uuid.UUID, from, to time.Time) (Sales, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return Sales{}, err
	}
	if !canSeePrice(p, facility) {
		return Sales{}, httpx.Forbidden("permission_denied", "You do not have permission to see selling prices.")
	}
	out := Sales{FacilityID: facility, Items: []SaleLine{}, ByGrade: []SaleByGrade{}, UnpricedKg: "0.000"}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&out.Currency); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT m.id, m.moved_at, m.destination_other, m.grade_id, m.coffee_form, round(-m.kg_delta * 1000)::bigint, -m.sacks_delta,
			        round(m.unit_price * 100)::bigint, m.reference, u.full_name, m.carrier_name, m.carrier_phone, m.carrier_plate
			   FROM stock_movements m LEFT JOIN users u ON u.id = m.moved_by
			  WHERE m.organization_id = $1 AND m.facility_id = $2 AND m.purpose = 'sale' AND m.unit_price IS NOT NULL AND m.moved_at >= $3 AND m.moved_at < $4
			  ORDER BY m.moved_at DESC, m.line_no LIMIT 2000`, p.OrgID, facility, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		type acc struct{ grams, cents int64 }
		perGrade := map[key]*acc{}
		var totalG, totalCents int64
		for rows.Next() {
			var l SaleLine
			var grams, price int64
			if err := rows.Scan(&l.ID, &l.At, &l.Buyer, &l.GradeID, &l.CoffeeForm, &grams, &l.Sacks, &price, &l.Reference, &l.By, &l.CarrierName, &l.CarrierPhone, &l.CarrierPlate); err != nil {
				return err
			}
			amount := int64(money.PerKg(money.Cents(price), money.Grams(grams), out.Currency))
			l.Kg, l.PricePerKg, l.Amount = money.Grams(grams).String(), money.Cents(price).String(), money.Cents(amount).String()
			l.GradeName = names.name(l.GradeID)
			out.Items = append(out.Items, l)
			a := perGrade[keyOf(l.GradeID, l.CoffeeForm)]
			if a == nil {
				a = &acc{}
				perGrade[keyOf(l.GradeID, l.CoffeeForm)] = a
			}
			a.grams, a.cents = a.grams+grams, a.cents+amount
			totalG, totalCents = totalG+grams, totalCents+amount
			out.TotalSacks += l.Sacks
		}
		if err := rows.Err(); err != nil {
			return err
		}
		avg := func(cents, grams int64) string {
			// What a kilo sold for: the amount over the kilos, to the cent.
			return money.Cents((cents*1000 + grams/2) / grams).String()
		}
		var unG int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(round(sum(-kg_delta) * 1000), 0)::bigint, count(*)::int FROM stock_movements
			  WHERE organization_id = $1 AND facility_id = $2 AND purpose = 'sale' AND unit_price IS NULL AND moved_at >= $3 AND moved_at < $4`,
			p.OrgID, facility, from, to).Scan(&unG, &out.UnpricedLines); err != nil {
			return err
		}
		out.UnpricedKg = money.Grams(unG).String()
		out.TotalKg, out.Amount = money.Grams(totalG).String(), money.Cents(totalCents).String()
		if totalG > 0 {
			v := avg(totalCents, totalG)
			out.AvgPerKg = &v
		}
		for k, a := range perGrade {
			g := SaleByGrade{GradeID: k.gradeID(), CoffeeForm: k.form, Kg: money.Grams(a.grams).String(), Amount: money.Cents(a.cents).String(), AvgPricePerKg: avg(a.cents, a.grams)}
			g.GradeName = names.name(g.GradeID)
			out.ByGrade = append(out.ByGrade, g)
		}
		sort.Slice(out.ByGrade, func(i, j int) bool {
			a, b := out.ByGrade[i], out.ByGrade[j]
			if an, bn := derefStr(a.GradeName), derefStr(b.GradeName); an != bn {
				return an < bn
			}
			return a.CoffeeForm < b.CoffeeForm
		})
		return nil
	})
	return out, err
}

// --- Counts --------------------------------------------------------------------

type CountLineInput struct {
	GradeID      *uuid.UUID `json:"grade_id"`
	CoffeeForm   string     `json:"coffee_form" binding:"required,oneof=cherry wet_parchment dry_parchment green"`
	CountedKg    string     `json:"counted_kg" binding:"required"`
	CountedSacks int        `json:"counted_sacks" binding:"gte=0,lte=100000"`
}

type CountInput struct {
	ID         uuid.UUID        `json:"id" binding:"required"`
	FacilityID uuid.UUID        `json:"facility_id" binding:"required"`
	Note       string           `json:"note" binding:"omitempty,max=300"`
	Lines      []CountLineInput `json:"lines" binding:"required,dive"`
}

type CountLine struct {
	ID           uuid.UUID  `json:"id"`
	DocumentID   uuid.UUID  `json:"document_id"`
	FacilityID   uuid.UUID  `json:"facility_id"`
	GradeID      *uuid.UUID `json:"grade_id"`
	GradeName    *string    `json:"grade_name"`
	CoffeeForm   string     `json:"coffee_form"`
	CountedKg    string     `json:"counted_kg"`
	CountedSacks int        `json:"counted_sacks"`
	BookKg       string     `json:"book_kg"`
	BookSacks    int        `json:"book_sacks"`
	DiffKg       string     `json:"diff_kg"`
	DiffSacks    int        `json:"diff_sacks"`
	AllowedKg    string     `json:"allowed_kg"`
	Status       string     `json:"status"` // accepted, pending, rejected
	Note         *string    `json:"note"`
	CountedBy    *string    `json:"counted_by"`
	CountedAt    time.Time  `json:"counted_at"`
	DecidedBy    *string    `json:"decided_by"`
	DecidedAt    *time.Time `json:"decided_at"`
	Reason       *string    `json:"decision_reason"`
}

const countColumns = `c.id, c.document_id, c.facility_id, c.grade_id, c.coffee_form, c.counted_kg::text, c.counted_sacks, c.book_kg::text, c.book_sacks,
	c.diff_kg::text, c.diff_sacks, c.allowed_kg::text, c.status, c.note, cu.full_name, c.counted_at, du.full_name, c.decided_at, c.decision_reason`

func scanCount(row pgx.Row, names gradeNames) (CountLine, error) {
	var c CountLine
	err := row.Scan(&c.ID, &c.DocumentID, &c.FacilityID, &c.GradeID, &c.CoffeeForm, &c.CountedKg, &c.CountedSacks, &c.BookKg, &c.BookSacks,
		&c.DiffKg, &c.DiffSacks, &c.AllowedKg, &c.Status, &c.Note, &c.CountedBy, &c.CountedAt, &c.DecidedBy, &c.DecidedAt, &c.Reason)
	c.GradeName = names.name(c.GradeID)
	return c, err
}

const countFrom = ` FROM stock_counts c LEFT JOIN users cu ON cu.id = c.counted_by LEFT JOIN users du ON du.id = c.decided_by `

type CountResult struct {
	DocumentID uuid.UUID   `json:"document_id"`
	Lines      []CountLine `json:"lines"`
	// Pending is how many lines wait for somebody to approve them.
	Pending int `json:"pending"`
}

func documentCounts(ctx context.Context, tx pgx.Tx, orgID, doc uuid.UUID, names gradeNames) (CountResult, error) {
	res := CountResult{DocumentID: doc, Lines: []CountLine{}}
	rows, err := tx.Query(ctx, `SELECT `+countColumns+countFrom+` WHERE c.organization_id = $1 AND c.document_id = $2 ORDER BY c.counted_at, c.id`, orgID, doc)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		c, err := scanCount(rows, names)
		if err != nil {
			return res, err
		}
		if c.Status == "pending" {
			res.Pending++
		}
		res.Lines = append(res.Lines, c)
	}
	return res, rows.Err()
}

// adjust puts a count's difference into the books.
func adjust(ctx context.Context, tx pgx.Tx, orgID, actor uuid.UUID, c CountLine, diffG int64) error {
	var next int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(line_no), 0) + 1 FROM stock_movements WHERE document_id = $1`, c.DocumentID).Scan(&next); err != nil {
		return err
	}
	// Made by the person who counted, with the count's own note.
	var by uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT counted_by FROM stock_counts WHERE id = $1`, c.ID).Scan(&by); err != nil {
		return err
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO stock_movements (id, organization_id, facility_id, document_id, line_no, kind, grade_id, coffee_form,
		                              kg_delta, sacks_delta, note, count_id, moved_by)
		 VALUES ($1, $2, $3, $4, $5, 'adjust', $6, $7, ($8::numeric / 1000), $9, $10, $11, $12)`,
		ids.New(), orgID, c.FacilityID, c.DocumentID, next, c.GradeID, c.CoffeeForm, diffG, c.DiffSacks, "Count", c.ID, by)
	return err
}

// Count records what the storekeeper counted, line by line. Each line is compared
// with the books at that moment: within the administrator's limit the difference
// is accepted and put into the books; beyond it, the line waits for approval.
func (s *Service) Count(ctx context.Context, p *authz.Principal, in CountInput, m Meta) (CountResult, error) {
	if err := need(p, "stock.count", in.FacilityID); err != nil {
		return CountResult{}, err
	}
	if len(in.Lines) == 0 || len(in.Lines) > 20 {
		return CountResult{}, httpx.FieldErr("lines", "needs between 1 and 20 lines.")
	}
	type counted struct {
		k     key
		grams int64
		sacks int
	}
	todo := make([]counted, 0, len(in.Lines))
	seen := map[key]bool{}
	for i, l := range in.Lines {
		g, err := money.ParseWeight(l.CountedKg)
		if err != nil {
			return CountResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d].counted_kg", i), err.Error())
		}
		k := keyOf(l.GradeID, l.CoffeeForm)
		if seen[k] {
			return CountResult{}, httpx.FieldErr(fmt.Sprintf("lines[%d]", i), "this grade and coffee type is given twice.")
		}
		seen[k] = true
		todo = append(todo, counted{k, int64(g), l.CountedSacks})
	}
	var res CountResult
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := lockStation(ctx, tx, p.OrgID, in.FacilityID); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_counts WHERE document_id = $1 AND organization_id = $2)`, in.ID, p.OrgID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			res, err = documentCounts(ctx, tx, p.OrgID, in.ID, names)
			return err
		}
		var allowedG int64
		if err := tx.QueryRow(ctx, `SELECT round(stock_free_adjust_kg * 1000)::bigint FROM organizations WHERE id = $1`, p.OrgID).Scan(&allowedG); err != nil {
			return err
		}
		held, err := onHand(ctx, tx, p.OrgID, in.FacilityID)
		if err != nil {
			return err
		}
		for i, c := range todo {
			if c.k.grade != uuid.Nil {
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coffee_grades WHERE id = $1 AND organization_id = $2)`, c.k.grade, p.OrgID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return httpx.FieldErr(fmt.Sprintf("lines[%d].grade_id", i), "No such grade.")
				}
			}
			var bookG int64
			var bookSacks int
			if b := held[c.k]; b != nil {
				bookG, bookSacks = b.onHandG(), b.sacks
			}
			diffG, diffSacks := c.grams-bookG, c.sacks-bookSacks
			status := "accepted"
			if abs(diffG) > allowedG {
				status = "pending"
			}
			id := ids.New()
			if _, err := tx.Exec(ctx,
				`INSERT INTO stock_counts (id, organization_id, facility_id, document_id, grade_id, coffee_form, counted_kg, counted_sacks,
				                           book_kg, book_sacks, diff_kg, diff_sacks, allowed_kg, status, note, counted_by)
				 VALUES ($1, $2, $3, $4, $5, $6, ($7::numeric / 1000), $8, ($9::numeric / 1000), $10, ($11::numeric / 1000), $12, ($13::numeric / 1000), $14, $15, $16)`,
				id, p.OrgID, in.FacilityID, in.ID, c.k.gradeID(), c.k.form, c.grams, c.sacks, bookG, bookSacks, diffG, diffSacks, allowedG, status,
				db.NullString(strings.TrimSpace(in.Note)), p.UserID); err != nil {
				return err
			}
			if status == "accepted" && (diffG != 0 || diffSacks != 0) {
				line := CountLine{ID: id, DocumentID: in.ID, FacilityID: in.FacilityID, GradeID: c.k.gradeID(), CoffeeForm: c.k.form, DiffSacks: diffSacks}
				if err := adjust(ctx, tx, p.OrgID, p.UserID, line, diffG); err != nil {
					return err
				}
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.count", EntityType: "facility", EntityID: in.FacilityID,
			RequestID: m.RequestID, Data: map[string]any{"document_id": in.ID, "lines": len(todo)}}); err != nil {
			return err
		}
		res, err = documentCounts(ctx, tx, p.OrgID, in.ID, names)
		return err
	})
	return res, err
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// Counts lists counts at a station, newest first; status narrows it (pending are the ones to approve).
func (s *Service) Counts(ctx context.Context, p *authz.Principal, facility uuid.UUID, status string, limit int) ([]CountLine, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return nil, err
	}
	out := []CountLine{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+countColumns+countFrom+
			` WHERE c.organization_id = $1 AND c.facility_id = $2 AND ($3 = '' OR c.status = $3) ORDER BY c.counted_at DESC, c.id LIMIT $4`,
			p.OrgID, facility, status, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanCount(rows, names)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

type DecisionInput struct {
	Decision string `json:"decision" binding:"required,oneof=approve reject"`
	Reason   string `json:"reason" binding:"omitempty,max=300"`
}

// Decide approves or rejects a count that waits. Whoever counted cannot decide
// their own count. Approving puts the difference into the books; rejecting
// leaves the books as they were, with the reason kept.
func (s *Service) Decide(ctx context.Context, p *authz.Principal, id uuid.UUID, in DecisionInput, m Meta) (CountLine, error) {
	var out CountLine
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		names, err := loadGradeNames(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		var facility, by uuid.UUID
		var status string
		if err := tx.QueryRow(ctx, `SELECT facility_id, counted_by, status FROM stock_counts WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).
			Scan(&facility, &by, &status); err != nil {
			return err
		}
		if err := need(p, "stock.approve", facility); err != nil {
			return err
		}
		if by == p.UserID {
			return httpx.Forbidden("own_count", "A count must be decided by somebody other than the person who made it.")
		}
		if status != "pending" {
			return httpx.Conflict("not_pending", "This count has already been decided.")
		}
		reason := strings.TrimSpace(in.Reason)
		if in.Decision == "reject" && reason == "" {
			return httpx.FieldErr("reason", "is required to reject a count.")
		}
		next := map[string]string{"approve": "accepted", "reject": "rejected"}[in.Decision]
		if _, err := tx.Exec(ctx,
			`UPDATE stock_counts SET status = $2, decided_by = $3, decided_at = now(), decision_reason = $4 WHERE id = $1`,
			id, next, p.UserID, db.NullString(reason)); err != nil {
			return err
		}
		c, err := scanCount(tx.QueryRow(ctx, `SELECT `+countColumns+countFrom+` WHERE c.id = $1`, id), names)
		if err != nil {
			return err
		}
		if next == "accepted" {
			var diffG int64
			if err := tx.QueryRow(ctx, `SELECT round(diff_kg * 1000)::bigint FROM stock_counts WHERE id = $1`, id).Scan(&diffG); err != nil {
				return err
			}
			if err := adjust(ctx, tx, p.OrgID, p.UserID, c, diffG); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.count." + in.Decision, EntityType: "stock_count", EntityID: id,
			RequestID: m.RequestID, Data: map[string]any{"diff_kg": c.DiffKg, "reason": reason}}); err != nil {
			return err
		}
		out = c
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// --- The administrator's limit -----------------------------------------------

type Tolerance struct {
	FreeKg string `json:"free_kg"`
}

func (s *Service) GetTolerance(ctx context.Context, p *authz.Principal) (Tolerance, error) {
	var t Tolerance
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT stock_free_adjust_kg::text FROM organizations WHERE id = $1`, p.OrgID).Scan(&t.FreeKg)
	})
	return t, err
}

type ToleranceInput struct {
	FreeKg string `json:"free_kg" binding:"required"`
	Reason string `json:"reason" binding:"required,max=300"`
}

// SetTolerance changes how large a count's difference may be and still be accepted
// without approval. It applies to counts made after the change.
func (s *Service) SetTolerance(ctx context.Context, p *authz.Principal, in ToleranceInput, m Meta) (Tolerance, error) {
	g, err := money.ParseWeight(in.FreeKg)
	if err != nil {
		return Tolerance{}, httpx.FieldErr("free_kg", err.Error())
	}
	if strings.TrimSpace(in.Reason) == "" {
		return Tolerance{}, httpx.FieldErr("reason", "is required.")
	}
	var t Tolerance
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var before string
		if err := tx.QueryRow(ctx, `SELECT stock_free_adjust_kg::text FROM organizations WHERE id = $1 FOR UPDATE`, p.OrgID).Scan(&before); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE organizations SET stock_free_adjust_kg = ($2::numeric / 1000) WHERE id = $1 RETURNING stock_free_adjust_kg::text`,
			p.OrgID, int64(g)).Scan(&t.FreeKg); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "stock.tolerance.change", EntityType: "organization", EntityID: p.OrgID,
			RequestID: m.RequestID, Data: map[string]any{"before": before, "after": t.FreeKg, "reason": strings.TrimSpace(in.Reason)}})
	})
	return t, err
}

// --- Who can carry it -----------------------------------------------------------

type Carrier struct {
	// TransporterID is set for a registered transporter; null for somebody typed in earlier.
	TransporterID *uuid.UUID `json:"transporter_id"`
	Name          string     `json:"name"`
	Phone         *string    `json:"phone"`
	Plate         *string    `json:"plate"`
	// Source is registered, or recent for somebody typed in on an earlier stock out.
	Source string `json:"source"`
}

// Carriers lists who can be chosen as the carrier of coffee going out: the transporters registered
// with the cooperative, then people typed in on earlier stock outs at this station (so a buyer's
// driver is chosen, not typed again). Nobody here needs an account.
func (s *Service) Carriers(ctx context.Context, p *authz.Principal, facility uuid.UUID) ([]Carrier, error) {
	if err := need(p, "stock.read", facility); err != nil {
		return nil, err
	}
	out := []Carrier{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := checkStation(ctx, tx, p.OrgID, facility, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT id, name, phone, plate_number FROM transporters WHERE organization_id = $1 AND status = 'active' ORDER BY lower(name) LIMIT 300`, p.OrgID)
		if err != nil {
			return err
		}
		for rows.Next() {
			c := Carrier{Source: "registered"}
			var id uuid.UUID
			if err := rows.Scan(&id, &c.Name, &c.Phone, &c.Plate); err != nil {
				rows.Close()
				return err
			}
			c.TransporterID = &id
			out = append(out, c)
		}
		rows.Close()
		// Typed in before: the latest use of each name, phone and plate. A send-out still waiting for
		// approval counts, so a driver typed once is on the list at the next one, not only after approval
		// (when the movements exist). A rejected one does not.
		rows, err = tx.Query(ctx,
			`SELECT DISTINCT ON (lower(carrier_name), carrier_phone, carrier_plate) carrier_name, carrier_phone, carrier_plate
			   FROM (
			     SELECT carrier_name, carrier_phone, carrier_plate, moved_at AS at
			       FROM stock_movements
			      WHERE organization_id = $1 AND facility_id = $2 AND kind = 'out' AND transporter_id IS NULL AND carrier_name IS NOT NULL
			     UNION ALL
			     SELECT carrier_name, carrier_phone, carrier_plate, requested_at
			       FROM stock_out_requests
			      WHERE organization_id = $1 AND facility_id = $2 AND status <> 'rejected' AND transporter_id IS NULL AND carrier_name IS NOT NULL
			   ) used
			  ORDER BY lower(carrier_name), carrier_phone, carrier_plate, at DESC LIMIT 100`, p.OrgID, facility)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c := Carrier{Source: "recent"}
			if err := rows.Scan(&c.Name, &c.Phone, &c.Plate); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// canSeePrice says whether somebody may see what coffee sold for. A storekeeper may not: they
// record what leaves, and somebody else prices it.
func canSeePrice(p *authz.Principal, facility uuid.UUID) bool {
	return p.Grants.HasAt("stock.price.view", facility) || p.Grants.HasAt("stock.price.set", facility)
}
