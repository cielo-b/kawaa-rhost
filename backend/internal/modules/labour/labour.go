// Package labour keeps the daily workers of a washing station: who is on the
// register, who worked each day, what they are owed and what was paid.
//
// Every row belongs to one station, and every permission is checked at that
// station (Grants.HasAt), so a clerk at one station sees nothing of another.
// Anything a phone sends carries its own id, so a retry on a bad connection
// changes nothing the second time: the same worker, the same payment.
package labour

import (
	"context"
	"errors"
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
	"kawaa/internal/platform/ledger"
	"kawaa/internal/platform/money"
)

const dateLayout = "2006-01-02"

type Meta struct{ RequestID string }

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// need checks perm at the station, where it was granted.
func need(p *authz.Principal, perm string, station uuid.UUID) error {
	if !p.Grants.HasAt(perm, station) {
		return httpx.Forbidden("permission_denied", "You do not have permission to perform this action.")
	}
	return nil
}

func parseDate(field, raw string) (time.Time, error) {
	d, err := time.Parse(dateLayout, raw)
	if err != nil {
		return d, httpx.FieldErr(field, "must be a date such as 2026-11-26.")
	}
	return d, nil
}

func parseRate(field, raw string) (money.Cents, error) {
	c, err := money.ParseAmount(raw)
	if err != nil {
		return 0, httpx.FieldErr(field, err.Error())
	}
	return c, nil
}

func currency(ctx context.Context, tx pgx.Tx, orgID uuid.UUID) (string, error) {
	var c string
	err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, orgID).Scan(&c)
	return c, err
}

// stationOf reports that a facility is a washing station of this organization.
func stationOf(ctx context.Context, tx pgx.Tx, orgID, facilityID uuid.UUID) error {
	var kind string
	err := tx.QueryRow(ctx, `SELECT type FROM facilities WHERE id = $1 AND organization_id = $2`, facilityID, orgID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr("facility_id", "No such facility.")
	}
	if err != nil {
		return err
	}
	if kind != "washing_station" {
		return httpx.FieldErr("facility_id", "Daily workers belong to a washing station.")
	}
	return nil
}

// ---------------------------------------------------------------------------
// The register
// ---------------------------------------------------------------------------

type Worker struct {
	ID         uuid.UUID `json:"id"`
	FacilityID uuid.UUID `json:"facility_id"`
	FullName   string    `json:"full_name"`
	Phone      *string   `json:"phone"`
	Task       *string   `json:"task"`
	DailyRate  string    `json:"daily_rate"`
	Status     string    `json:"status"`
}

const workerColumns = `id, facility_id, full_name, phone, task, daily_rate::text, status`

type WorkerInput struct {
	ID         *uuid.UUID `json:"id"`
	FacilityID uuid.UUID  `json:"facility_id" binding:"required"`
	FullName   string     `json:"full_name" binding:"required,max=120"`
	Phone      string     `json:"phone" binding:"omitempty,max=30"`
	Task       string     `json:"task" binding:"omitempty,max=60"`
	DailyRate  string     `json:"daily_rate" binding:"required"`
}

func (s *Service) CreateWorker(ctx context.Context, p *authz.Principal, in WorkerInput, m Meta) (Worker, error) {
	if err := need(p, "labour.worker.manage", in.FacilityID); err != nil {
		return Worker{}, err
	}
	rate, err := parseRate("daily_rate", in.DailyRate)
	if err != nil {
		return Worker{}, err
	}
	name := strings.TrimSpace(in.FullName)
	if name == "" {
		return Worker{}, httpx.FieldErr("full_name", "is required.")
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var w Worker
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := stationOf(ctx, tx, p.OrgID, in.FacilityID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx,
			`INSERT INTO labour_workers (id, organization_id, facility_id, full_name, phone, task, daily_rate, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8) ON CONFLICT (id) DO NOTHING`,
			id, p.OrgID, in.FacilityID, name, db.NullString(strings.TrimSpace(in.Phone)),
			db.NullString(strings.TrimSpace(in.Task)), rate.String(), p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "labour.worker.create",
				EntityType: "labour_worker", EntityID: id, RequestID: m.RequestID,
				Data: map[string]any{"facility_id": in.FacilityID, "daily_rate": rate.String()}}); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `SELECT `+workerColumns+` FROM labour_workers WHERE id = $1 AND organization_id = $2`, id, p.OrgID).
			Scan(&w.ID, &w.FacilityID, &w.FullName, &w.Phone, &w.Task, &w.DailyRate, &w.Status)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return w, httpx.ErrNotFound
	}
	return w, err
}

