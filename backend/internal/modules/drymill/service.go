package drymill

// The milling service: a dry mill screens a client's coffee for a fee per kilo of parchment
// received. A visit is a lot: received, screened, paid for and released. The coffee stays the
// client's throughout, so none of it touches the cooperative's stock.

import (
	"context"
	"errors"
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
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

const (
	permSetFee  = "pricing.create"
	permPayment = "stock.payment.record"
	permCredit  = "stock.out.approve"
	lotsListed  = 200
)

type Fee struct {
	ID            uuid.UUID `json:"id"`
	PricePerKg    string    `json:"price_per_kg"`
	Currency      string    `json:"currency"`
	EffectiveFrom time.Time `json:"effective_from"`
	Notes         *string   `json:"notes"`
}

type Fees struct {
	// Current is the fee in force now; null before one is set.
	Current *Fee  `json:"current"`
	Items   []Fee `json:"items"`
}

type FeeInput struct {
	PricePerKg    string     `json:"price_per_kg" binding:"required,max=20"`
	EffectiveFrom *time.Time `json:"effective_from"`
	Notes         string     `json:"notes" binding:"max=500"`
}

type Client struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Contact     *string   `json:"contact"`
	WorkAddress *string   `json:"work_address"`
}

type Output struct {
	ScreenID   uuid.UUID `json:"screen_id"`
	ScreenName string    `json:"screen_name"`
	Kg         string    `json:"kg"`
	Sacks      int       `json:"sacks"`
}

type Payment struct {
	ID         uuid.UUID `json:"id"`
	Amount     string    `json:"amount"`
	Method     string    `json:"method"`
	Reference  *string   `json:"reference"`
	ReceivedAt time.Time `json:"received_at"`
	// VoidedAt is set on a payment cancelled as wrong; it counts for nothing.
	VoidedAt   *time.Time `json:"voided_at"`
	VoidReason *string    `json:"void_reason"`
}

// LotLine is the parchment received of one category.
type LotLine struct {
	GradeID   *uuid.UUID `json:"grade_id"`
	GradeName *string    `json:"grade_name"`
	Kg        string     `json:"kg"`
	Sacks     int        `json:"sacks"`
}

type Lot struct {
	ID                uuid.UUID `json:"id"`
	FacilityID        uuid.UUID `json:"facility_id"`
	Number            string    `json:"number"`
	ClientName        string    `json:"client_name"`
	ClientContact     *string   `json:"client_contact"`
	ClientWorkAddress *string   `json:"client_work_address"`
	// Status is received (waiting to be screened), screened (waiting to be collected), released or
	// cancelled.
	Status        string     `json:"status"`
	ReceivedKg    string     `json:"received_kg"`
	ReceivedSacks int        `json:"received_sacks"`
	FeePerKg      string     `json:"fee_per_kg"`
	Currency      string     `json:"currency"`
	Amount        string     `json:"amount"`
	Paid          string     `json:"paid"`
	Balance       string     `json:"balance"`
	Note          *string    `json:"note"`
	ReceivedAt    time.Time  `json:"received_at"`
	ScreenedKg    *string    `json:"screened_kg"`
	ScreenedAt    *time.Time `json:"screened_at"`
	ReleasedAt    *time.Time `json:"released_at"`
	CollectedBy   *string    `json:"collected_by"`
	OnCredit      bool       `json:"on_credit"`
	CancelReason  *string    `json:"cancel_reason"`
	Lines         []LotLine  `json:"lines"`
	Outputs       []Output   `json:"outputs"`
	Payments      []Payment  `json:"payments"`
}

type ReceivedLine struct {
	// GradeID is a category of dried parchment; null only where the cooperative keeps none.
	GradeID *uuid.UUID `json:"grade_id"`
	Kg      string     `json:"kg" binding:"required,max=20"`
	Sacks   int        `json:"sacks" binding:"gte=0,lte=100000"`
}

