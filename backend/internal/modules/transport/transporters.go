// Package transport manages transporters (people and companies who carry
// coffee from farmers to collection sites) and their site assignments. Site
// transport rates, pickups and handovers build on this in later milestones.
package transport

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/contact"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/pii"
	"kawaa/internal/platform/siteaccess"
)

const roleCode = "transporter"

type Service struct {
	pool      *pgxpool.Pool
	pii       *pii.Protector
	provision siteaccess.Provisioner
	// OnDispatched and OnReceived, when set, are called after a new load, or a
	// station's weighing of one, has been stored. actor is the user who did it.
	OnDispatched func(orgID, actor uuid.UUID, load Dispatch)
	OnReceived   func(orgID, actor uuid.UUID, load Dispatch)
}

func NewService(pool *pgxpool.Pool, protector *pii.Protector, provision siteaccess.Provisioner) *Service {
	return &Service{pool: pool, pii: protector, provision: provision}
}

type Meta struct{ RequestID string }

type Transporter struct {
	ID               uuid.UUID               `json:"id"`
	TransporterCode  string                  `json:"transporter_code"`
	Kind             string                  `json:"kind"`
	Name             string                  `json:"name"`
	ContactPerson    *string                 `json:"contact_person"`
	Phone            *string                 `json:"phone"`
	NationalIDMasked *string                 `json:"national_id_masked"`
	VehicleType      string                  `json:"vehicle_type"`
	PlateNumber      *string                 `json:"plate_number"`
	MemberID         *uuid.UUID              `json:"member_id"`
	HasLogin         bool                    `json:"has_login"`
	PayoutMethod     string                  `json:"payout_method"`
	PayoutAccount    *string                 `json:"payout_account"`
	Status           string                  `json:"status"`
	Notes            *string                 `json:"notes"`
	Assignments      []siteaccess.Assignment `json:"assignments"` // lists: current only; detail: full history
	CreatedAt        time.Time               `json:"created_at"`
	UpdatedAt        time.Time               `json:"updated_at"`
}

type CreateInput struct {
	// ID is optional. A phone registering a transporter offline generates it;
	// sending the same ID twice returns the existing transporter instead of
	// registering a second one.
	ID            *uuid.UUID  `json:"id"`
	Kind          string      `json:"kind" binding:"omitempty,oneof=individual company"`
	Name          string      `json:"name" binding:"required,max=200"`
	ContactPerson string      `json:"contact_person" binding:"max=200"`
	Phone         string      `json:"phone" binding:"max=32"`
	NationalID    string      `json:"national_id" binding:"max=40"`
	VehicleType   string      `json:"vehicle_type" binding:"omitempty,oneof=foot bicycle motorcycle car pickup truck"`
	PlateNumber   string      `json:"plate_number" binding:"max=20"`
	PayoutMethod  string      `json:"payout_method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	PayoutAccount string      `json:"payout_account" binding:"max=64"`
	Notes         string      `json:"notes" binding:"max=1000"`
	FacilityIDs   []uuid.UUID `json:"facility_ids" binding:"required,min=1,max=20"`
	// Login is optional: many transporters have no smartphone and an agent
	// records their pickups. When given, the transporter can log in with the
	// transporter role at their sites. Phone and name default to the profile's.
	Login *siteaccess.NewMember `json:"login"`
}

type UpdateInput struct {
	Name          *string `json:"name" binding:"omitempty,min=1,max=200"`
	ContactPerson *string `json:"contact_person" binding:"omitempty,max=200"`
	Phone         *string `json:"phone" binding:"omitempty,max=32"`       // "" clears
	NationalID    *string `json:"national_id" binding:"omitempty,max=40"` // "" clears
	VehicleType   *string `json:"vehicle_type" binding:"omitempty,oneof=foot bicycle motorcycle car pickup truck"`
	PlateNumber   *string `json:"plate_number" binding:"omitempty,max=20"`
	PayoutMethod  *string `json:"payout_method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	PayoutAccount *string `json:"payout_account" binding:"omitempty,max=64"`
	Notes         *string `json:"notes" binding:"omitempty,max=1000"`
	// Setting status to inactive ends every current assignment.
	Status *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

// OfflineUpdateInput is a correction recorded on a phone: the same fields, with
// the transporter named in the body because a sync push has no path for it.
type OfflineUpdateInput struct {
	TransporterID *uuid.UUID `json:"transporter_id" binding:"required"`
	UpdateInput
}

type AssignInput struct {
	FacilityID *uuid.UUID `json:"facility_id" binding:"required"`
}

const columns = `id, transporter_code, kind, name, contact_person, phone, national_id_last4, vehicle_type, plate_number,
  member_id, payout_method, payout_account, status, notes, created_at, updated_at`

func scan(r pgx.Row) (Transporter, error) {
	var t Transporter
	var last4 *string
	err := r.Scan(&t.ID, &t.TransporterCode, &t.Kind, &t.Name, &t.ContactPerson, &t.Phone, &last4, &t.VehicleType,
		&t.PlateNumber, &t.MemberID, &t.PayoutMethod, &t.PayoutAccount, &t.Status, &t.Notes, &t.CreatedAt, &t.UpdatedAt)
	t.NationalIDMasked = pii.Masked(last4)
	t.HasLogin = t.MemberID != nil
	t.Assignments = []siteaccess.Assignment{}
	return t, err
}

var platePattern = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)