type WorkerUpdate struct {
	FullName  *string `json:"full_name" binding:"omitempty,max=120"`
	Phone     *string `json:"phone" binding:"omitempty,max=30"`
	Task      *string `json:"task" binding:"omitempty,max=60"`
	DailyRate *string `json:"daily_rate"`
	Status    *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

func (s *Service) UpdateWorker(ctx context.Context, p *authz.Principal, id uuid.UUID, in WorkerUpdate, m Meta) (Worker, error) {
	var w Worker
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT facility_id FROM labour_workers WHERE id = $1 AND organization_id = $2 FOR UPDATE`, id, p.OrgID).Scan(&facility); err != nil {
			return err
		}
		if err := need(p, "labour.worker.manage", facility); err != nil {
			return err
		}
		var rate any
		if in.DailyRate != nil {
			// The rate is the manager's: a clerk adds people, they do not pay themselves more.
			if err := need(p, "labour.rate.set", facility); err != nil {
				return err
			}
			c, err := parseRate("daily_rate", *in.DailyRate)
			if err != nil {
				return err
			}
			rate = c.String()
		}
		trim := func(v *string) any {
			if v == nil {
				return nil
			}
			return strings.TrimSpace(*v)
		}
		if in.FullName != nil && strings.TrimSpace(*in.FullName) == "" {
			return httpx.FieldErr("full_name", "cannot be empty.")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE labour_workers SET
			   full_name = COALESCE($3, full_name),
			   phone = CASE WHEN $4::text IS NULL THEN phone ELSE NULLIF($4, '') END,
			   task = CASE WHEN $5::text IS NULL THEN task ELSE NULLIF($5, '') END,
			   daily_rate = COALESCE($6::numeric, daily_rate),
			   status = COALESCE($7, status), updated_at = now()
			 WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID, trim(in.FullName), trim(in.Phone), trim(in.Task), rate, in.Status); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "labour.worker.update",
			EntityType: "labour_worker", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"daily_rate": in.DailyRate, "status": in.Status}}); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT `+workerColumns+` FROM labour_workers WHERE id = $1`, id).
			Scan(&w.ID, &w.FacilityID, &w.FullName, &w.Phone, &w.Task, &w.DailyRate, &w.Status)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return w, httpx.ErrNotFound
	}
	return w, err
}

