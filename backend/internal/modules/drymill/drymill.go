// Package drymill is the coffee of a cooperative's own dry mill: parchment sent by its washing
// stations is received, then milled into green coffee sorted by the screens the mill registers. Its
// coffee lives in stock_movements beside the stations', so every total of stock includes it, and it
// is sent out, sold and counted through the stock module like any other.
package drymill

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
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/money"
)

const (
	permRead   = "drymill.read"
	permRecord = "drymill.record"
	// listed is how many past documents are shown, newest first.
	listed = 50
)

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Line struct {
	GradeID    *uuid.UUID `json:"grade_id"`
	GradeName  *string    `json:"grade_name"`
	CoffeeForm string     `json:"coffee_form"`
	// Kg is signed in a document: what went into the mill is negative.
	Kg    string `json:"kg"`
	Sacks int    `json:"sacks"`
}

type IncomingLine struct {
	LineNo     int        `json:"line_no"`
	GradeID    *uuid.UUID `json:"grade_id"`
	GradeName  *string    `json:"grade_name"`
	CoffeeForm string     `json:"coffee_form"`
	Kg         string     `json:"kg"`
	Sacks      int        `json:"sacks"`
}

// Incoming is a transfer a station sent that the mill has not received yet.
type Incoming struct {
	RequestID uuid.UUID      `json:"request_id"`
	From      string         `json:"from_site"`
	SentAt    time.Time      `json:"sent_at"`
	Reference *string        `json:"reference"`
	Lines     []IncomingLine `json:"lines"`
}

type Document struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	// From is the station a receipt came from; null for a milling.
	From *string `json:"from_site"`
	// InputKg is what was sent, or put into the mill; OutputKg what arrived, or came out green.
	InputKg    string    `json:"input_kg"`
	OutputKg   string    `json:"output_kg"`
	Note       *string   `json:"note"`
	RecordedBy *string   `json:"recorded_by"`
	RecordedAt time.Time `json:"recorded_at"`
	// CancelledAt and CancelReason are set on a record that was cancelled as wrong.
	CancelledAt  *time.Time `json:"cancelled_at"`
	CancelReason *string    `json:"cancel_reason"`
	Lines        []Line     `json:"lines"`
}

type Mill struct {
	Stock     []Line     `json:"stock"`
	Incoming  []Incoming `json:"incoming"`
	Documents []Document `json:"documents"`
}

