package oversight

// Where one cooperative's coffee went, from the farmer to the buyer, and which records of it were
// changed afterwards. It shows what was recorded; it does not judge what a yield or a loss ought to
// be. Beyond a dry mill it follows only what the cooperative's own mill recorded.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/httpx"
)

const cardTraceability = "oversight.traceability.view"

// traceRows is how many of each kind of record are listed, newest first. The totals count them all.
const traceRows = 50

// Flow is the coffee's way in kilos. Everything follows the season but the stock, which is today's.
type Flow struct {
	BoughtAtSites    string `json:"bought_at_sites_kg"`
	BoughtAtStations string `json:"bought_at_stations_kg"`
	// Sent left collection sites on loads with a slip; Received is what those weighed on arrival, Lost
	// the difference, and InTransit what has not arrived.
	Sent      string `json:"sent_kg"`
	Received  string `json:"received_kg"`
	Lost      string `json:"lost_kg"`
	InTransit string `json:"in_transit_kg"`
	// NotOnALoad is bought at collection sites less sent. It is negative where more left than the
	// season's purchases there.
	NotOnALoad       string `json:"not_on_a_load_kg"`
	NoSlipLoads      int    `json:"no_slip_loads"`
	NoSlipReceived   string `json:"no_slip_kg"`
	CherryProcessed  string `json:"cherry_processed_kg"`
	ParchmentTraced  string `json:"parchment_from_known_cherry_kg"`
	ParchmentUnknown string `json:"parchment_without_cherry_kg"`
	ToDryMill        string `json:"to_dry_mill_kg"`
	ParchmentSold    string `json:"parchment_sold_kg"`
	ParchmentOther   string `json:"parchment_sent_elsewhere_kg"`
	ParchmentInStock string `json:"parchment_in_stock_kg"`
	// AddedByHand is coffee of any form put into stock without a load or processing behind it.
	AddedByHand string `json:"added_by_hand_kg"`
	// DryMillReceived is what the cooperative's own mill weighed in, and DryMillShort what the
	// transfers it received were short of what was sent. Milled is the parchment put through it, and
	// GreenMade the green coffee that came out.
	DryMillReceived string `json:"dry_mill_received_kg"`
	DryMillShort    string `json:"dry_mill_short_kg"`
	Milled          string `json:"milled_parchment_kg"`
	GreenMade       string `json:"green_made_kg"`
	// GreenSold went to buyers, and GreenSent elsewhere.
	GreenSold string `json:"green_sold_kg"`
	GreenSent string `json:"green_sent_kg"`
}

// Yield is how much cherry made a kilo of dry parchment, from the bagging that said how much cherry
// was used.
type Yield struct {
	GradeName   *string `json:"grade_name"`
	CherryKg    string  `json:"cherry_kg"`
	ParchmentKg string  `json:"parchment_kg"`
	CherryPerKg string  `json:"cherry_per_parchment_kg"`
}

type Changes struct {
	ReversedDeliveries int    `json:"reversed_deliveries"`
	ReversedKg         string `json:"reversed_kg"`
	RefusedLate        int    `json:"refused_late_deliveries"`
	AwaitingDecision   int    `json:"late_deliveries_waiting"`
	Corrections        int    `json:"corrected_weighings"`
	// CorrectedKg is what the corrections added to what stations received; negative where they took away.
	CorrectedKg      string `json:"corrected_kg"`
	PickupLosses     int    `json:"pickup_losses"`
	PickupLostKg     string `json:"pickup_lost_kg"`
	LoadLosses       int    `json:"load_losses"`
	CountDifferences int    `json:"count_differences"`
}

type Correction struct {
	CorrectedAt time.Time `json:"corrected_at"`
	SlipNumber  string    `json:"slip_number"`
	Station     string    `json:"station"`
	BeforeKg    *string   `json:"before_kg"`
	AfterKg     *string   `json:"after_kg"`
	Reason      string    `json:"reason"`
}