// normalizePlate turns "rad 123 a" into "RAD123A".
func normalizePlate(raw string) (*string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(raw) {
		if r != ' ' && r != '-' {
			b.WriteRune(r)
		}
	}
	v := b.String()
	if v == "" {
		return nil, nil
	}
	if !platePattern.MatchString(v) {
		return nil, httpx.FieldErr("plate_number", "must be letters and digits, e.g. RAD123A")
	}
	return &v, nil
}

func normalizePhone(raw string) (*string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	p, ok := contact.NormalizePhone(raw)
	if !ok {
		return nil, httpx.FieldErr("phone", "must be a valid phone number, e.g. 0788123456")
	}
	return &p, nil
}

func (s *Service) sealID(orgID uuid.UUID, raw string) (pii.Sealed, error) {
	v := pii.NormalizeID(raw)
	if v != "" && (len(v) < 6 || len(v) > 32) {
		return pii.Sealed{}, httpx.FieldErr("national_id", "must be 6-32 letters or digits")
	}
	return s.pii.SealID(v, orgID.String())
}

func visible(p *authz.Principal, t *Transporter) bool {
	if p.Grants.HasOrgWide("transporter.read") {
		return true
	}
	for _, a := range t.Assignments {
		if a.Active() && p.Grants.HasAt("transporter.read", a.FacilityID) {
			return true
		}
	}
	return false
}