// check refuses anything but an active dry mill of a cooperative that has one, for somebody holding
// the permission there.
func check(ctx context.Context, tx pgx.Tx, p *authz.Principal, facility uuid.UUID, perm string, lock bool) error {
	if !p.Grants.HasAt(perm, facility) {
		return httpx.Forbidden("permission_denied", "You do not have permission to do this at this site.")
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT has_dry_mill FROM organizations WHERE id = $1`, p.OrgID).Scan(&has); err != nil {
		return err
	}
	if !has {
		return httpx.Forbidden("no_dry_mill", "This cooperative is not registered as having a dry mill.")
	}
	q := `SELECT type FROM facilities WHERE id = $1 AND organization_id = $2`
	if lock {
		q += ` FOR UPDATE` // one recording at a time, so stock cannot be used twice
	}
	var kind string
	err := tx.QueryRow(ctx, q, facility, p.OrgID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && kind != "dry_mill") {
		return httpx.FieldErr("facility_id", "Choose a dry mill.")
	}
	return err
}

// Read is what the mill holds, what is on its way to it, and what was recorded.
func (s *Service) Read(ctx context.Context, p *authz.Principal, facility uuid.UUID) (*Mill, error) {
	out := &Mill{Incoming: []Incoming{}, Documents: []Document{}}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := check(ctx, tx, p, facility, permRead, false); err != nil {
			return err
		}
		var err error
		if out.Stock, err = lines(ctx, tx,
			`SELECT m.grade_id, g.name, m.coffee_form, sum(m.kg_delta)::text, sum(m.sacks_delta)::int
			   FROM stock_movements m LEFT JOIN coffee_grades g ON g.id = m.grade_id
			  WHERE m.organization_id = $1 AND m.facility_id = $2
			  GROUP BY m.grade_id, g.name, g.sort_order, m.coffee_form HAVING sum(m.kg_delta) <> 0
			  ORDER BY m.coffee_form, g.sort_order, g.name`, p.OrgID, facility); err != nil {
			return err
		}
		if err := incoming(ctx, tx, p.OrgID, facility, out); err != nil {
			return err
		}
		return documents(ctx, tx, p.OrgID, facility, nil, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func lines(ctx context.Context, tx pgx.Tx, query string, args ...any) ([]Line, error) {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Line])
	if out == nil {
		out = []Line{}
	}
	return out, err
}

func incoming(ctx context.Context, tx pgx.Tx, orgID, facility uuid.UUID, out *Mill) error {
	rows, err := tx.Query(ctx,
		`SELECT r.id, f.name, r.decided_at, r.reference, l.line_no, l.grade_id, g.name, l.coffee_form, l.kg::text, l.sacks
		   FROM stock_out_requests r
		   JOIN facilities f ON f.id = r.facility_id
		   JOIN stock_out_request_lines l ON l.request_id = r.id
		   LEFT JOIN coffee_grades g ON g.id = l.grade_id
		  WHERE r.organization_id = $1 AND r.destination_facility_id = $2 AND r.purpose = 'transfer' AND r.status = 'approved'
		    AND NOT EXISTS (SELECT 1 FROM dry_mill_documents d WHERE d.request_id = r.id AND d.cancelled_at IS NULL)
		  ORDER BY r.decided_at DESC, r.id, l.line_no`, orgID, facility)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var in Incoming
		var l IncomingLine
		if err := rows.Scan(&in.RequestID, &in.From, &in.SentAt, &in.Reference, &l.LineNo, &l.GradeID, &l.GradeName, &l.CoffeeForm, &l.Kg, &l.Sacks); err != nil {
			return err
		}
		if n := len(out.Incoming); n == 0 || out.Incoming[n-1].RequestID != in.RequestID {
			out.Incoming = append(out.Incoming, in)
		}
		last := &out.Incoming[len(out.Incoming)-1]
		last.Lines = append(last.Lines, l)
	}
	return rows.Err()
}

// cancelNote is the note on the movements that undo a cancelled record; none match where it stands.
func cancelNote(reason *string) *string {
	if reason == nil {
		never := "\x01"
		return &never
	}
	n := "Cancelled: " + *reason
	return &n
}

// documents reads the newest documents of the mill, or just the one named.
func documents(ctx context.Context, tx pgx.Tx, orgID, facility uuid.UUID, only *uuid.UUID, out *Mill) error {
	rows, err := tx.Query(ctx,
		`SELECT d.id, d.kind, f.name, d.input_kg::text, d.output_kg::text, d.note, u.full_name, d.recorded_at, d.cancelled_at, d.cancel_reason
		   FROM dry_mill_documents d
		   LEFT JOIN stock_out_requests r ON r.id = d.request_id
		   LEFT JOIN facilities f ON f.id = r.facility_id
		   LEFT JOIN users u ON u.id = d.recorded_by
		  WHERE d.organization_id = $1 AND d.facility_id = $2 AND ($3::uuid IS NULL OR d.id = $3)
		  ORDER BY d.recorded_at DESC, d.id DESC LIMIT $4`, orgID, facility, only, listed)
	if err != nil {
		return err
	}
	docs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Document, error) {
		var d Document
		return d, r.Scan(&d.ID, &d.Kind, &d.From, &d.InputKg, &d.OutputKg, &d.Note, &d.RecordedBy, &d.RecordedAt, &d.CancelledAt, &d.CancelReason)
	})
	if err != nil {
		return err
	}
	for i := range docs {
		if docs[i].Lines, err = lines(ctx, tx,
			`SELECT m.grade_id, g.name, m.coffee_form, m.kg_delta::text, abs(m.sacks_delta)::int
			   FROM stock_movements m LEFT JOIN coffee_grades g ON g.id = m.grade_id
			  WHERE m.organization_id = $1 AND m.document_id = $2 AND m.note IS DISTINCT FROM $3 ORDER BY m.line_no`, orgID, docs[i].ID, cancelNote(docs[i].CancelReason)); err != nil {
			return err
		}
		out.Documents = append(out.Documents, docs[i])
	}
	return nil
}

type ReceiptLine struct {
	// LineNo is the line of the transfer being received.
	LineNo int `json:"line_no" binding:"required"`
	// Kg is what arrived of it; "0" where nothing did.
	Kg    string `json:"kg" binding:"required,max=20"`
	Sacks int    `json:"sacks" binding:"gte=0,lte=100000"`
}

type ReceiptInput struct {
	ID         uuid.UUID     `json:"id" binding:"required"`
	FacilityID uuid.UUID     `json:"facility_id" binding:"required"`
	RequestID  uuid.UUID     `json:"request_id" binding:"required"`
	Note       string        `json:"note" binding:"max=300"`
	Lines      []ReceiptLine `json:"lines" binding:"required,max=100,dive"`
}

type movement struct {
	grade *uuid.UUID
	form  string
	grams int64
	sacks int
}

// Receive weighs in a transfer from a washing station. Each transfer is received once, line by line;
// what is missing shows as the difference between what was sent and what arrived.
func (s *Service) Receive(ctx context.Context, p *authz.Principal, in ReceiptInput, requestID string) (*Document, error) {
	return s.record(ctx, p, in.FacilityID, in.ID, requestID, "receipt", in.Note, &in.RequestID, in,
		func(ctx context.Context, tx pgx.Tx) ([]movement, int64, int64, error) {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_out_requests WHERE id = $1 AND organization_id = $2
				AND destination_facility_id = $3 AND purpose = 'transfer' AND status = 'approved')`, in.RequestID, p.OrgID, in.FacilityID).Scan(&ok); err != nil {
				return nil, 0, 0, err
			}
			if !ok {
				return nil, 0, 0, httpx.NotFound("transfer_not_found", "No such transfer to this dry mill.")
			}
			var done bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM dry_mill_documents WHERE request_id = $1 AND cancelled_at IS NULL)`, in.RequestID).Scan(&done); err != nil {
				return nil, 0, 0, err
			}
			if done {
				return nil, 0, 0, httpx.Conflict("already_received", "This transfer has already been received.")
			}
			rows, err := tx.Query(ctx, `SELECT line_no, grade_id, coffee_form, round(kg * 1000)::bigint FROM stock_out_request_lines
				WHERE request_id = $1 AND organization_id = $2 ORDER BY line_no`, in.RequestID, p.OrgID)
			if err != nil {
				return nil, 0, 0, err
			}
			defer rows.Close()
			given := map[int]ReceiptLine{}
			for _, l := range in.Lines {
				given[l.LineNo] = l
			}
			var out []movement
			var sent, got int64
			count := 0
			for rows.Next() {
				var no int
				var m movement
				var was int64
				if err := rows.Scan(&no, &m.grade, &m.form, &was); err != nil {
					return nil, 0, 0, err
				}
				l, ok := given[no]
				if !ok {
					return nil, 0, 0, httpx.FieldErr("lines", "weigh every line of the transfer, giving 0 where nothing arrived.")
				}
				g, err := money.ParseWeight(l.Kg)
				if err != nil || g < 0 {
					return nil, 0, 0, httpx.FieldErr("lines", "weights are kilos, such as 120.5.")
				}
				count++
				sent, got = sent+was, got+int64(g)
				if g > 0 {
					m.grams, m.sacks = int64(g), l.Sacks
					out = append(out, m)
				}
			}
			if count != len(in.Lines) {
				return nil, 0, 0, httpx.FieldErr("lines", "give each line of the transfer once.")
			}
			return out, sent, got, rows.Err()
		})
}

type MillLine struct {
	GradeID *uuid.UUID `json:"grade_id"`
	Kg      string     `json:"kg" binding:"required,max=20"`
	Sacks   int        `json:"sacks" binding:"gte=0,lte=100000"`
}

type MillingInput struct {
	ID         uuid.UUID `json:"id" binding:"required"`
	FacilityID uuid.UUID `json:"facility_id" binding:"required"`
	Note       string    `json:"note" binding:"max=300"`
	// Parchment is what went into the mill, by the category it is held in; Green what came out, each
	// by one of the mill's screens.
	Parchment []MillLine `json:"parchment" binding:"required,min=1,max=30,dive"`
	Green     []MillLine `json:"green" binding:"required,min=1,max=30,dive"`
}

// Mill records parchment turned into green coffee. It cannot use more parchment than is held, nor
// give more green coffee than the parchment that went in; the rest is husk and loss.
func (s *Service) Mill(ctx context.Context, p *authz.Principal, in MillingInput, requestID string) (*Document, error) {
	return s.record(ctx, p, in.FacilityID, in.ID, requestID, "milling", in.Note, nil, in,
		func(ctx context.Context, tx pgx.Tx) ([]movement, int64, int64, error) {
			var out []movement
			var used, made int64
			read := func(field string, list []MillLine, form string, sign int64) error {
				seen := map[uuid.UUID]bool{}
				for i, l := range list {
					at := fmt.Sprintf("%s[%d]", field, i)
					var grade uuid.UUID
					if l.GradeID != nil {
						grade = *l.GradeID
					}
					if seen[grade] {
						return httpx.FieldErr(at+".grade_id", "this grade is given twice.")
					}
					seen[grade] = true
					g, err := money.ParseWeight(l.Kg)
					if err != nil || g <= 0 {
						return httpx.FieldErr(at+".kg", "must be more than zero.")
					}
					if form == "green" {
						var ok bool
						if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coffee_grades WHERE id = $1 AND organization_id = $2
							AND is_screen AND status = 'active')`, grade, p.OrgID).Scan(&ok); err != nil {
							return err
						}
						if !ok {
							return httpx.FieldErr(at+".grade_id", "choose a screen of the dry mill.")
						}
						made += int64(g)
					} else {
						var held int64
						var sacks int
						if err := tx.QueryRow(ctx, `SELECT COALESCE(round(sum(kg_delta) * 1000), 0)::bigint, COALESCE(sum(sacks_delta), 0)::int
							FROM stock_movements WHERE organization_id = $1 AND facility_id = $2 AND coffee_form = 'dry_parchment'
							AND grade_id IS NOT DISTINCT FROM $3`, p.OrgID, in.FacilityID, l.GradeID).Scan(&held, &sacks); err != nil {
							return err
						}
						if int64(g) > held {
							return httpx.Conflict("not_enough_stock", fmt.Sprintf("Only %s kg of this parchment is held.", money.Grams(held)))
						}
						if l.Sacks > max(sacks, 0) {
							return httpx.Conflict("not_enough_sacks", fmt.Sprintf("Only %d sacks of this parchment are held.", sacks))
						}
						used += int64(g)
					}
					out = append(out, movement{grade: l.GradeID, form: form, grams: sign * int64(g), sacks: int(sign) * l.Sacks})
				}
				return nil
			}
			if err := read("parchment", in.Parchment, "dry_parchment", -1); err != nil {
				return nil, 0, 0, err
			}
			if err := read("green", in.Green, "green", 1); err != nil {
				return nil, 0, 0, err
			}
			if made > used {
				return nil, 0, 0, httpx.FieldErr("green", "the green coffee cannot weigh more than the parchment it came from.")
			}
			return out, used, made, nil
		})
}