func (s *Service) ListWorkers(ctx context.Context, p *authz.Principal, facility uuid.UUID, status string) ([]Worker, error) {
	if err := need(p, "labour.read", facility); err != nil {
		return nil, err
	}
	var out []Worker
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT `+workerColumns+` FROM labour_workers
			  WHERE organization_id = $1 AND facility_id = $2 AND ($3 = '' OR status = $3)
			  ORDER BY status, lower(full_name)`, p.OrgID, facility, status)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Worker])
		return err
	})
	if out == nil {
		out = []Worker{}
	}
	return out, err
}

// ---------------------------------------------------------------------------
// A day's attendance
// ---------------------------------------------------------------------------

type Attendance struct {
	ID        uuid.UUID  `json:"id"`
	DayPart   string     `json:"day_part"`
	Task      *string    `json:"task"`
	Rate      string     `json:"rate"`
	Amount    string     `json:"amount"`
	PaymentID *uuid.UUID `json:"payment_id"`
}

type DayRow struct {
	WorkerID   uuid.UUID   `json:"worker_id"`
	FullName   string      `json:"full_name"`
	Task       *string     `json:"task"`
	DailyRate  string      `json:"daily_rate"`
	Attendance *Attendance `json:"attendance"`
}

type Day struct {
	FacilityID uuid.UUID `json:"facility_id"`
	WorkDate   string    `json:"work_date"`
	Closed     bool      `json:"closed"`
	Rows       []DayRow  `json:"rows"`
	Present    int       `json:"present"`
	Total      string    `json:"total"`
}

// Sheet is the page a clerk ticks: every active worker of the station, with the
// day's attendance beside each. A worker made inactive still shows on a day they worked.
func (s *Service) Sheet(ctx context.Context, p *authz.Principal, facility uuid.UUID, date string) (Day, error) {
	if err := need(p, "labour.read", facility); err != nil {
		return Day{}, err
	}
	d, err := parseDate("date", date)
	if err != nil {
		return Day{}, err
	}
	day := Day{FacilityID: facility, WorkDate: d.Format(dateLayout), Rows: []DayRow{}}
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM labour_day_closures WHERE facility_id = $1 AND work_date = $2)`, facility, d).Scan(&day.Closed); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT w.id, w.full_name, w.task, w.daily_rate::text,
			        a.id, a.day_part, a.task, a.rate::text, a.amount::text, a.payment_id
			   FROM labour_workers w
			   LEFT JOIN labour_attendance a ON a.worker_id = w.id AND a.work_date = $3
			  WHERE w.organization_id = $1 AND w.facility_id = $2 AND (w.status = 'active' OR a.id IS NOT NULL)
			  ORDER BY lower(w.full_name)`, p.OrgID, facility, d)
		if err != nil {
			return err
		}
		defer rows.Close()
		var total money.Cents
		for rows.Next() {
			var r DayRow
			var aID, aPay *uuid.UUID
			var part, task, rate, amount *string
			if err := rows.Scan(&r.WorkerID, &r.FullName, &r.Task, &r.DailyRate, &aID, &part, &task, &rate, &amount, &aPay); err != nil {
				return err
			}
			if aID != nil {
				r.Attendance = &Attendance{ID: *aID, DayPart: *part, Task: task, Rate: *rate, Amount: *amount, PaymentID: aPay}
				c, err := money.ParseAmount(*amount)
				if err != nil {
					return err
				}
				total += c
				day.Present++
			}
			day.Rows = append(day.Rows, r)
		}
		day.Total = total.String()
		return rows.Err()
	})
	return day, err
}

type AttendanceInput struct {
	ID       *uuid.UUID `json:"id"`
	WorkerID uuid.UUID  `json:"worker_id" binding:"required"`
	WorkDate string     `json:"work_date" binding:"required"`
	// none takes a day back, until it is paid.
	DayPart string  `json:"day_part" binding:"required,oneof=full half none"`
	Task    *string `json:"task" binding:"omitempty,max=60"`
	Rate    *string `json:"rate"`
}

// Record sets one worker's day. It is a set, not an add, so tapping twice or
// sending it again leaves one row.
func (s *Service) Record(ctx context.Context, p *authz.Principal, in AttendanceInput, m Meta) (*Attendance, error) {
	d, err := parseDate("work_date", in.WorkDate)
	if err != nil {
		return nil, err
	}
	if d.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return nil, httpx.FieldErr("work_date", "cannot be in the future.")
	}
	var out *Attendance
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility uuid.UUID
		var rate, status string
		var usual *string
		if err := tx.QueryRow(ctx,
			`SELECT facility_id, daily_rate::text, status, task FROM labour_workers WHERE id = $1 AND organization_id = $2`,
			in.WorkerID, p.OrgID).Scan(&facility, &rate, &status, &usual); err != nil {
			return err
		}
		if err := need(p, "labour.attendance.record", facility); err != nil {
			return err
		}
		var closed bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM labour_day_closures WHERE facility_id = $1 AND work_date = $2)`, facility, d).Scan(&closed); err != nil {
			return err
		}
		if closed {
			return httpx.Conflict("day_closed", "This day is closed. A manager can reopen it.")
		}
		var existingID, paidWith *uuid.UUID
		var existingRate *string
		err := tx.QueryRow(ctx,
			`SELECT id, payment_id, rate::text FROM labour_attendance WHERE worker_id = $1 AND work_date = $2 FOR UPDATE`,
			in.WorkerID, d).Scan(&existingID, &paidWith, &existingRate)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if paidWith != nil {
			return httpx.Conflict("day_paid", "This day has been paid and can no longer be changed.")
		}
		if in.DayPart == "none" {
			if existingID == nil {
				return nil
			}
			if _, err := tx.Exec(ctx, `DELETE FROM labour_attendance WHERE id = $1`, *existingID); err != nil {
				return err
			}
			return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "labour.attendance.remove",
				EntityType: "labour_attendance", EntityID: *existingID, RequestID: m.RequestID,
				Data: map[string]any{"worker_id": in.WorkerID, "work_date": d.Format(dateLayout)}})
		}
		if status != "active" && existingID == nil {
			return httpx.Conflict("worker_inactive", "This worker is no longer on the register.")
		}
		// The rate is the worker's usual one, unless a manager sets another for the day,
		// and a day already recorded keeps the rate it was recorded at.
		if existingRate != nil {
			rate = *existingRate
		}
		if in.Rate != nil {
			if err := need(p, "labour.rate.set", facility); err != nil {
				return err
			}
			c, err := parseRate("rate", *in.Rate)
			if err != nil {
				return err
			}
			rate = c.String()
		}
		cents, err := money.ParseAmount(rate)
		if err != nil {
			return err
		}
		amount := cents
		if in.DayPart == "half" {
			cur, err := currency(ctx, tx, p.OrgID)
			if err != nil {
				return err
			}
			amount = money.Percent(cents, 5000, cur)
		}
		task := usual
		if in.Task != nil {
			t := strings.TrimSpace(*in.Task)
			task = &t
			if t == "" {
				task = nil
			}
		}
		id := ids.New()
		switch {
		case existingID != nil:
			id = *existingID
		case in.ID != nil:
			id = *in.ID
		}
		var a Attendance
		if err := tx.QueryRow(ctx,
			`INSERT INTO labour_attendance (id, organization_id, facility_id, worker_id, work_date, day_part, task, rate, amount, recorded_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10)
			 ON CONFLICT (worker_id, work_date) DO UPDATE
			   SET day_part = EXCLUDED.day_part, task = EXCLUDED.task, rate = EXCLUDED.rate, amount = EXCLUDED.amount,
			       recorded_by = EXCLUDED.recorded_by, recorded_at = now()
			   WHERE labour_attendance.payment_id IS NULL
			 RETURNING id, day_part, task, rate::text, amount::text, payment_id`,
			id, p.OrgID, facility, in.WorkerID, d, in.DayPart, task, rate, amount.String(), p.UserID).
			Scan(&a.ID, &a.DayPart, &a.Task, &a.Rate, &a.Amount, &a.PaymentID); err != nil {
			return err
		}
		out = &a
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "labour.attendance.record",
			EntityType: "labour_attendance", EntityID: a.ID, RequestID: m.RequestID,
			Data: map[string]any{"worker_id": in.WorkerID, "work_date": d.Format(dateLayout), "day_part": in.DayPart, "rate": rate}})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return out, err
}