func loadDetail(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*Transporter, error) {
	t, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM transporters WHERE id = $1 AND organization_id = $2`, id, orgID))
	if err != nil {
		return nil, err
	}
	m, err := siteaccess.LoadAssignments(ctx, tx, "transporter_assignments", "transporter_id", []uuid.UUID{id}, false)
	if err != nil {
		return nil, err
	}
	if as := m[id]; as != nil {
		t.Assignments = as
	}
	return &t, nil
}

func (s *Service) Get(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Transporter, error) {
	var out *Transporter
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		t, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if !visible(p, t) {
			return httpx.ErrNotFound
		}
		out = t
		return nil
	})
	return out, err
}

type ListFilter struct {
	FacilityID *uuid.UUID
	Status     string
	Search     string // name, code (T0001) or phone
	// VehicleType narrows to one kind of vehicle; empty means any.
	VehicleType string
	// HasLogin narrows to those with (true) or without (false) their own login; nil means either.
	HasLogin *bool
}

func (s *Service) List(ctx context.Context, p *authz.Principal, f ListFilter, page httpx.Page) (httpx.List[Transporter], error) {
	all, allowed := p.Grants.FacilityScope("transporter.read")
	search := strings.TrimSpace(f.Search)
	phone := ""
	if pn, ok := contact.NormalizePhone(search); ok {
		phone = pn
	}
	var items []Transporter
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+columns+` FROM transporters t
		  WHERE organization_id = $1
		    AND ($2::bool OR EXISTS (SELECT 1 FROM transporter_assignments x
		                              WHERE x.transporter_id = t.id AND x.ended_at IS NULL AND x.facility_id = ANY ($3::uuid[])))
		    AND ($4::uuid IS NULL OR EXISTS (SELECT 1 FROM transporter_assignments x
		                                      WHERE x.transporter_id = t.id AND x.ended_at IS NULL AND x.facility_id = $4))
		    AND ($5::text = '' OR status = $5)
		    AND ($6::text = '' OR name ILIKE '%' || $6 || '%' OR transporter_code = upper($6) OR phone = $7)
		    AND ($8::text = '' OR vehicle_type = $8)
		    AND ($9::bool IS NULL OR (member_id IS NOT NULL) = $9)
		    AND ($10::uuid IS NULL OR id < $10)
		  ORDER BY id DESC LIMIT $11`,
			p.OrgID, all, db.UUIDStrings(allowed), f.FacilityID, f.Status, search, phone, f.VehicleType, f.HasLogin, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		if items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Transporter, error) { return scan(r) }); err != nil {
			return err
		}
		tIDs := make([]uuid.UUID, len(items))
		for i := range items {
			tIDs[i] = items[i].ID
		}
		m, err := siteaccess.LoadAssignments(ctx, tx, "transporter_assignments", "transporter_id", tIDs, true)
		if err != nil {
			return err
		}
		for i := range items {
			if as := m[items[i].ID]; as != nil {
				items[i].Assignments = as
			}
		}
		return nil
	})
	return httpx.NewList(items, page.Limit, func(t Transporter) uuid.UUID { return t.ID }), err
}

// Create registers a transporter. The caller needs transporter.manage at every
// facility in FacilityIDs, so a field agent registers the transporters who
// bring coffee to their own site while an administrator registers anywhere.
// It returns created=false when the request replays a client-generated ID that
// already exists (an offline registration sent twice).
func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateInput, m Meta) (*Transporter, bool, error) {
	facilities := uniqueIDs(in.FacilityIDs)
	for _, f := range facilities {
		if !p.Grants.HasAt("transporter.manage", f) {
			return nil, false, httpx.Forbidden("permission_denied", "You cannot register transporters at this site.")
		}
	}
	// A login makes the transporter a member with a site role: that stays with
	// the administrators. Without one, an agent records their pickups.
	if in.Login != nil && !p.Grants.HasOrgWide("transporter.manage") {
		return nil, false, httpx.Forbidden("login_not_allowed", "Only an administrator can give a transporter a login.")
	}
	phone, err := normalizePhone(in.Phone)
	if err != nil {
		return nil, false, err
	}
	plate, err := normalizePlate(in.PlateNumber)
	if err != nil {
		return nil, false, err
	}
	nid, err := s.sealID(p.OrgID, in.NationalID)
	if err != nil {
		return nil, false, err
	}
	var out *Transporter
	created := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if in.ID != nil {
			existing, err := loadDetail(ctx, tx, p.OrgID, *in.ID)
			if err == nil {
				if !visible(p, existing) {
					return httpx.Conflict("id_in_use", "A transporter with this id already exists.")
				}
				out = existing
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		for _, f := range facilities {
			if err := siteaccess.CheckFacility(ctx, tx, p.OrgID, f, "facility_ids"); err != nil {
				return err
			}
		}
		var memberID *uuid.UUID
		if in.Login != nil {
			login := *in.Login
			if login.Phone == "" && login.Email == "" && phone != nil {
				login.Phone = *phone
			}
			if login.FullName == "" {
				login.FullName = strings.TrimSpace(in.Name)
			}
			mid, err := s.provision(ctx, tx, p.OrgID, login, roleCode, facilities)
			if err != nil {
				return err
			}
			memberID = &mid
		}
		code, err := siteaccess.NextCode(ctx, tx, p.OrgID, "transporter", "T", 4)
		if err != nil {
			return err
		}
		id := ids.New()
		if in.ID != nil {
			id = *in.ID
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO transporters (id, organization_id, transporter_code, kind, name, contact_person, phone,
			   national_id_encrypted, national_id_index, national_id_last4, vehicle_type, plate_number, member_id,
			   payout_method, payout_account, notes, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
			id, p.OrgID, code, defaultStr(in.Kind, "individual"), strings.TrimSpace(in.Name), optString(in.ContactPerson), phone,
			nid.Encrypted, nid.Index, nid.Last4, defaultStr(in.VehicleType, "foot"), plate, memberID,
			defaultStr(in.PayoutMethod, "cash"), optString(in.PayoutAccount), optString(in.Notes), p.UserID); err != nil {
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("duplicate_transporter", "A transporter with this national ID or login already exists.")
			}
			return err
		}
		for _, f := range facilities {
			if err := assign(ctx, tx, p, id, memberID, f); err != nil {
				return err
			}
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transporter.create",
			EntityType: "transporter", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"transporter_code": code, "facility_ids": facilities, "has_login": memberID != nil}}); err != nil {
			return err
		}
		created = true
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, created, err
}

// beyondRegistrar names the first field an agent may not change on a
// transporter they registered. Deactivating one ends every site assignment,
// and payout details are where fraud would live: both stay with the office.
func beyondRegistrar(in UpdateInput) string {
	switch {
	case in.Status != nil:
		return "status"
	case in.PayoutMethod != nil:
		return "payout_method"
	case in.PayoutAccount != nil:
		return "payout_account"
	}
	return ""
}

// mayUpdate: organization-wide transporter.manage, or the agent who registered
// this transporter correcting the details they collected. Same rule as a
// farmer's registrar (see modules/farmers), for the same reason: whoever typed
// a phone number wrong is the one who finds out, in the field.
func mayUpdate(ctx context.Context, tx pgx.Tx, p *authz.Principal, t *Transporter, in UpdateInput) error {
	if p.Grants.HasOrgWide("transporter.manage") {
		return nil
	}
	atSite := false
	for _, a := range t.Assignments {
		if a.Active() && p.Grants.HasAt("transporter.manage", a.FacilityID) {
			atSite = true
		}
	}
	if !atSite {
		return httpx.Forbidden("permission_denied", "You cannot change transporters at this site.")
	}
	var createdBy *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT created_by FROM transporters WHERE id = $1 AND organization_id = $2`,
		t.ID, p.OrgID).Scan(&createdBy); err != nil {
		return err
	}
	if createdBy == nil || *createdBy != p.UserID {
		return httpx.Forbidden("not_your_transporter",
			"This transporter was registered by somebody else. Ask the office to change their details.")
	}
	if field := beyondRegistrar(in); field != "" {
		return httpx.Forbidden("not_your_change",
			"You may correct the details you collected, but changing "+field+" is for the office.")
	}
	return nil
}

