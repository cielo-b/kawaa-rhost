// Package sessions manages coffee buying sessions (seasons) and the opening
// and closing of their collection sites.
//
// Lifecycle: draft -> open -> closing_pending -> closed (-> second_payment_settled
// -> archived in later milestones). A closed or closing session can be reopened
// with a reason. Every transition is recorded in session_events.
package sessions

import (
	"context"
	"errors"
	"fmt"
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
)

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Meta struct{ RequestID string }

type Site struct {
	FacilityID   uuid.UUID  `json:"facility_id"`
	FacilityCode string     `json:"facility_code"`
	FacilityName string     `json:"facility_name"`
	Status       string     `json:"status"` // pending | open | closed
	OpenedAt     *time.Time `json:"opened_at"`
	ClosedAt     *time.Time `json:"closed_at"`
}

type Event struct {
	Event      string     `json:"event"`
	FacilityID *uuid.UUID `json:"facility_id"`
	Reason     *string    `json:"reason"`
	ActorID    *uuid.UUID `json:"actor_id"`
	OccurredAt time.Time  `json:"occurred_at"`
}

type Session struct {
	ID               uuid.UUID  `json:"id"`
	Code             string     `json:"code"`
	Name             string     `json:"name"`
	Currency         string     `json:"currency"`
	StartsOn         string     `json:"starts_on"`
	EndsOn           string     `json:"ends_on"`
	Status           string     `json:"status"`
	Notes            *string    `json:"notes"`
	ReopenCount      int        `json:"reopen_count"`
	OpenedAt         *time.Time `json:"opened_at"`
	ClosingStartedAt *time.Time `json:"closing_started_at"`
	ClosedAt         *time.Time `json:"closed_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	Sites            []Site     `json:"sites"`
	Events           []Event    `json:"events,omitempty"` // detail only
}

type CreateInput struct {
	Code        string      `json:"code" binding:"required,max=32"`
	Name        string      `json:"name" binding:"required,max=200"`
	Currency    string      `json:"currency" binding:"omitempty,len=3"`
	StartsOn    string      `json:"starts_on" binding:"required,datetime=2006-01-02"`
	EndsOn      string      `json:"ends_on" binding:"required,datetime=2006-01-02"`
	FacilityIDs []uuid.UUID `json:"facility_ids" binding:"max=200"`
	Notes       string      `json:"notes" binding:"max=2000"`
}

type UpdateInput struct {
	Name     *string `json:"name" binding:"omitempty,min=1,max=200"`
	StartsOn *string `json:"starts_on" binding:"omitempty,datetime=2006-01-02"`
	EndsOn   *string `json:"ends_on" binding:"omitempty,datetime=2006-01-02"`
	Notes    *string `json:"notes" binding:"omitempty,max=2000"`
}

type ReasonInput struct {
	Reason string `json:"reason" binding:"max=1000"`
}

type SiteInput struct {
	FacilityID *uuid.UUID `json:"facility_id" binding:"required"`
}

const sessionColumns = `id, code, name, currency, starts_on::text, ends_on::text, status, notes, reopen_count,
  opened_at, closing_started_at, closed_at, created_at, updated_at`

func scanSession(r pgx.Row) (Session, error) {
	var s Session
	err := r.Scan(&s.ID, &s.Code, &s.Name, &s.Currency, &s.StartsOn, &s.EndsOn, &s.Status, &s.Notes, &s.ReopenCount,
		&s.OpenedAt, &s.ClosingStartedAt, &s.ClosedAt, &s.CreatedAt, &s.UpdatedAt)
	s.Sites = []Site{}
	return s, err
}

func loadSites(ctx context.Context, tx pgx.Tx, sessionIDs []uuid.UUID) (map[uuid.UUID][]Site, error) {
	out := map[uuid.UUID][]Site{}
	if len(sessionIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx,
		`SELECT ss.session_id, ss.facility_id, f.code, f.name, ss.status, ss.opened_at, ss.closed_at
		   FROM session_sites ss JOIN facilities f ON f.id = ss.facility_id
		  WHERE ss.session_id = ANY ($1::uuid[]) ORDER BY f.code`, db.UUIDStrings(sessionIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid uuid.UUID
		var s Site
		if err := rows.Scan(&sid, &s.FacilityID, &s.FacilityCode, &s.FacilityName, &s.Status, &s.OpenedAt, &s.ClosedAt); err != nil {
			return nil, err
		}
		out[sid] = append(out[sid], s)
	}
	return out, rows.Err()
}

func loadDetail(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, forUpdate bool) (*Session, error) {
	q := `SELECT ` + sessionColumns + ` FROM coffee_sessions WHERE id = $1 AND organization_id = $2`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	s, err := scanSession(tx.QueryRow(ctx, q, id, orgID))
	if err != nil {
		return nil, err
	}
	sites, err := loadSites(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	if v := sites[id]; v != nil {
		s.Sites = v
	}
	rows, err := tx.Query(ctx,
		`SELECT event, facility_id, reason, actor_id, occurred_at FROM session_events WHERE session_id = $1 ORDER BY occurred_at, id`, id)
	if err != nil {
		return nil, err
	}
	if s.Events, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Event]); err != nil {
		return nil, err
	}
	return &s, nil
}

func (s *Service) List(ctx context.Context, p *authz.Principal, status string) ([]Session, error) {
	var out []Session
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+sessionColumns+` FROM coffee_sessions
		  WHERE organization_id = $1 AND ($2::text = '' OR status = $2) ORDER BY starts_on DESC, code`, p.OrgID, status)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Session, error) { return scanSession(r) }); err != nil {
			return err
		}
		sids := make([]uuid.UUID, len(out))
		for i := range out {
			sids[i] = out[i].ID
		}
		sites, err := loadSites(ctx, tx, sids)
		for i := range out {
			if v := sites[out[i].ID]; v != nil {
				out[i].Sites = v
			}
		}
		return err
	})
	if out == nil {
		out = []Session{}
	}
	return out, err
}

func (s *Service) Get(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Session, error) {
	var out *Session
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = loadDetail(ctx, tx, p.OrgID, id, false)
		return err
	})
	return out, err
}

func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateInput, m Meta) (*Session, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	if in.EndsOn < in.StartsOn {
		return nil, httpx.FieldErr("ends_on", "must be on or after starts_on")
	}
	var out *Session
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		currency := strings.ToUpper(strings.TrimSpace(in.Currency))
		if currency == "" {
			if err := tx.QueryRow(ctx, `SELECT default_currency FROM organizations WHERE id = $1`, p.OrgID).Scan(&currency); err != nil {
				return err
			}
		}
		id := ids.New()
		_, err := tx.Exec(ctx,
			`INSERT INTO coffee_sessions (id, organization_id, code, name, currency, starts_on, ends_on, notes, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, $8, $9)`,
			id, p.OrgID, code, strings.TrimSpace(in.Name), currency, in.StartsOn, in.EndsOn, optString(in.Notes), p.UserID)
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("session_code_taken", "A session with this code already exists.")
		}
		if err != nil {
			return err
		}
		for _, f := range uniqueIDs(in.FacilityIDs) {
			if err := addSite(ctx, tx, p.OrgID, id, f, "pending"); err != nil {
				return err
			}
		}
		if err := event(ctx, tx, p, id, nil, "created", ""); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "session.create",
			EntityType: "coffee_session", EntityID: id, Data: in, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id, false)
		return err
	})
	return out, err
}

func (s *Service) Update(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateInput, m Meta) (*Session, error) {
	return s.transition(ctx, p, id, m, "session.update", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "draft" && sess.Status != "open" {
			return httpx.Conflict("session_not_editable", "Only draft or open sessions can be edited.")
		}
		starts, ends := sess.StartsOn, sess.EndsOn
		if in.StartsOn != nil {
			starts = *in.StartsOn
		}
		if in.EndsOn != nil {
			ends = *in.EndsOn
		}
		if ends < starts {
			return httpx.FieldErr("ends_on", "must be on or after starts_on")
		}
		_, err := tx.Exec(ctx,
			`UPDATE coffee_sessions SET name = COALESCE($2, name), starts_on = $3::date, ends_on = $4::date,
			   notes = COALESCE($5, notes), updated_at = now() WHERE id = $1`, id, in.Name, starts, ends, in.Notes)
		return err
	})
}

// AddSite adds a collection site to a draft or open session. In an open session
// the site opens immediately.
func (s *Service) AddSite(ctx context.Context, p *authz.Principal, id uuid.UUID, in SiteInput, m Meta) (*Session, error) {
	return s.transition(ctx, p, id, m, "session.add_site", func(tx pgx.Tx, sess *Session) error {
		switch sess.Status {
		case "draft":
			return addSite(ctx, tx, p.OrgID, id, *in.FacilityID, "pending")
		case "open":
			if err := addSite(ctx, tx, p.OrgID, id, *in.FacilityID, "open"); err != nil {
				return err
			}
			return event(ctx, tx, p, id, in.FacilityID, "site_opened", "")
		default:
			return httpx.Conflict("session_not_editable", "Sites can only be added to draft or open sessions.")
		}
	})
}

// Open opens a draft session and all of its sites.
func (s *Service) Open(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta) (*Session, error) {
	return s.transition(ctx, p, id, m, "session.open", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "draft" {
			return httpx.Conflict("invalid_transition", "Only a draft session can be opened.")
		}
		if len(sess.Sites) == 0 {
			return httpx.Unprocessable("no_sites", "Add at least one collection site before opening the session.")
		}
		for _, site := range sess.Sites {
			if err := setSiteOpen(ctx, tx, id, site); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE coffee_sessions SET status = 'open', opened_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return event(ctx, tx, p, id, nil, "opened", "")
	})
}

// CloseSite stops a site accepting deliveries in this session.
func (s *Service) CloseSite(ctx context.Context, p *authz.Principal, id, facilityID uuid.UUID, in ReasonInput, m Meta) (*Session, error) {
	if !p.Grants.HasAt("session.close", facilityID) {
		return nil, httpx.Forbidden("permission_denied", "You cannot close this site.")
	}
	return s.transition(ctx, p, id, m, "session.close_site", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "open" && sess.Status != "closing_pending" {
			return httpx.Conflict("invalid_transition", "Sites can only be closed while the session is open or closing.")
		}
		site, err := findSite(sess, facilityID)
		if err != nil {
			return err
		}
		if site.Status != "open" {
			return httpx.Conflict("site_not_open", "This site is not open.")
		}
		// Later milestones add checks here: device check-ins, cash counts, reconciliation.
		if _, err := tx.Exec(ctx,
			`UPDATE session_sites SET status = 'closed', closed_at = now() WHERE session_id = $1 AND facility_id = $2`, id, facilityID); err != nil {
			return err
		}
		return event(ctx, tx, p, id, &facilityID, "site_closed", in.Reason)
	})
}

// ReopenSite reopens a closed site; a reason is required.
func (s *Service) ReopenSite(ctx context.Context, p *authz.Principal, id, facilityID uuid.UUID, in ReasonInput, m Meta) (*Session, error) {
	if !p.Grants.HasAt("session.reopen", facilityID) {
		return nil, httpx.Forbidden("permission_denied", "You cannot reopen this site.")
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, httpx.FieldErr("reason", "is required")
	}
	return s.transition(ctx, p, id, m, "session.reopen_site", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "open" && sess.Status != "closing_pending" {
			return httpx.Conflict("invalid_transition", "Reopen the session first.")
		}
		site, err := findSite(sess, facilityID)
		if err != nil {
			return err
		}
		if site.Status != "closed" {
			return httpx.Conflict("site_not_closed", "This site is not closed.")
		}
		if err := setSiteOpen(ctx, tx, id, *site); err != nil {
			return err
		}
		return event(ctx, tx, p, id, &facilityID, "site_reopened", in.Reason)
	})
}

// StartClosing moves an open session to closing_pending.
func (s *Service) StartClosing(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta) (*Session, error) {
	return s.transition(ctx, p, id, m, "session.start_closing", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "open" {
			return httpx.Conflict("invalid_transition", "Only an open session can start closing.")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE coffee_sessions SET status = 'closing_pending', closing_started_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return event(ctx, tx, p, id, nil, "closing_started", "")
	})
}

// Close closes a session once every site is closed.
func (s *Service) Close(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta) (*Session, error) {
	return s.transition(ctx, p, id, m, "session.close", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "closing_pending" {
			return httpx.Conflict("invalid_transition", "Start closing the session first.")
		}
		var open []string
		for _, site := range sess.Sites {
			if site.Status == "open" {
				open = append(open, site.FacilityCode)
			}
		}
		if len(open) > 0 {
			return &httpx.Error{Status: 409, Code: "sites_still_open",
				Detail:  fmt.Sprintf("Close every site first (%s).", strings.Join(open, ", ")),
				Details: map[string]any{"open_sites": open}}
		}
		// Later milestones add the closure checklist: synced devices, reconciled
		// quantities, calculated balances and commissions.
		if _, err := tx.Exec(ctx,
			`UPDATE coffee_sessions SET status = 'closed', closed_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return event(ctx, tx, p, id, nil, "closed", "")
	})
}