type DayInput struct {
	FacilityID uuid.UUID `json:"facility_id" binding:"required"`
	WorkDate   string    `json:"work_date" binding:"required"`
	Reason     string    `json:"reason" binding:"omitempty,max=300"`
}

// Close locks a day once a manager has looked at it.
func (s *Service) Close(ctx context.Context, p *authz.Principal, in DayInput, m Meta) error {
	return s.setClosed(ctx, p, in, m, true)
}

// Reopen unlocks it again, and says why.
func (s *Service) Reopen(ctx context.Context, p *authz.Principal, in DayInput, m Meta) error {
	if strings.TrimSpace(in.Reason) == "" {
		return httpx.FieldErr("reason", "is required to reopen a day.")
	}
	return s.setClosed(ctx, p, in, m, false)
}

func (s *Service) setClosed(ctx context.Context, p *authz.Principal, in DayInput, m Meta, closed bool) error {
	if err := need(p, "labour.close", in.FacilityID); err != nil {
		return err
	}
	d, err := parseDate("work_date", in.WorkDate)
	if err != nil {
		return err
	}
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := stationOf(ctx, tx, p.OrgID, in.FacilityID); err != nil {
			return err
		}
		action := "labour.day.reopen"
		var tag int64
		if closed {
			action = "labour.day.close"
			t, err := tx.Exec(ctx,
				`INSERT INTO labour_day_closures (organization_id, facility_id, work_date, closed_by) VALUES ($1, $2, $3, $4)
				 ON CONFLICT DO NOTHING`, p.OrgID, in.FacilityID, d, p.UserID)
			if err != nil {
				return err
			}
			tag = t.RowsAffected()
		} else {
			t, err := tx.Exec(ctx, `DELETE FROM labour_day_closures WHERE facility_id = $1 AND work_date = $2`, in.FacilityID, d)
			if err != nil {
				return err
			}
			tag = t.RowsAffected()
		}
		if tag == 0 {
			return nil // already so: a retry
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action,
			EntityType: "facility", EntityID: in.FacilityID, RequestID: m.RequestID,
			Data: map[string]any{"work_date": d.Format(dateLayout), "reason": strings.TrimSpace(in.Reason)}})
	})
}