func (s *Service) Update(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateInput, m Meta) (*Transporter, error) {
	var out *Transporter
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		t, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if !visible(p, t) {
			return httpx.ErrNotFound
		}
		if err := mayUpdate(ctx, tx, p, t, in); err != nil {
			return err
		}
		changed := []string{}
		if in.Name != nil {
			t.Name = strings.TrimSpace(*in.Name)
			changed = append(changed, "name")
		}
		if in.ContactPerson != nil {
			t.ContactPerson = optString(*in.ContactPerson)
			changed = append(changed, "contact_person")
		}
		if in.Phone != nil {
			if t.Phone, err = normalizePhone(*in.Phone); err != nil {
				return err
			}
			changed = append(changed, "phone")
		}
		if in.VehicleType != nil {
			t.VehicleType = *in.VehicleType
			changed = append(changed, "vehicle_type")
		}
		if in.PlateNumber != nil {
			if t.PlateNumber, err = normalizePlate(*in.PlateNumber); err != nil {
				return err
			}
			changed = append(changed, "plate_number")
		}
		if in.PayoutMethod != nil {
			t.PayoutMethod = *in.PayoutMethod
			changed = append(changed, "payout_method")
		}
		if in.PayoutAccount != nil {
			t.PayoutAccount = optString(*in.PayoutAccount)
			changed = append(changed, "payout_account")
		}
		if in.Notes != nil {
			t.Notes = optString(*in.Notes)
			changed = append(changed, "notes")
		}
		if in.Status != nil {
			if *in.Status == "inactive" {
				for _, a := range t.Assignments {
					if a.Active() {
						if err := endAssignment(ctx, tx, p, id, t.MemberID, a.ID); err != nil {
							return err
						}
					}
				}
			}
			t.Status = *in.Status
			changed = append(changed, "status")
		}
		updateNID := in.NationalID != nil
		var nid pii.Sealed
		if updateNID {
			if nid, err = s.sealID(p.OrgID, *in.NationalID); err != nil {
				return err
			}
			changed = append(changed, "national_id")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE transporters SET name = $3, contact_person = $4, phone = $5, vehicle_type = $6, plate_number = $7,
			   payout_method = $8, payout_account = $9, notes = $10, status = $11,
			   national_id_encrypted = CASE WHEN $12 THEN $13 ELSE national_id_encrypted END,
			   national_id_index     = CASE WHEN $12 THEN $14 ELSE national_id_index END,
			   national_id_last4     = CASE WHEN $12 THEN $15 ELSE national_id_last4 END,
			   updated_at = now()
			 WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID, t.Name, t.ContactPerson, t.Phone, t.VehicleType, t.PlateNumber,
			t.PayoutMethod, t.PayoutAccount, t.Notes, t.Status,
			updateNID, nid.Encrypted, nid.Index, nid.Last4); err != nil {
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("duplicate_transporter", "Another transporter has this national ID.")
			}
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transporter.update",
			EntityType: "transporter", EntityID: id, Data: map[string]any{"changed_fields": changed}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func (s *Service) Assign(ctx context.Context, p *authz.Principal, id uuid.UUID, in AssignInput, m Meta) (*Transporter, error) {
	var out *Transporter
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		t, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if t.Status != "active" {
			return httpx.Conflict("transporter_inactive", "Reactivate the transporter before assigning sites.")
		}
		if err := siteaccess.CheckFacility(ctx, tx, p.OrgID, *in.FacilityID, "facility_id"); err != nil {
			return err
		}
		if err := assign(ctx, tx, p, id, t.MemberID, *in.FacilityID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transporter.assign",
			EntityType: "transporter", EntityID: id, Data: map[string]any{"facility_id": *in.FacilityID}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func (s *Service) EndAssignment(ctx context.Context, p *authz.Principal, id, assignmentID uuid.UUID, m Meta) (*Transporter, error) {
	var out *Transporter
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		t, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if err := endAssignment(ctx, tx, p, id, t.MemberID, assignmentID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "transporter.unassign",
			EntityType: "transporter", EntityID: id, Data: map[string]any{"assignment_id": assignmentID}, RequestID: m.RequestID}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

func assign(ctx context.Context, tx pgx.Tx, p *authz.Principal, transporterID uuid.UUID, memberID *uuid.UUID, facilityID uuid.UUID) error {
	if _, err := tx.Exec(ctx,
		`INSERT INTO transporter_assignments (id, organization_id, transporter_id, facility_id, assigned_by) VALUES ($1, $2, $3, $4, $5)`,
		ids.New(), p.OrgID, transporterID, facilityID, p.UserID); err != nil {
		if db.IsUniqueViolation(err) {
			return httpx.Conflict("already_assigned", "The transporter is already assigned to this site.")
		}
		return err
	}
	if memberID == nil {
		return nil // no login, so no role to grant
	}
	return siteaccess.GrantSiteRole(ctx, tx, p.OrgID, *memberID, roleCode, facilityID, ids.New())
}

func endAssignment(ctx context.Context, tx pgx.Tx, p *authz.Principal, transporterID uuid.UUID, memberID *uuid.UUID, assignmentID uuid.UUID) error {
	var facilityID uuid.UUID
	err := tx.QueryRow(ctx,
		`UPDATE transporter_assignments SET ended_at = now(), ended_by = $3
		  WHERE id = $1 AND transporter_id = $2 AND ended_at IS NULL RETURNING facility_id`,
		assignmentID, transporterID, p.UserID).Scan(&facilityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("assignment_not_found", "No current assignment with this id.")
	}
	if err != nil {
		return err
	}
	if memberID == nil {
		return nil
	}
	return siteaccess.RevokeSiteRole(ctx, tx, *memberID, roleCode, facilityID)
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

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