type LotInput struct {
	ID         uuid.UUID `json:"id" binding:"required"`
	FacilityID uuid.UUID `json:"facility_id" binding:"required"`
	// ClientName names the client; one not yet known is registered.
	ClientName        string `json:"client_name" binding:"required,max=200"`
	ClientContact     string `json:"client_contact" binding:"max=100"`
	ClientWorkAddress string `json:"client_work_address" binding:"max=200"`
	// Lines is what was weighed of each category; the lot's weight is their total.
	Lines []ReceivedLine `json:"lines" binding:"required,min=1,max=30,dive"`
	Note  string         `json:"note" binding:"max=300"`
}

type ScreeningLine struct {
	ScreenID uuid.UUID `json:"screen_id" binding:"required"`
	Kg       string    `json:"kg" binding:"required,max=20"`
	Sacks    int       `json:"sacks" binding:"gte=0,lte=100000"`
}

type ScreeningInput struct {
	Lines []ScreeningLine `json:"lines" binding:"required,min=1,max=30,dive"`
}

type LotPaymentInput struct {
	ID        uuid.UUID `json:"id" binding:"required"`
	Amount    string    `json:"amount" binding:"required,max=20"`
	Method    string    `json:"method" binding:"required,oneof=cash mobile_money bank_transfer cheque"`
	Reference string    `json:"reference" binding:"max=60"`
}

type ReleaseInput struct {
	CollectedBy string `json:"collected_by" binding:"required,max=200"`
	// OnCredit lets the coffee go with money still owed, which takes the stock approver.
	OnCredit bool `json:"on_credit"`
}

func optional(s string) *string {
	if t := strings.TrimSpace(s); t != "" {
		return &t
	}
	return nil
}

const feeSelect = `SELECT id, price_per_kg::text, currency, effective_from, notes FROM milling_fees`

func currentFee(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) (*Fee, error) {
	rows, err := tx.Query(ctx, feeSelect+` WHERE organization_id = $1 AND effective_from <= now()
		AND currency = (SELECT default_currency FROM organizations WHERE id = $1) ORDER BY effective_from DESC, created_at DESC LIMIT 1`, orgID)
	if err != nil {
		return nil, err
	}
	f, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Fee])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &f, err
}