// ---------------------------------------------------------------------------
// Owed and paid
// ---------------------------------------------------------------------------

type Owed struct {
	WorkerID uuid.UUID `json:"worker_id"`
	FullName string    `json:"full_name"`
	Days     int       `json:"days"`
	Oldest   string    `json:"oldest_date"`
	Amount   string    `json:"amount"`
}

// Owed lists who is still to be paid, and for how many days.
func (s *Service) Owed(ctx context.Context, p *authz.Principal, facility uuid.UUID) ([]Owed, error) {
	if err := need(p, "labour.read", facility); err != nil {
		return nil, err
	}
	out := []Owed{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT w.id, w.full_name, count(*)::int, min(a.work_date)::text, sum(a.amount)::text
			   FROM labour_attendance a JOIN labour_workers w ON w.id = a.worker_id
			  WHERE a.organization_id = $1 AND a.facility_id = $2 AND a.payment_id IS NULL
			  GROUP BY w.id, w.full_name ORDER BY min(a.work_date), lower(w.full_name)`, p.OrgID, facility)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Owed])
		return err
	})
	if out == nil {
		out = []Owed{}
	}
	return out, err
}

type Payment struct {
	ID         uuid.UUID `json:"id"`
	FacilityID uuid.UUID `json:"facility_id"`
	WorkerID   uuid.UUID `json:"worker_id"`
	WorkerName string    `json:"worker_name"`
	Amount     string    `json:"amount"`
	Method     string    `json:"method"`
	Reference  *string   `json:"reference"`
	Days       int       `json:"days"`
	PaidAt     time.Time `json:"paid_at"`
}

type PaymentInput struct {
	ID       *uuid.UUID `json:"id"`
	WorkerID uuid.UUID  `json:"worker_id" binding:"required"`
	Method   string     `json:"method" binding:"required,oneof=cash mobile_money"`
	// Reference is the mobile money transaction, when the person has it to hand.
	Reference string `json:"reference" binding:"omitempty,max=60"`
	// Through limits the payment to days up to and including this date.
	Through *string `json:"through"`
}

const paymentColumns = `p.id, p.facility_id, p.worker_id, w.full_name, p.amount::text, p.method, p.reference,
	(SELECT count(*)::int FROM labour_attendance a WHERE a.payment_id = p.id), p.paid_at`

// Pay pays a worker for every unpaid day, in one handing over. Sending it again
// with the same id returns the payment already made.
func (s *Service) Pay(ctx context.Context, p *authz.Principal, in PaymentInput, m Meta) (Payment, error) {
	var through *time.Time
	if in.Through != nil {
		t, err := parseDate("through", *in.Through)
		if err != nil {
			return Payment{}, err
		}
		through = &t
	}
	id := ids.New()
	if in.ID != nil {
		id = *in.ID
	}
	var out Payment
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var facility uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT facility_id FROM labour_workers WHERE id = $1 AND organization_id = $2 FOR UPDATE`,
			in.WorkerID, p.OrgID).Scan(&facility); err != nil {
			return err
		}
		if err := need(p, "labour.pay", facility); err != nil {
			return err
		}
		read := func() error {
			return tx.QueryRow(ctx,
				`SELECT `+paymentColumns+` FROM labour_payments p JOIN labour_workers w ON w.id = p.worker_id WHERE p.id = $1 AND p.worker_id = $2`,
				id, in.WorkerID).Scan(&out.ID, &out.FacilityID, &out.WorkerID, &out.WorkerName, &out.Amount, &out.Method, &out.Reference, &out.Days, &out.PaidAt)
		}
		if err := read(); err == nil {
			return nil // the same payment, sent again
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var total string
		var days int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(amount), 0)::text, count(*)::int FROM labour_attendance
			  WHERE worker_id = $1 AND payment_id IS NULL AND ($2::date IS NULL OR work_date <= $2)`,
			in.WorkerID, through).Scan(&total, &days); err != nil {
			return err
		}
		if days == 0 {
			return httpx.Conflict("nothing_owed", "This worker is owed nothing.")
		}
		if amount, err := money.ParseAmount(total); err != nil || amount == 0 {
			return httpx.Conflict("nothing_owed", "This worker is owed nothing.")
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO labour_payments (id, organization_id, facility_id, worker_id, amount, method, reference, paid_by)
			 VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)`,
			id, p.OrgID, facility, in.WorkerID, total, in.Method, db.NullString(strings.TrimSpace(in.Reference)), p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE labour_attendance SET payment_id = $1
			  WHERE worker_id = $2 AND payment_id IS NULL AND ($3::date IS NULL OR work_date <= $3)`,
			id, in.WorkerID, through); err != nil {
			return err
		}
		// The books: the labour is a cost of the coffee, paid from cash or mobile money.
		paid, err := money.ParseAmount(total)
		if err != nil {
			return err
		}
		labour, err := ledger.Account(ctx, tx, p.OrgID, ledger.Labour)
		if err != nil {
			return err
		}
		from := ledger.Cash
		if in.Method == "mobile_money" {
			from = ledger.MobileMoney
		}
		fromAccount, err := ledger.Account(ctx, tx, p.OrgID, from)
		if err != nil {
			return err
		}
		if _, err := ledger.Post(ctx, tx, ledger.Entry{OrgID: p.OrgID, FacilityID: facility, Date: time.Now().UTC().Truncate(24 * time.Hour),
			Memo: "Daily workers paid", SourceType: "labour_payment", SourceID: id, ActorID: p.UserID,
			Lines: []ledger.Line{{AccountID: labour, Debit: paid}, {AccountID: fromAccount, Credit: paid}}}); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "labour.payment.create",
			EntityType: "labour_payment", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"worker_id": in.WorkerID, "amount": total, "method": in.Method, "days": days}}); err != nil {
			return err
		}
		return read()
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpx.ErrNotFound
	}
	return out, err
}

// Payments lists what was paid at a station between two dates, newest first.
func (s *Service) Payments(ctx context.Context, p *authz.Principal, facility uuid.UUID, from, to *time.Time, page httpx.Page) (httpx.List[Payment], error) {
	if err := need(p, "labour.read", facility); err != nil {
		return httpx.List[Payment]{}, err
	}
	var items []Payment
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT `+paymentColumns+` FROM labour_payments p JOIN labour_workers w ON w.id = p.worker_id
			  WHERE p.organization_id = $1 AND p.facility_id = $2
			    AND ($3::date IS NULL OR p.paid_at >= $3) AND ($4::date IS NULL OR p.paid_at < $4::date + 1)
			    AND ($5::uuid IS NULL OR p.id < $5)
			  ORDER BY p.id DESC LIMIT $6`, p.OrgID, facility, from, to, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Payment])
		return err
	})
	return httpx.NewList(items, page.Limit, func(x Payment) uuid.UUID { return x.ID }), err
}