// Reopen reopens a closing or closed session; a reason is required.
func (s *Service) Reopen(ctx context.Context, p *authz.Principal, id uuid.UUID, in ReasonInput, m Meta) (*Session, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return nil, httpx.FieldErr("reason", "is required")
	}
	return s.transition(ctx, p, id, m, "session.reopen", func(tx pgx.Tx, sess *Session) error {
		if sess.Status != "closing_pending" && sess.Status != "closed" {
			return httpx.Conflict("invalid_transition", "Only a closing or closed session can be reopened.")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE coffee_sessions SET status = 'open', closing_started_at = NULL, closed_at = NULL,
			   reopen_count = reopen_count + 1, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return event(ctx, tx, p, id, nil, "reopened", in.Reason)
	})
}

// transition locks the session, applies fn, audits and returns the new state.
func (s *Service) transition(ctx context.Context, p *authz.Principal, id uuid.UUID, m Meta, action string, fn func(tx pgx.Tx, sess *Session) error) (*Session, error) {
	var out *Session
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		sess, err := loadDetail(ctx, tx, p.OrgID, id, true)
		if err != nil {
			return err
		}
		before := sess.Status
		if err := fn(tx, sess); err != nil {
			return err
		}
		if out, err = loadDetail(ctx, tx, p.OrgID, id, false); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: action,
			EntityType: "coffee_session", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"status_before": before, "status_after": out.Status}})
	})
	return out, err
}