// Fees is the fee in force and those before it. Whoever sees the dry mill or sets prices may read it.
func (s *Service) Fees(ctx context.Context, p *authz.Principal) (*Fees, error) {
	out := &Fees{Items: []Fee{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		perm := permRead
		if !p.Grants.Has(perm) {
			perm = permSetFee
		}
		if err := may(ctx, tx, p, perm); err != nil {
			return err
		}
		var err error
		if out.Current, err = currentFee(ctx, tx, p.OrgID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, feeSelect+` WHERE organization_id = $1 ORDER BY effective_from DESC, created_at DESC LIMIT 100`, p.OrgID)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Fee])
		if list != nil {
			out.Items = list
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SetFee records a new fee. Lots already received keep the fee they came in under.
func (s *Service) SetFee(ctx context.Context, p *authz.Principal, in FeeInput, requestID string) (*Fee, error) {
	price, err := money.ParseAmount(in.PricePerKg)
	if err != nil || price <= 0 {
		return nil, httpx.FieldErr("price_per_kg", "must be a positive amount")
	}
	effective := time.Now()
	if in.EffectiveFrom != nil && in.EffectiveFrom.After(effective) {
		effective = *in.EffectiveFrom
	}
	var out Fee
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if !p.Grants.HasOrgWide(permSetFee) {
			return httpx.Forbidden("permission_denied", "You do not have permission to set the milling fee.")
		}
		if err := may(ctx, tx, p, permSetFee); err != nil {
			return err
		}
		id := ids.New()
		rows, err := tx.Query(ctx,
			`INSERT INTO milling_fees (id, organization_id, price_per_kg, currency, effective_from, notes, created_by)
			 SELECT $1, o.id, $3::numeric, o.default_currency, $4, $5, $6 FROM organizations o WHERE o.id = $2
			 RETURNING id, price_per_kg::text, currency, effective_from, notes`,
			id, p.OrgID, price.String(), effective, optional(in.Notes), p.UserID)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Fee]); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.fee.set",
			EntityType: "milling_fee", EntityID: id, Data: in, RequestID: requestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Clients are those whose coffee has been received before, to choose from.
func (s *Service) Clients(ctx context.Context, p *authz.Principal) ([]Client, error) {
	out := []Client{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := may(ctx, tx, p, permRead); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, name, contact, work_address FROM milling_clients WHERE organization_id = $1 ORDER BY name_key LIMIT 1000`, p.OrgID)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Client])
		if list != nil {
			out = list
		}
		return err
	})
	return out, err
}

// lots reads the lots of a mill, newest first, or the one named.
func lots(ctx context.Context, tx pgx.Tx, orgID, facility uuid.UUID, only *uuid.UUID) ([]Lot, error) {
	rows, err := tx.Query(ctx,
		`SELECT l.id, l.facility_id, l.number, c.name, c.contact, c.work_address,
		        CASE WHEN l.cancelled_at IS NOT NULL THEN 'cancelled' WHEN l.released_at IS NOT NULL THEN 'released' WHEN l.screened_at IS NOT NULL THEN 'screened' ELSE 'received' END,
		        l.received_kg::text, l.received_sacks, l.fee_per_kg::text, l.currency, l.amount::text,
		        paid.total::numeric(14, 2)::text, (CASE WHEN l.cancelled_at IS NULL THEN l.amount - paid.total ELSE 0 END)::numeric(14, 2)::text,
		        l.note, l.received_at, l.screened_kg::text, l.screened_at, l.released_at, l.collected_by, l.on_credit, l.cancel_reason
		   FROM milling_lots l
		   JOIN milling_clients c ON c.id = l.client_id
		   CROSS JOIN LATERAL (SELECT COALESCE(sum(amount), 0) AS total FROM milling_payments WHERE lot_id = l.id AND voided_at IS NULL) paid
		  WHERE l.organization_id = $1 AND l.facility_id = $2 AND ($3::uuid IS NULL OR l.id = $3)
		  ORDER BY l.received_at DESC, l.id DESC LIMIT $4`, orgID, facility, only, lotsListed)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Lot, error) {
		l := Lot{Lines: []LotLine{}, Outputs: []Output{}, Payments: []Payment{}}
		return l, r.Scan(&l.ID, &l.FacilityID, &l.Number, &l.ClientName, &l.ClientContact, &l.ClientWorkAddress, &l.Status, &l.ReceivedKg, &l.ReceivedSacks,
			&l.FeePerKg, &l.Currency, &l.Amount, &l.Paid, &l.Balance, &l.Note, &l.ReceivedAt, &l.ScreenedKg, &l.ScreenedAt,
			&l.ReleasedAt, &l.CollectedBy, &l.OnCredit, &l.CancelReason)
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []Lot{}
	}
	at := map[uuid.UUID]int{}
	list := make([]uuid.UUID, len(out))
	for i, l := range out {
		at[l.ID], list[i] = i, l.ID
	}
	weighed, err := tx.Query(ctx, `SELECT w.lot_id, w.grade_id, g.name, w.kg::text, w.sacks FROM milling_lot_lines w
		LEFT JOIN coffee_grades g ON g.id = w.grade_id WHERE w.lot_id = ANY ($1) ORDER BY w.lot_id, w.line_no`, list)
	if err != nil {
		return nil, err
	}
	var of uuid.UUID
	var line LotLine
	if _, err := pgx.ForEachRow(weighed, []any{&of, &line.GradeID, &line.GradeName, &line.Kg, &line.Sacks}, func() error {
		out[at[of]].Lines = append(out[at[of]].Lines, line)
		return nil
	}); err != nil {
		return nil, err
	}
	outputs, err := tx.Query(ctx, `SELECT o.lot_id, o.screen_id, g.name, o.kg::text, o.sacks FROM milling_outputs o
		JOIN coffee_grades g ON g.id = o.screen_id WHERE o.lot_id = ANY ($1) ORDER BY g.sort_order, g.code`, list)
	if err != nil {
		return nil, err
	}
	var lot uuid.UUID
	var o Output
	if _, err := pgx.ForEachRow(outputs, []any{&lot, &o.ScreenID, &o.ScreenName, &o.Kg, &o.Sacks}, func() error {
		out[at[lot]].Outputs = append(out[at[lot]].Outputs, o)
		return nil
	}); err != nil {
		return nil, err
	}
	payments, err := tx.Query(ctx, `SELECT lot_id, id, amount::text, method, reference, received_at, voided_at, void_reason FROM milling_payments
		WHERE lot_id = ANY ($1) ORDER BY received_at, id`, list)
	if err != nil {
		return nil, err
	}
	var pay Payment
	_, err = pgx.ForEachRow(payments, []any{&lot, &pay.ID, &pay.Amount, &pay.Method, &pay.Reference, &pay.ReceivedAt, &pay.VoidedAt, &pay.VoidReason}, func() error {
		out[at[lot]].Payments = append(out[at[lot]].Payments, pay)
		return nil
	})
	return out, err
}

func (s *Service) Lots(ctx context.Context, p *authz.Principal, facility uuid.UUID) ([]Lot, error) {
	var out []Lot
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := check(ctx, tx, p, facility, permRead, false); err != nil {
			return err
		}
		var err error
		out, err = lots(ctx, tx, p.OrgID, facility, nil)
		return err
	})
	return out, err
}

func oneLot(ctx context.Context, tx pgx.Tx, orgID, facility, id uuid.UUID) (*Lot, error) {
	list, err := lots(ctx, tx, orgID, facility, &id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Receive weighs in a client's parchment, at the fee in force now.
func (s *Service) ReceiveLot(ctx context.Context, p *authz.Principal, in LotInput, requestID string) (*Lot, error) {
	var grams money.Grams
	var sacks int
	weights := make([]money.Grams, len(in.Lines))
	seen := map[uuid.UUID]bool{}
	for i, l := range in.Lines {
		at := fmt.Sprintf("lines[%d]", i)
		g, err := money.ParseWeight(l.Kg)
		if err != nil || g <= 0 {
			return nil, httpx.FieldErr(at+".kg", "must be more than zero")
		}
		var grade uuid.UUID
		if l.GradeID != nil {
			grade = *l.GradeID
		}
		if seen[grade] {
			return nil, httpx.FieldErr(at+".grade_id", "this category is given twice")
		}
		seen[grade] = true
		weights[i], grams, sacks = g, grams+g, sacks+l.Sacks
	}
	name := strings.TrimSpace(in.ClientName)
	if name == "" {
		return nil, httpx.FieldErr("client_name", "name whose coffee it is")
	}
	var out *Lot
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := check(ctx, tx, p, in.FacilityID, permRecord, true); err != nil {
			return err
		}
		var err error
		if out, err = oneLot(ctx, tx, p.OrgID, in.FacilityID, in.ID); err != nil || out != nil {
			return err
		}
		fee, err := currentFee(ctx, tx, p.OrgID)
		if err != nil {
			return err
		}
		if fee == nil {
			return httpx.Unprocessable("no_milling_fee", "No milling fee is in force. Set it on the Prices page first.")
		}
		rate, err := money.ParseAmount(fee.PricePerKg)
		if err != nil {
			return err
		}
		// A client already known is reused; an address given now replaces the one held, a blank one leaves it.
		var client uuid.UUID
		if err := tx.QueryRow(ctx,
			`INSERT INTO milling_clients (id, organization_id, name, name_key, contact, work_address, created_by) VALUES ($1, $2, $3, lower($3), $4, $5, $6)
			 ON CONFLICT (organization_id, name_key) DO UPDATE SET work_address = COALESCE(EXCLUDED.work_address, milling_clients.work_address)
			 RETURNING id`,
			ids.New(), p.OrgID, name, optional(in.ClientContact), optional(in.ClientWorkAddress), p.UserID).Scan(&client); err != nil {
			return err
		}
		// One number at a time for the cooperative, whichever of its mills is receiving.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('milling_lots' || $1::text))`, p.OrgID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM milling_lots WHERE organization_id = $1`, p.OrgID).Scan(&count); err != nil {
			return err
		}
		// Every line is a category of dried parchment, unless the cooperative keeps none.
		for i, l := range in.Lines {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT CASE WHEN $2::uuid IS NULL
				THEN NOT EXISTS (SELECT 1 FROM coffee_grades WHERE organization_id = $1 AND coffee_form = 'dry_parchment' AND status = 'active')
				ELSE EXISTS (SELECT 1 FROM coffee_grades WHERE id = $2 AND organization_id = $1 AND coffee_form = 'dry_parchment' AND status = 'active') END`,
				p.OrgID, l.GradeID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return httpx.FieldErr(fmt.Sprintf("lines[%d].grade_id", i), "choose a category of dried parchment.")
			}
		}
		amount := money.PerKg(rate, grams, fee.Currency)
		if _, err := tx.Exec(ctx,
			`INSERT INTO milling_lots (id, organization_id, facility_id, client_id, number, received_kg, received_sacks, fee_per_kg, currency, amount, note, received_by)
			 VALUES ($1, $2, $3, $4, $5, $6::numeric / 1000, $7, $8::numeric, $9, $10::numeric / 100, $11, $12)`,
			in.ID, p.OrgID, in.FacilityID, client, fmt.Sprintf("LOT-%05d", count+1), int64(grams), sacks, fee.PricePerKg, fee.Currency, int64(amount),
			optional(in.Note), p.UserID); err != nil {
			return err
		}
		for i, l := range in.Lines {
			if _, err := tx.Exec(ctx, `INSERT INTO milling_lot_lines (lot_id, organization_id, line_no, grade_id, kg, sacks)
				VALUES ($1, $2, $3, $4, $5::numeric / 1000, $6)`, in.ID, p.OrgID, i+1, l.GradeID, int64(weights[i]), l.Sacks); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.receive",
			EntityType: "milling_lot", EntityID: in.ID, Data: in, RequestID: requestID}); err != nil {
			return err
		}
		out, err = oneLot(ctx, tx, p.OrgID, in.FacilityID, in.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// onLot runs work on one lot, locked, for somebody holding the permission at its mill.
func (s *Service) onLot(ctx context.Context, p *authz.Principal, id uuid.UUID, perm string,
	work func(tx pgx.Tx, lot *Lot) error) (*Lot, error) {
	var out *Lot
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility uuid.UUID
		err := tx.QueryRow(ctx, `SELECT facility_id FROM milling_lots WHERE id = $1 AND organization_id = $2`, id, p.OrgID).Scan(&facility)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("lot_not_found", "No such lot.")
		}
		if err != nil {
			return err
		}
		if err := check(ctx, tx, p, facility, perm, true); err != nil {
			return err
		}
		lot, err := oneLot(ctx, tx, p.OrgID, facility, id)
		if err != nil {
			return err
		}
		if err := work(tx, lot); err != nil {
			return err
		}
		out, err = oneLot(ctx, tx, p.OrgID, facility, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Screen weighs a lot into the mill's screens, and charges for it.
func (s *Service) ScreenLot(ctx context.Context, p *authz.Principal, id uuid.UUID, in ScreeningInput, requestID string) (*Lot, error) {
	return s.onLot(ctx, p, id, permRecord, func(tx pgx.Tx, lot *Lot) error {
		if lot.Status != "received" {
			if sameWeighing(lot.Outputs, in.Lines) {
				return nil
			}
			return httpx.Conflict("already_screened", "This lot has already been weighed into screens, or was cancelled.")
		}
		received, err := money.ParseWeight(lot.ReceivedKg)
		if err != nil {
			return err
		}
		var total int64
		seen := map[uuid.UUID]bool{}
		for i, l := range in.Lines {
			at := fmt.Sprintf("lines[%d]", i)
			if seen[l.ScreenID] {
				return httpx.FieldErr(at+".screen_id", "this screen is given twice.")
			}
			seen[l.ScreenID] = true
			g, err := money.ParseWeight(l.Kg)
			if err != nil || g <= 0 {
				return httpx.FieldErr(at+".kg", "must be more than zero.")
			}
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coffee_grades WHERE id = $1 AND organization_id = $2 AND is_screen AND status = 'active')`,
				l.ScreenID, p.OrgID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return httpx.FieldErr(at+".screen_id", "choose a screen of the dry mill.")
			}
			total += int64(g)
			if _, err := tx.Exec(ctx, `INSERT INTO milling_outputs (lot_id, organization_id, screen_id, kg, sacks) VALUES ($1, $2, $3, $4::numeric / 1000, $5)`,
				id, p.OrgID, l.ScreenID, int64(g), l.Sacks); err != nil {
				return err
			}
		}
		if total > int64(received) {
			return httpx.FieldErr("lines", "what came out cannot weigh more than what was received.")
		}
		if _, err := tx.Exec(ctx, `UPDATE milling_lots SET screened_kg = $2::numeric / 1000, screened_by = $3, screened_at = now() WHERE id = $1`,
			id, total, p.UserID); err != nil {
			return err
		}
		amount, err := money.ParseAmount(lot.Amount)
		if err != nil {
			return err
		}
		// The service is done, so it is income, owed until paid.
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: lot.FacilityID, Date: time.Now().UTC().Truncate(24 * time.Hour),
			Memo: "Milling service " + lot.Number + ": " + lot.ClientName, SourceType: "milling_lot", SourceID: id, ActorID: p.UserID},
			ledger.OwedByMilling, ledger.MillingIncome, amount); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.screen",
			EntityType: "milling_lot", EntityID: id, Data: in, RequestID: requestID})
	})
}

// sameWeighing says the lines are what the lot was already weighed as.
func sameWeighing(done []Output, again []ScreeningLine) bool {
	if len(done) == 0 || len(done) != len(again) {
		return false
	}
	was := map[uuid.UUID]Output{}
	for _, o := range done {
		was[o.ScreenID] = o
	}
	for _, l := range again {
		o, ok := was[l.ScreenID]
		before, errA := money.ParseWeight(o.Kg)
		now, errB := money.ParseWeight(l.Kg)
		if !ok || errA != nil || errB != nil || before != now || o.Sacks != l.Sacks {
			return false
		}
	}
	return true
}

// PayLot records money received for a screened lot, in full or in part.
func (s *Service) PayLot(ctx context.Context, p *authz.Principal, id uuid.UUID, in LotPaymentInput, requestID string) (*Lot, error) {
	amount, err := money.ParseAmount(in.Amount)
	if err != nil || amount <= 0 {
		return nil, httpx.FieldErr("amount", "must be a positive amount")
	}
	return s.onLot(ctx, p, id, permPayment, func(tx pgx.Tx, lot *Lot) error {
		for _, done := range lot.Payments {
			if done.ID == in.ID {
				return nil
			}
		}
		if lot.Status == "cancelled" {
			return httpx.Conflict("lot_cancelled", "This lot was cancelled.")
		}
		if lot.Status == "received" {
			return httpx.Conflict("not_screened", "The bill is due once the lot has been weighed into screens.")
		}
		due, err := money.ParseAmount(strings.TrimPrefix(lot.Balance, "-"))
		if err != nil {
			return err
		}
		if amount > due {
			return httpx.FieldErr("amount", "is more than is owed: "+lot.Balance+".")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO milling_payments (id, organization_id, lot_id, amount, method, reference, received_by)
			VALUES ($1, $2, $3, $4::numeric / 100, $5, $6, $7)`, in.ID, p.OrgID, id, int64(amount), in.Method, optional(in.Reference), p.UserID); err != nil {
			return err
		}
		if _, err := ledger.PostKeys(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: lot.FacilityID, Date: time.Now().UTC().Truncate(24 * time.Hour),
			Memo: "Payment for milling " + lot.Number + ": " + lot.ClientName, SourceType: "milling_payment", SourceID: in.ID, ActorID: p.UserID},
			ledger.MethodAccount(in.Method), ledger.OwedByMilling, amount); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.payment",
			EntityType: "milling_lot", EntityID: id, Data: in, RequestID: requestID})
	})
}