// record saves one document and its movements. Sending the same id again returns what was saved.
func (s *Service) record(ctx context.Context, p *authz.Principal, facility, id uuid.UUID, requestID, kind, note string,
	request *uuid.UUID, data any, work func(context.Context, pgx.Tx) ([]movement, int64, int64, error)) (*Document, error) {
	var out Mill
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := check(ctx, tx, p, facility, permRecord, true); err != nil {
			return err
		}
		if err := documents(ctx, tx, p.OrgID, facility, &id, &out); err != nil || len(out.Documents) > 0 {
			return err
		}
		moves, input, output, err := work(ctx, tx)
		if err != nil {
			return err
		}
		var text *string
		if n := strings.TrimSpace(note); n != "" {
			text = &n
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO dry_mill_documents (id, organization_id, facility_id, kind, request_id, input_kg, output_kg, note, recorded_by)
			 VALUES ($1, $2, $3, $4, $5, $6::numeric / 1000, $7::numeric / 1000, $8, $9)`,
			id, p.OrgID, facility, kind, request, input, output, text, p.UserID); err != nil {
			return err
		}
		movementKind := map[string]string{"receipt": "in", "milling": "convert"}[kind]
		for i, m := range moves {
			if _, err := tx.Exec(ctx,
				`INSERT INTO stock_movements (id, organization_id, facility_id, document_id, line_no, kind, grade_id, coffee_form,
				                              kg_delta, sacks_delta, note, moved_by)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric / 1000, $10, $11, $12)`,
				ids.New(), p.OrgID, facility, id, i+1, movementKind, m.grade, m.form, m.grams, m.sacks, text, p.UserID); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "drymill." + kind,
			EntityType: "facility", EntityID: facility, Data: data, RequestID: requestID}); err != nil {
			return err
		}
		return documents(ctx, tx, p.OrgID, facility, &id, &out)
	})
	if err != nil {
		return nil, err
	}
	if len(out.Documents) == 0 {
		return nil, httpx.Conflict("id_in_use", "That id belongs to another record.")
	}
	return &out.Documents[0], nil
}

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) RegisterTenant(r gin.IRoutes) {
	r.GET("/dry-mill", httpx.Handle(h.read))
	r.POST("/dry-mill/receipts", httpx.Handle(h.receive))
	r.POST("/dry-mill/millings", httpx.Handle(h.mill))
	r.GET("/dry-mill/screens", httpx.Handle(h.screens))
	r.POST("/dry-mill/screens", httpx.Handle(h.addScreen))
	r.PATCH("/dry-mill/screens/:id", httpx.Handle(h.updateScreen))
	h.registerService(r)
	h.registerCorrections(r)
}

func (h *Handler) read(c *gin.Context) error {
	facility, err := uuid.Parse(c.Query("facility_id"))
	if err != nil {
		return httpx.FieldErr("facility_id", "Choose a dry mill.")
	}
	res, err := h.svc.Read(c.Request.Context(), authz.From(c), facility)
	if err != nil {
		return err
	}
	c.JSON(http.StatusOK, res)
	return nil
}

func (h *Handler) receive(c *gin.Context) error {
	var in ReceiptInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Receive(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}

func (h *Handler) mill(c *gin.Context) error {
	var in MillingInput
	if err := httpx.BindJSON(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Mill(c.Request.Context(), authz.From(c), in, httpx.RequestID(c))
	if err != nil {
		return err
	}
	c.JSON(http.StatusCreated, res)
	return nil
}