func addSite(ctx context.Context, tx pgx.Tx, orgID, sessionID, facilityID uuid.UUID, status string) error {
	var typ, fstatus string
	err := tx.QueryRow(ctx, `SELECT type, status FROM facilities WHERE id = $1 AND organization_id = $2`, facilityID, orgID).Scan(&typ, &fstatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr("facility_id", "facility not found")
	}
	if err != nil {
		return err
	}
	if typ != "collection_site" || fstatus != "active" {
		return httpx.FieldErr("facility_id", "must be an active collection site")
	}
	var openedAt any
	if status == "open" {
		openedAt = time.Now()
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO session_sites (id, organization_id, session_id, facility_id, status, opened_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		ids.New(), orgID, sessionID, facilityID, status, openedAt)
	if db.IsUniqueViolation(err) {
		return httpx.Conflict("site_unavailable", "This site is already in the session or open in another session.")
	}
	return err
}

func setSiteOpen(ctx context.Context, tx pgx.Tx, sessionID uuid.UUID, site Site) error {
	_, err := tx.Exec(ctx,
		`UPDATE session_sites SET status = 'open', opened_at = now(), closed_at = NULL WHERE session_id = $1 AND facility_id = $2`,
		sessionID, site.FacilityID)
	if db.IsUniqueViolation(err) {
		return &httpx.Error{Status: 409, Code: "site_open_elsewhere",
			Detail:  "Site " + site.FacilityCode + " is already open in another session. Close it there first.",
			Details: map[string]any{"facility_id": site.FacilityID}}
	}
	return err
}

func findSite(sess *Session, facilityID uuid.UUID) (*Site, error) {
	for i := range sess.Sites {
		if sess.Sites[i].FacilityID == facilityID {
			return &sess.Sites[i], nil
		}
	}
	return nil, httpx.NotFound("site_not_in_session", "This site is not part of the session.")
}

func event(ctx context.Context, tx pgx.Tx, p *authz.Principal, sessionID uuid.UUID, facilityID *uuid.UUID, name, reason string) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO session_events (id, organization_id, session_id, facility_id, event, reason, actor_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ids.New(), p.OrgID, sessionID, facilityID, name, optString(reason), p.UserID)
	return err
}

func uniqueIDs(in []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