// ReleaseLot records the client taking their coffee away. Paid for, the storekeeper releases it; with
// money still owed it takes the stock approver, and is marked as gone on credit.
func (s *Service) ReleaseLot(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReleaseInput, requestID string) (*Lot, error) {
	collector := strings.TrimSpace(in.CollectedBy)
	if collector == "" {
		return nil, httpx.FieldErr("collected_by", "name who collects it")
	}
	perm := permRecord
	if in.OnCredit {
		perm = permCredit
	}
	return s.onLot(ctx, p, id, perm, func(tx pgx.Tx, lot *Lot) error {
		if lot.Status == "released" {
			if lot.CollectedBy != nil && *lot.CollectedBy == collector {
				return nil
			}
			return httpx.Conflict("already_released", "This lot has already been collected.")
		}
		if lot.Status != "screened" {
			return httpx.Conflict("not_screened", "Weigh the lot into screens before releasing it.")
		}
		due, err := money.ParseAmount(strings.TrimPrefix(lot.Balance, "-"))
		if err != nil {
			return err
		}
		if due > 0 && !in.OnCredit {
			return httpx.Conflict("not_paid", fmt.Sprintf("%s %s is still owed. Record the payment, or have the stock approver release it on credit.", lot.Balance, lot.Currency))
		}
		if _, err := tx.Exec(ctx, `UPDATE milling_lots SET released_by = $2, released_at = now(), collected_by = $3, on_credit = $4 WHERE id = $1`,
			id, p.UserID, collector, due > 0); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "milling.release",
			EntityType: "milling_lot", EntityID: id, Data: in, RequestID: requestID})
	})
}