// ---------------------------------------------------------------------------
// What labour cost
// ---------------------------------------------------------------------------

type DayCost struct {
	WorkDate string `json:"work_date"`
	Workers  int    `json:"workers"`
	Cost     string `json:"cost"`
	Closed   bool   `json:"closed"`
}

type TaskCost struct {
	Task       *string `json:"task"`
	WorkerDays int     `json:"worker_days"`
	Cost       string  `json:"cost"`
}

type Report struct {
	FacilityID uuid.UUID `json:"facility_id"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Cost       string    `json:"cost"`
	Paid       string    `json:"paid"`
	Owed       string    `json:"owed"`
	// ReceivedKg is the coffee the station weighed in over the same days, and
	// CostPerKg the labour cost spread over it (null while nothing was weighed).
	ReceivedKg string     `json:"received_kg"`
	CostPerKg  *string    `json:"cost_per_kg"`
	Days       []DayCost  `json:"days"`
	Tasks      []TaskCost `json:"tasks"`
}

func (s *Service) Report(ctx context.Context, p *authz.Principal, facility uuid.UUID, from, to string) (Report, error) {
	if err := need(p, "labour.read", facility); err != nil {
		return Report{}, err
	}
	f, err := parseDate("from", from)
	if err != nil {
		return Report{}, err
	}
	t, err := parseDate("to", to)
	if err != nil {
		return Report{}, err
	}
	if t.Before(f) || t.Sub(f) > 366*24*time.Hour {
		return Report{}, httpx.FieldErr("to", "must be on or after from, within a year.")
	}
	r := Report{FacilityID: facility, From: f.Format(dateLayout), To: t.Format(dateLayout), Days: []DayCost{}, Tasks: []TaskCost{}}
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(amount), 0)::text, COALESCE(sum(amount) FILTER (WHERE payment_id IS NOT NULL), 0)::text,
			        COALESCE(sum(amount) FILTER (WHERE payment_id IS NULL), 0)::text
			   FROM labour_attendance WHERE organization_id = $1 AND facility_id = $2 AND work_date BETWEEN $3 AND $4`,
			p.OrgID, facility, f, t).Scan(&r.Cost, &r.Paid, &r.Owed); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(sum(received_kg), 0)::numeric(14,3)::text FROM dispatches
			  WHERE organization_id = $1 AND to_facility_id = $2 AND status = 'received'
			    AND (received_at AT TIME ZONE 'UTC')::date BETWEEN $3 AND $4`, p.OrgID, facility, f, t).Scan(&r.ReceivedKg); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT CASE WHEN $2::numeric > 0 THEN round($1::numeric / $2::numeric, 2)::text END`, r.Cost, r.ReceivedKg).Scan(&r.CostPerKg); err != nil {
			return err
		}
		days, err := tx.Query(ctx,
			`SELECT a.work_date::text, count(*)::int, sum(a.amount)::text,
			        EXISTS (SELECT 1 FROM labour_day_closures c WHERE c.facility_id = a.facility_id AND c.work_date = a.work_date)
			   FROM labour_attendance a WHERE a.organization_id = $1 AND a.facility_id = $2 AND a.work_date BETWEEN $3 AND $4
			  GROUP BY a.facility_id, a.work_date ORDER BY a.work_date DESC`, p.OrgID, facility, f, t)
		if err != nil {
			return err
		}
		if r.Days, err = pgx.CollectRows(days, pgx.RowToStructByPos[DayCost]); err != nil {
			return err
		}
		tasks, err := tx.Query(ctx,
			`SELECT task, count(*)::int, sum(amount)::text FROM labour_attendance
			  WHERE organization_id = $1 AND facility_id = $2 AND work_date BETWEEN $3 AND $4
			  GROUP BY task ORDER BY sum(amount) DESC, task`, p.OrgID, facility, f, t)
		if err != nil {
			return err
		}
		r.Tasks, err = pgx.CollectRows(tasks, pgx.RowToStructByPos[TaskCost])
		return err
	})
	if r.Days == nil {
		r.Days = []DayCost{}
	}
	if r.Tasks == nil {
		r.Tasks = []TaskCost{}
	}
	return r, err
}