type LoadLoss struct {
	DispatchedAt time.Time `json:"dispatched_at"`
	SlipNumber   string    `json:"slip_number"`
	From         string    `json:"from_site"`
	To           string    `json:"to_site"`
	SentKg       string    `json:"sent_kg"`
	ReceivedKg   string    `json:"received_kg"`
	LostKg       string    `json:"lost_kg"`
	// Status is flagged while waiting, then normal_loss or transporter_liable.
	Status string `json:"status"`
}

type CountDifference struct {
	CountedAt  time.Time `json:"counted_at"`
	Station    string    `json:"station"`
	GradeName  *string   `json:"grade_name"`
	CoffeeForm string    `json:"coffee_form"`
	BookKg     string    `json:"book_kg"`
	CountedKg  string    `json:"counted_kg"`
	DiffKg     string    `json:"diff_kg"`
	Status     string    `json:"status"`
}

type Traceability struct {
	Flow             Flow              `json:"flow"`
	Yields           []Yield           `json:"yields"`
	Changes          Changes           `json:"changes"`
	Corrections      []Correction      `json:"corrections"`
	Losses           []LoadLoss        `json:"losses"`
	CountDifferences []CountDifference `json:"count_differences"`
}

// Traceability needs the purchases and stock grant and the traceability card.
func (s *Service) Traceability(ctx context.Context, p *authz.Principal, coop uuid.UUID, season *uuid.UUID) (*Traceability, error) {
	if err := needCard(p, cardTraceability); err != nil {
		return nil, err
	}
	var out Traceability
	err := s.read(ctx, p, coop, ScopePurchasesStock, func(tx pgx.Tx) error {
		in, err := seasonSpan(ctx, tx, coop, season)
		if err != nil {
			return err
		}
		if err := flow(ctx, tx, coop, in, &out.Flow); err != nil {
			return err
		}
		if out.Yields, err = yields(ctx, tx, coop, in); err != nil {
			return err
		}
		if err := changes(ctx, tx, coop, in, &out.Changes); err != nil {
			return err
		}
		if out.Corrections, err = list[Correction](ctx, tx,
			`SELECT c.corrected_at, d.slip_number, f.name, (c.before->>'received_kg'), (c.after->>'received_kg'), c.reason
			   FROM dispatch_corrections c
			   JOIN dispatches d ON d.id = c.dispatch_id AND d.organization_id = c.organization_id
			   JOIN facilities f ON f.id = d.to_facility_id
			  WHERE c.organization_id = $1 AND ($2::uuid IS NULL OR d.session_id = $2)
			  ORDER BY c.corrected_at DESC LIMIT $3`, coop, in.season, traceRows); err != nil {
			return err
		}
		if out.Losses, err = list[LoadLoss](ctx, tx,
			`SELECT d.dispatched_at, d.slip_number, a.name, b.name, d.dispatched_kg::text, d.received_kg::text, d.variance_kg::text, d.variance_status
			   FROM dispatches d JOIN facilities a ON a.id = d.from_facility_id JOIN facilities b ON b.id = d.to_facility_id
			  WHERE d.organization_id = $1 AND ($2::uuid IS NULL OR d.session_id = $2) AND NOT d.arrival_only
			    AND d.variance_status IN ('flagged', 'normal_loss', 'transporter_liable') AND d.variance_kg > 0
			  ORDER BY d.dispatched_at DESC LIMIT $3`, coop, in.season, traceRows); err != nil {
			return err
		}
		out.CountDifferences, err = list[CountDifference](ctx, tx,
			`SELECT c.counted_at, f.name, g.name, c.coffee_form, c.book_kg::text, c.counted_kg::text, c.diff_kg::text, c.status
			   FROM stock_counts c JOIN facilities f ON f.id = c.facility_id LEFT JOIN coffee_grades g ON g.id = c.grade_id
			  WHERE c.organization_id = $1 AND abs(c.diff_kg) > c.allowed_kg AND c.counted_at >= $2 AND c.counted_at < $3
			  ORDER BY c.counted_at DESC LIMIT $4`, coop, in.from, in.to, traceRows)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// list reads rows into a slice that is empty, never null.
func list[T any](ctx context.Context, tx pgx.Tx, query string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

// seasonSpan is the dates of the season in the cooperative's own time zone, or all of time.
func seasonSpan(ctx context.Context, tx pgx.Tx, coop uuid.UUID, season *uuid.UUID) (span, error) {
	var zone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM organizations WHERE id = $1`, coop).Scan(&zone); err != nil {
		return span{}, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	in := span{season: season, from: time.Date(1900, 1, 1, 0, 0, 0, 0, loc), to: time.Date(9999, 1, 1, 0, 0, 0, 0, loc)}
	if season == nil {
		return in, nil
	}
	var first, last time.Time
	err = tx.QueryRow(ctx, `SELECT starts_on, ends_on FROM coffee_sessions WHERE id = $1 AND organization_id = $2 AND status <> 'draft'`,
		*season, coop).Scan(&first, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return in, httpx.NotFound("season_not_found", "No such season.")
	}
	if err != nil {
		return in, err
	}
	in.from = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc)
	in.to = time.Date(last.Year(), last.Month(), last.Day()+1, 0, 0, 0, 0, loc)
	return in, nil
}

// bagged is each bagging by grade: the cherry it used and the parchment it made.
const bagged = `bagged AS (
  SELECT document_id, grade_id,
         COALESCE(-sum(kg_delta) FILTER (WHERE coffee_form = 'cherry'), 0) AS cherry,
         COALESCE(sum(kg_delta) FILTER (WHERE coffee_form = 'dry_parchment'), 0) AS parchment
    FROM stock_movements
   WHERE organization_id = $1 AND kind = 'convert' AND moved_at >= $2 AND moved_at < $3
     AND document_id NOT IN (SELECT id FROM dry_mill_documents WHERE organization_id = $1) -- milling is not bagging
   GROUP BY document_id, grade_id
)`

func flow(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, f *Flow) error {
	if err := tx.QueryRow(ctx,
		`WITH bought AS (
		   SELECT COALESCE(sum(l.net_kg) FILTER (WHERE s.type <> 'washing_station'), 0) AS sites,
		          COALESCE(sum(l.net_kg) FILTER (WHERE s.type = 'washing_station'), 0) AS stations
		     FROM delivery_lines l
		     JOIN deliveries d ON d.id = l.delivery_id AND d.organization_id = l.organization_id
		     JOIN facilities s ON s.id = d.facility_id
		    WHERE d.organization_id = $1 AND d.status IN ('recorded', 'verified') AND l.coffee_form = 'cherry'
		      AND ($2::uuid IS NULL OR d.session_id = $2)
		 ), loads AS (
		   SELECT COALESCE(sum(dispatched_kg) FILTER (WHERE NOT arrival_only), 0) AS sent,
		          COALESCE(sum(received_kg) FILTER (WHERE NOT arrival_only AND status = 'received'), 0) AS received,
		          COALESCE(sum(dispatched_kg - received_kg) FILTER (WHERE NOT arrival_only AND status = 'received'), 0) AS lost,
		          COALESCE(sum(dispatched_kg) FILTER (WHERE NOT arrival_only AND status = 'in_transit'), 0) AS transit,
		          count(*) FILTER (WHERE arrival_only) AS noslip,
		          COALESCE(sum(received_kg) FILTER (WHERE arrival_only), 0) AS noslipkg
		     FROM dispatches WHERE organization_id = $1 AND coffee_form = 'cherry' AND ($2::uuid IS NULL OR session_id = $2)
		 )
		 SELECT sites::numeric(16, 3)::text, stations::numeric(16, 3)::text, sent::numeric(16, 3)::text, received::numeric(16, 3)::text,
		        lost::numeric(16, 3)::text, transit::numeric(16, 3)::text, (sites - sent)::numeric(16, 3)::text, noslip::int, noslipkg::numeric(16, 3)::text
		   FROM bought, loads`, coop, in.season).
		Scan(&f.BoughtAtSites, &f.BoughtAtStations, &f.Sent, &f.Received, &f.Lost, &f.InTransit, &f.NotOnALoad, &f.NoSlipLoads, &f.NoSlipReceived); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx,
		`WITH `+bagged+`,
		 moves AS (
		   SELECT COALESCE(-sum(m.kg_delta) FILTER (WHERE m.kind = 'out' AND m.coffee_form = 'dry_parchment' AND t.type = 'dry_mill'), 0) AS mill,
		          COALESCE(-sum(m.kg_delta) FILTER (WHERE m.kind = 'out' AND m.coffee_form = 'dry_parchment' AND m.purpose = 'sale'), 0) AS sold,
		          COALESCE(-sum(m.kg_delta) FILTER (WHERE m.kind = 'out' AND m.coffee_form = 'dry_parchment' AND m.purpose IS DISTINCT FROM 'sale'
		                                              AND t.type IS DISTINCT FROM 'dry_mill'), 0) AS other,
		          COALESCE(sum(m.kg_delta) FILTER (WHERE m.kind = 'in'
		                       AND m.document_id NOT IN (SELECT id FROM dry_mill_documents WHERE organization_id = $1)), 0) AS hand
		     FROM stock_movements m LEFT JOIN facilities t ON t.id = m.destination_facility_id
		    WHERE m.organization_id = $1 AND m.moved_at >= $2 AND m.moved_at < $3
		 )
		 SELECT (SELECT COALESCE(sum(cherry), 0) FROM bagged)::numeric(16, 3)::text,
		        (SELECT COALESCE(sum(parchment) FILTER (WHERE cherry > 0), 0) FROM bagged)::numeric(16, 3)::text,
		        (SELECT COALESCE(sum(parchment) FILTER (WHERE cherry <= 0), 0) FROM bagged)::numeric(16, 3)::text,
		        mill::numeric(16, 3)::text, sold::numeric(16, 3)::text, other::numeric(16, 3)::text,
		        (SELECT COALESCE(sum(kg_delta), 0) FROM stock_movements WHERE organization_id = $1 AND coffee_form = 'dry_parchment')::numeric(16, 3)::text,
		        hand::numeric(16, 3)::text
		   FROM moves`, coop, in.from, in.to).
		Scan(&f.CherryProcessed, &f.ParchmentTraced, &f.ParchmentUnknown, &f.ToDryMill, &f.ParchmentSold, &f.ParchmentOther, &f.ParchmentInStock, &f.AddedByHand); err != nil {
		return err
	}
	return tx.QueryRow(ctx,
		`SELECT COALESCE(sum(output_kg) FILTER (WHERE kind = 'receipt'), 0)::numeric(16, 3)::text,
		        COALESCE(sum(input_kg - output_kg) FILTER (WHERE kind = 'receipt'), 0)::numeric(16, 3)::text,
		        COALESCE(sum(input_kg) FILTER (WHERE kind = 'milling'), 0)::numeric(16, 3)::text,
		        COALESCE(sum(output_kg) FILTER (WHERE kind = 'milling'), 0)::numeric(16, 3)::text,
		        (SELECT COALESCE(-sum(kg_delta), 0) FROM stock_movements WHERE organization_id = $1 AND kind = 'out'
		           AND coffee_form = 'green' AND purpose = 'sale' AND moved_at >= $2 AND moved_at < $3)::numeric(16, 3)::text,
		        (SELECT COALESCE(-sum(kg_delta), 0) FROM stock_movements WHERE organization_id = $1 AND kind = 'out'
		           AND coffee_form = 'green' AND purpose IS DISTINCT FROM 'sale' AND moved_at >= $2 AND moved_at < $3)::numeric(16, 3)::text
		   FROM dry_mill_documents WHERE organization_id = $1 AND cancelled_at IS NULL AND recorded_at >= $2 AND recorded_at < $3`, coop, in.from, in.to).
		Scan(&f.DryMillReceived, &f.DryMillShort, &f.Milled, &f.GreenMade, &f.GreenSold, &f.GreenSent)
}

func yields(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span) ([]Yield, error) {
	return list[Yield](ctx, tx,
		`WITH `+bagged+`
		 SELECT g.name, sum(b.cherry)::numeric(16, 3)::text, sum(b.parchment)::numeric(16, 3)::text,
		        round(sum(b.cherry) / sum(b.parchment), 2)::text
		   FROM bagged b LEFT JOIN coffee_grades g ON g.id = b.grade_id
		  WHERE b.cherry > 0 AND b.parchment > 0
		  GROUP BY g.id, g.name, g.sort_order ORDER BY g.sort_order, g.name`, coop, in.from, in.to)
}

func changes(ctx context.Context, tx pgx.Tx, coop uuid.UUID, in span, c *Changes) error {
	return tx.QueryRow(ctx,
		`WITH del AS (
		   SELECT (count(*) FILTER (WHERE status = 'reversed'))::int AS reversed,
		          COALESCE(sum(total_net_kg) FILTER (WHERE status = 'reversed'), 0) AS kg,
		          (count(*) FILTER (WHERE status = 'voided'))::int AS refused,
		          (count(*) FILTER (WHERE status = 'late_pending'))::int AS waiting
		     FROM deliveries WHERE organization_id = $1 AND ($2::uuid IS NULL OR session_id = $2)
		 ), fixed AS (
		   SELECT count(*)::int AS n,
		          COALESCE(sum((c.after->>'received_kg')::numeric - (c.before->>'received_kg')::numeric), 0) AS kg
		     FROM dispatch_corrections c JOIN dispatches d ON d.id = c.dispatch_id AND d.organization_id = c.organization_id
		    WHERE c.organization_id = $1 AND ($2::uuid IS NULL OR d.session_id = $2)
		 ), picked AS (
		   SELECT count(*)::int AS n, COALESCE(sum(v.variance_kg), 0) AS kg
		     FROM weight_variances v JOIN deliveries d ON d.id = v.delivery_id
		    WHERE v.organization_id = $1 AND ($2::uuid IS NULL OR d.session_id = $2)
		      AND v.status IN ('flagged', 'normal_loss', 'transporter_liable') AND v.variance_kg > 0
		 )
		 SELECT del.reversed, del.kg::numeric(16, 3)::text, del.refused, del.waiting, fixed.n, fixed.kg::numeric(16, 3)::text,
		        picked.n, picked.kg::numeric(16, 3)::text,
		        (SELECT count(*) FROM dispatches WHERE organization_id = $1 AND ($2::uuid IS NULL OR session_id = $2) AND NOT arrival_only
		           AND variance_status IN ('flagged', 'normal_loss', 'transporter_liable') AND variance_kg > 0)::int,
		        (SELECT count(*) FROM stock_counts WHERE organization_id = $1 AND abs(diff_kg) > allowed_kg AND counted_at >= $3 AND counted_at < $4)::int
		   FROM del, fixed, picked`, coop, in.season, in.from, in.to).
		Scan(&c.ReversedDeliveries, &c.ReversedKg, &c.RefusedLate, &c.AwaitingDecision, &c.Corrections, &c.CorrectedKg,
			&c.PickupLosses, &c.PickupLostKg, &c.LoadLosses, &c.CountDifferences)
}

func (h *Handler) traceability(c *gin.Context) error {
	id, err := coopID(c)
	if err != nil {
		return err
	}
	season, err := seasonParam(c)
	if err != nil {
		return err
	}
	res, err := h.svc.Traceability(c.Request.Context(), authz.From(c), id, season)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}