func (h *Handler) registerService(r gin.IRoutes) {
	r.GET("/dry-mill/fee", httpx.Handle(func(c *gin.Context) error {
		res, err := h.svc.Fees(c.Request.Context(), authz.From(c))
		return answer(c, http.StatusOK, res, err)
	}))
	r.POST("/dry-mill/fee", httpx.Handle(func(c *gin.Context) error {
		var in FeeInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.SetFee(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
		return answer(c, http.StatusCreated, res, err)
	}))
	r.GET("/dry-mill/clients", httpx.Handle(func(c *gin.Context) error {
		res, err := h.svc.Clients(c.Request.Context(), authz.From(c))
		return answer(c, http.StatusOK, gin.H{"items": res}, err)
	}))
	r.GET("/dry-mill/lots", httpx.Handle(func(c *gin.Context) error {
		facility, err := uuid.Parse(c.Query("facility_id"))
		if err != nil {
			return httpx.FieldErr("facility_id", "Choose a dry mill.")
		}
		res, err := h.svc.Lots(c.Request.Context(), authz.From(c), facility)
		return answer(c, http.StatusOK, gin.H{"items": res}, err)
	}))
	r.POST("/dry-mill/lots", httpx.Handle(func(c *gin.Context) error {
		var in LotInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.ReceiveLot(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
		return answer(c, http.StatusCreated, res, err)
	}))
	r.POST("/dry-mill/lots/:id/screening", httpx.Handle(func(c *gin.Context) error {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return err
		}
		var in ScreeningInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.ScreenLot(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c))
		return answer(c, http.StatusOK, res, err)
	}))
	r.POST("/dry-mill/lots/:id/payments", httpx.Handle(func(c *gin.Context) error {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return err
		}
		var in LotPaymentInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.PayLot(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c))
		return answer(c, http.StatusCreated, res, err)
	}))
	r.POST("/dry-mill/lots/:id/release", httpx.Handle(func(c *gin.Context) error {
		id, err := httpx.ParamUUID(c, "id")
		if err != nil {
			return err
		}
		var in ReleaseInput
		if err := httpx.BindJSON(c, &in); err != nil {
			return err
		}
		res, err := h.svc.ReleaseLot(c.Request.Context(), authz.From(c), id, in, httpx.RequestID(c))
		return answer(c, http.StatusOK, res, err)
	}))
}

func answer(c *gin.Context, status int, body any, err error) error {
	if err != nil {
		return err
	}
	c.JSON(status, body)
	return nil
}