// ---------------------------------------------------------------------------
// Attendance over a range
// ---------------------------------------------------------------------------

type AttendanceRow struct {
	ID        uuid.UUID  `json:"id"`
	WorkerID  uuid.UUID  `json:"worker_id"`
	WorkDate  string     `json:"work_date"`
	DayPart   string     `json:"day_part"`
	Task      *string    `json:"task"`
	Rate      string     `json:"rate"`
	Amount    string     `json:"amount"`
	PaymentID *uuid.UUID `json:"payment_id"`
}

type AttendanceRange struct {
	FacilityID  uuid.UUID       `json:"facility_id"`
	From        string          `json:"from"`
	To          string          `json:"to"`
	Items       []AttendanceRow `json:"items"`
	ClosedDates []string        `json:"closed_dates"`
}

// Range is every worker's attendance between two dates, and with includeUnpaid
// also every older day still unpaid, so a phone can show a week and work out who is
// owed what with no connection. It is what the week sheet and the offline copy read.
func (s *Service) Range(ctx context.Context, p *authz.Principal, facility uuid.UUID, from, to string, includeUnpaid bool) (AttendanceRange, error) {
	if err := need(p, "labour.read", facility); err != nil {
		return AttendanceRange{}, err
	}
	f, err := parseDate("from", from)
	if err != nil {
		return AttendanceRange{}, err
	}
	t, err := parseDate("to", to)
	if err != nil {
		return AttendanceRange{}, err
	}
	if t.Before(f) || t.Sub(f) > 92*24*time.Hour {
		return AttendanceRange{}, httpx.FieldErr("to", "must be on or after from, within 92 days.")
	}
	out := AttendanceRange{FacilityID: facility, From: f.Format(dateLayout), To: t.Format(dateLayout), Items: []AttendanceRow{}, ClosedDates: []string{}}
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT id, worker_id, work_date::text, day_part, task, rate::text, amount::text, payment_id
			   FROM labour_attendance
			  WHERE organization_id = $1 AND facility_id = $2
			    AND (work_date BETWEEN $3 AND $4 OR ($5 AND payment_id IS NULL))
			  ORDER BY work_date, id`, p.OrgID, facility, f, t, includeUnpaid)
		if err != nil {
			return err
		}
		if out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AttendanceRow]); err != nil {
			return err
		}
		closed, err := tx.Query(ctx,
			`SELECT work_date::text FROM labour_day_closures WHERE facility_id = $1 AND work_date BETWEEN $2 AND $3 ORDER BY work_date`,
			facility, f, t)
		if err != nil {
			return err
		}
		out.ClosedDates, err = pgx.CollectRows(closed, pgx.RowTo[string])
		return err
	})
	if out.Items == nil {
		out.Items = []AttendanceRow{}
	}
	if out.ClosedDates == nil {
		out.ClosedDates = []string{}
	}
	return out, err
}
