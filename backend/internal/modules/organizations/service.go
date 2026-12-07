// Package organizations manages tenant organizations and their facilities
// (collection sites, washing stations, dry mills, warehouses, offices).
package organizations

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
	"kawaa/internal/platform/contact"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/geo"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// AdminProvisioner creates the first administrator of a new organization. It is
// supplied by the identity module so this module does not depend on it directly.
type AdminProvisioner func(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, orgType string, admin AdminInput) (memberID uuid.UUID, err error)

type Service struct {
	pool           *pgxpool.Pool
	provisionAdmin AdminProvisioner
}

func NewService(pool *pgxpool.Pool, provisionAdmin AdminProvisioner) *Service {
	return &Service{pool: pool, provisionAdmin: provisionAdmin}
}

type Meta struct{ RequestID string }

// ---------------------------------------------------------------------------
// Organizations
// ---------------------------------------------------------------------------

type Organization struct {
	ID              uuid.UUID `json:"id"`
	Code            string    `json:"code"`
	Name            string    `json:"name"`
	Type            string    `json:"type"`
	Level           string    `json:"level"`
	Status          string    `json:"status"`
	CountryCode     string    `json:"country_code"`
	Timezone        string    `json:"timezone"`
	DefaultCurrency string    `json:"default_currency"`
	// Where it is, in Rwanda's administrative units, as on a farmer record.
	District     *string `json:"district"`
	Sector       *string `json:"sector"`
	Cell         *string `json:"cell"`
	ContactName  *string `json:"contact_name"`
	ContactPhone *string `json:"contact_phone"`
	ContactEmail *string `json:"contact_email"`
	// PricesNeedApproval is the four-eyes rule for prices. True by default: a
	// proposal waits for somebody other than its proposer. A cooperative where
	// one person does both jobs has it turned off by a platform administrator,
	// and then a proposer who holds pricing.approve saves prices approved.
	PricesNeedApproval bool `json:"prices_need_approval"`
	// PriceApprovalsRequired is how many other people must approve a price: 0 lets the proposer approve it.
	PriceApprovalsRequired int `json:"price_approvals_required"`
	// HasDryMill says the cooperative mills its own parchment.
	HasDryMill bool      `json:"has_dry_mill"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

const orgColumns = `id, code, name, type, level, status, country_code, timezone, default_currency,
  district, sector, cell, contact_name, contact_phone, contact_email, prices_need_approval, price_approvals_required, has_dry_mill, created_at, updated_at`

func scanOrg(row pgx.Row) (Organization, error) {
	var o Organization
	err := row.Scan(&o.ID, &o.Code, &o.Name, &o.Type, &o.Level, &o.Status, &o.CountryCode, &o.Timezone, &o.DefaultCurrency,
		&o.District, &o.Sector, &o.Cell, &o.ContactName, &o.ContactPhone, &o.ContactEmail, &o.PricesNeedApproval, &o.PriceApprovalsRequired, &o.HasDryMill,
		&o.CreatedAt, &o.UpdatedAt)
	return o, err
}

type AdminInput struct {
	Email    string `json:"email" binding:"omitempty,email,max=320"`
	Phone    string `json:"phone" binding:"omitempty,max=32"`
	FullName string `json:"full_name" binding:"required,max=200"`
	Password string `json:"password" binding:"omitempty,min=8,max=256"`
	// LinkExisting appoints a person who already has a login. Without it an email or phone that is taken is refused.
	LinkExisting bool `json:"link_existing"`
}

type CreateOrgInput struct {
	Code            string      `json:"code" binding:"required,max=32"`
	Name            string      `json:"name" binding:"required,max=200"`
	Type            string      `json:"type" binding:"required,oneof=cooperative washing_station processor exporter transport_company regulator other"`
	Level           string      `json:"level" binding:"omitempty,oneof=public private semi_private"`
	CountryCode     string      `json:"country_code" binding:"omitempty,len=2"`
	Timezone        string      `json:"timezone" binding:"omitempty,max=64"`
	DefaultCurrency string      `json:"default_currency" binding:"omitempty,len=3"`
	District        string      `json:"district" binding:"max=100"`
	Sector          string      `json:"sector" binding:"max=100"`
	Cell            string      `json:"cell" binding:"max=100"`
	ContactName     string      `json:"contact_name" binding:"max=200"`
	ContactPhone    string      `json:"contact_phone" binding:"max=32"`
	ContactEmail    string      `json:"contact_email" binding:"omitempty,email,max=320"`
	Admin           *AdminInput `json:"admin"`
	// RegulatorAccess is what a regulator may see of each cooperative. Only for type regulator.
	RegulatorAccess []RegulatorGrant `json:"regulator_access" binding:"omitempty,max=500,dive"`
	// CanSetPrices lets a regulator keep its own minimum prices. Only the platform administrator may
	// switch it on.
	CanSetPrices bool `json:"can_set_prices"`
	// HasDryMill is for a cooperative that mills its own parchment. Only the platform administrator
	// may say so.
	HasDryMill bool `json:"has_dry_mill"`
}

// RegulatorGrant lets a regulator see some kinds of data of one cooperative.
type RegulatorGrant struct {
	CooperativeID uuid.UUID `json:"cooperative_id" binding:"required"`
	Scopes        []string  `json:"scopes" binding:"required,min=1,dive,oneof=purchases_stock farmers_members prices_finance statistics"`
}

type UpdateOrgInput struct {
	// active or suspended. `closed` exists in the database but is not offered
	// here: ending an organization for good needs a decision of its own.
	Status string `json:"status" binding:"required,oneof=active suspended"`
	Reason string `json:"reason" binding:"max=500"`
}

// UpdateStatus suspends an organization or puts it back to work.
//
// Suspending takes effect at once and for everyone: RequireOrg reloads the
// organization's status on every request, so members are locked out and their
// phones stop syncing without waiting for a token to expire. Nothing is
// deleted, so activating again restores access exactly as it was.
func (s *Service) UpdateStatus(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateOrgInput, m Meta) (*Organization, error) {
	var org Organization
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var was string
		if err := tx.QueryRow(ctx, `SELECT status FROM organizations WHERE id = $1 FOR UPDATE`, id).Scan(&was); err != nil {
			return err
		}
		if was == "closed" {
			return httpx.Conflict("organization_closed", "This organization is closed and cannot be changed.")
		}
		if was == in.Status {
			return httpx.Conflict("organization_status_unchanged", "This organization is already "+in.Status+".")
		}
		var err error
		org, err = scanOrg(tx.QueryRow(ctx,
			`UPDATE organizations SET status = $2, updated_at = now() WHERE id = $1 RETURNING `+orgColumns, id, in.Status))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: id, ActorID: p.UserID, Action: "organization.status",
			EntityType: "organization", EntityID: id,
			Data:      map[string]any{"from": was, "to": in.Status, "reason": optString(in.Reason)},
			RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &org, nil
}

type PriceApprovalInput struct {
	// Approvals is how many other people must approve a price: 0 lets the proposer approve their own,
	// 1 is one other person, and so on. Required rather than optional: loosening a financial control is a
	// decision, so the caller always states it.
	Approvals *int   `json:"approvals" binding:"required,gte=0,lte=10"`
	Reason    string `json:"reason" binding:"max=500"`
}

// SetPriceApproval sets how many other people must approve a price, for the caller's own organization.
// Whoever holds approval.manage across it may; the change and its reason go in the audit log.
func (s *Service) SetPriceApproval(ctx context.Context, p *authz.Principal, in PriceApprovalInput, m Meta) (*Organization, error) {
	var org Organization
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var was int
		if err := tx.QueryRow(ctx,
			`SELECT price_approvals_required FROM organizations WHERE id = $1 FOR UPDATE`, p.OrgID).Scan(&was); err != nil {
			return err
		}
		if was == *in.Approvals {
			return httpx.Conflict("price_approval_unchanged", "Prices already need this many approvals.")
		}
		var err error
		org, err = scanOrg(tx.QueryRow(ctx,
			`UPDATE organizations SET price_approvals_required = $2, updated_at = now() WHERE id = $1 RETURNING `+orgColumns,
			p.OrgID, *in.Approvals))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "organization.price_approval",
			EntityType: "organization", EntityID: p.OrgID,
			Data:      map[string]any{"from": was, "to": *in.Approvals, "reason": optString(in.Reason)},
			RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &org, nil
}

// List returns the organizations visible to the caller: all of them for a
// platform administrator in platform mode, otherwise the caller's memberships.
func (s *Service) List(ctx context.Context, p *authz.Principal) ([]Organization, error) {
	var orgs []Organization
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+orgColumns+` FROM organizations ORDER BY name`)
		if err != nil {
			return err
		}
		orgs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Organization, error) { return scanOrg(r) })
		return err
	})
	if orgs == nil {
		orgs = []Organization{}
	}
	return orgs, err
}

func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateOrgInput, m Meta) (*Organization, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 2)
	if err != nil {
		return nil, err
	}
	country := strings.ToUpper(defaultStr(in.CountryCode, "RW"))
	currency := strings.ToUpper(defaultStr(in.DefaultCurrency, "RWF"))
	tz := defaultStr(in.Timezone, "Africa/Kigali")
	if _, err := time.LoadLocation(tz); err != nil {
		return nil, httpx.FieldErr("timezone", "must be an IANA time zone, e.g. Africa/Kigali")
	}
	// Local numbers (07…) are stored in E.164, as everywhere else, so the same
	// organization is never reachable under two spellings of one number.
	phone := strings.TrimSpace(in.ContactPhone)
	if phone != "" {
		normalized, ok := contact.NormalizePhone(phone)
		if !ok {
			return nil, httpx.FieldErr("contact_phone", "must be a phone number, e.g. 0788123456")
		}
		phone = normalized
	}

	if in.Type != "regulator" && len(in.RegulatorAccess) > 0 {
		return nil, httpx.FieldErr("regulator_access", "only a regulator is given access to cooperatives")
	}

	if in.CanSetPrices {
		if in.Type != "regulator" {
			return nil, httpx.FieldErr("can_set_prices", "only a regulator sets minimum prices")
		}
		if err := mayAllowPrices(p); err != nil {
			return nil, err
		}
	}

	if in.HasDryMill {
		if in.Type != "cooperative" {
			return nil, httpx.FieldErr("has_dry_mill", "only a cooperative has a dry mill")
		}
		if err := mayDeclareDryMill(p); err != nil {
			return nil, err
		}
	}

	var org Organization
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx,
			`INSERT INTO organizations (id, code, name, type, level, country_code, timezone, default_currency,
			   district, sector, cell, contact_name, contact_phone, contact_email)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING `+orgColumns,
			ids.New(), code, strings.TrimSpace(in.Name), in.Type, defaultStr(in.Level, "private"), country, tz, currency,
			optString(in.District), optString(in.Sector), optString(in.Cell),
			optString(in.ContactName), optString(phone), optString(contact.NormalizeEmail(in.ContactEmail)))
		created, err := scanOrg(row)
		if err != nil {
			return translateUnique(err, "organization_code_taken", "An organization with this code already exists.")
		}
		org = created
		data := map[string]any{"code": org.Code, "name": org.Name, "type": org.Type}
		if in.HasDryMill {
			if err := writeHasDryMill(ctx, tx, org.ID, true); err != nil {
				return err
			}
			org.HasDryMill, data["has_dry_mill"] = true, true
		}
		if in.CanSetPrices {
			if err := writeCanSetPrices(ctx, tx, org.ID, true); err != nil {
				return err
			}
			data["can_set_prices"] = true
		}
		if err := writeRegulatorAccess(ctx, tx, org.ID, in.RegulatorAccess); err != nil {
			return err
		}
		if len(in.RegulatorAccess) > 0 {
			data["regulator_access"] = in.RegulatorAccess
		}
		if in.Admin != nil {
			memberID, err := s.provisionAdmin(ctx, tx, org.ID, org.Type, *in.Admin)
			if err != nil {
				return err
			}
			data["admin_member_id"] = memberID
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: org.ID, ActorID: p.UserID, Action: "organization.create",
			EntityType: "organization", EntityID: org.ID, Data: data, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &org, nil
}

// ---------------------------------------------------------------------------
// Facilities
// ---------------------------------------------------------------------------

type GeoPoint = geo.Point

type Facility struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	Type           string    `json:"type"`
	Status         string    `json:"status"`
	Location       *GeoPoint `json:"location"`
	AdminArea      *string   `json:"admin_area"`
	// The branch this place belongs to, or null for the organization itself.
	BranchID  *uuid.UUID `json:"branch_id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

const facilityColumns = `id, organization_id, code, name, type, status,
  latitude, longitude, admin_area, branch_id, created_at, updated_at`

func scanFacility(row pgx.Row) (Facility, error) {
	var f Facility
	var lat, lng *float64
	err := row.Scan(&f.ID, &f.OrganizationID, &f.Code, &f.Name, &f.Type, &f.Status, &lat, &lng, &f.AdminArea,
		&f.BranchID, &f.CreatedAt, &f.UpdatedAt)
	if lat != nil && lng != nil {
		f.Location = &GeoPoint{Lat: *lat, Lng: *lng}
	}
	return f, err
}

type FacilityFilter struct {
	Type string
	// BranchID filters to one branch; "none" returns the facilities that belong
	// to the organization directly.
	BranchID string
}

// ListFacilities returns facilities the caller may read. Members whose
// facility.read grant is limited to certain sites only see those sites.
func (s *Service) ListFacilities(ctx context.Context, p *authz.Principal, f FacilityFilter, page httpx.Page) (httpx.List[Facility], error) {
	all, allowed := p.Grants.FacilityScope("facility.read")
	var items []Facility
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var branch *uuid.UUID
		noBranch := f.BranchID == "none"
		if !noBranch && f.BranchID != "" {
			id, err := uuid.Parse(f.BranchID)
			if err != nil {
				return httpx.FieldErr("branch_id", "must be a branch id, or \"none\"")
			}
			branch = &id
		}
		rows, err := tx.Query(ctx, `SELECT `+facilityColumns+` FROM facilities
		  WHERE organization_id = $1
		    AND ($2::bool OR id = ANY ($3::uuid[]))
		    AND ($4::text = '' OR type = $4)
		    AND ($5::uuid IS NULL OR branch_id = $5)
		    AND (NOT $6::bool OR branch_id IS NULL)
		    AND ($7::uuid IS NULL OR id < $7)
		  ORDER BY id DESC LIMIT $8`,
			p.OrgID, all, db.UUIDStrings(allowed), f.Type, branch, noBranch, page.After, page.Limit+1)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Facility, error) { return scanFacility(r) })
		return err
	})
	return httpx.NewList(items, page.Limit, func(f Facility) uuid.UUID { return f.ID }), err
}

func (s *Service) GetFacility(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Facility, error) {
	if !p.Grants.HasAt("facility.read", id) {
		return nil, httpx.ErrNotFound // do not reveal that the facility exists
	}
	var f Facility
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		f, err = scanFacility(tx.QueryRow(ctx,
			`SELECT `+facilityColumns+` FROM facilities WHERE id = $1 AND organization_id = $2`, id, p.OrgID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return &f, nil
}

type CreateFacilityInput struct {
	Code      string     `json:"code" binding:"required,max=32"`
	Name      string     `json:"name" binding:"required,max=200"`
	Type      string     `json:"type" binding:"required,oneof=collection_site washing_station dry_mill warehouse office"`
	AdminArea string     `json:"admin_area" binding:"max=300"`
	Location  *GeoPoint  `json:"location"`
	BranchID  *uuid.UUID `json:"branch_id"`
}

func (s *Service) CreateFacility(ctx context.Context, p *authz.Principal, in CreateFacilityInput, m Meta) (*Facility, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	lat, lng := latLng(in.Location)
	var f Facility
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		f, err = scanFacility(tx.QueryRow(ctx,
			`INSERT INTO facilities (id, organization_id, code, name, type, admin_area, latitude, longitude, branch_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			 RETURNING `+facilityColumns,
			ids.New(), p.OrgID, code, strings.TrimSpace(in.Name), in.Type, db.NullString(strings.TrimSpace(in.AdminArea)),
			lat, lng, in.BranchID))
		if err != nil {
			// The composite key to branches means an id from another tenant, or
			// one that does not exist, fails here rather than linking wrongly.
			if db.IsForeignKeyViolation(err) {
				return httpx.FieldErr("branch_id", "that branch does not exist in this organization")
			}
			return translateUnique(err, "facility_code_taken", "A facility with this code already exists in the organization.")
		}
		if err := ensureStationBranch(ctx, tx, p, &f); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "facility.create",
			EntityType: "facility", EntityID: f.ID, Data: in, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &f, nil
}

type UpdateFacilityInput struct {
	Name      *string   `json:"name" binding:"omitempty,min=1,max=200"`
	Status    *string   `json:"status" binding:"omitempty,oneof=active inactive"`
	AdminArea *string   `json:"admin_area" binding:"omitempty,max=300"`
	Location  *GeoPoint `json:"location"`
	// Moves the facility to another branch. The zero uuid detaches it, putting
	// it back under the organization itself.
	BranchID *uuid.UUID `json:"branch_id"`
}

func (s *Service) UpdateFacility(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateFacilityInput, m Meta) (*Facility, error) {
	lat, lng := latLng(in.Location)
	var f Facility
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		f, err = scanFacility(tx.QueryRow(ctx,
			`UPDATE facilities SET
			   name       = COALESCE($3, name),
			   status     = COALESCE($4, status),
			   admin_area = COALESCE($5, admin_area),
			   latitude   = COALESCE($6, latitude),
			   longitude  = COALESCE($7, longitude),
			   branch_id  = CASE WHEN $8::uuid IS NULL THEN branch_id
			                     WHEN $8 = '00000000-0000-0000-0000-000000000000'::uuid THEN NULL
			                     ELSE $8 END,
			   updated_at = now()
			 WHERE id = $1 AND organization_id = $2
			 RETURNING `+facilityColumns,
			id, p.OrgID, in.Name, in.Status, in.AdminArea, lat, lng, in.BranchID))
		if db.IsForeignKeyViolation(err) {
			return httpx.FieldErr("branch_id", "that branch does not exist in this organization")
		}
		if err != nil {
			return err
		}
		if err := ensureStationBranch(ctx, tx, p, &f); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "facility.update",
			EntityType: "facility", EntityID: f.ID, Data: in, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// ensureStationBranch gives a washing station without a branch one of its own: the station is the
// branch, and the collection sites that feed it are put in it. A branch of the station's code that
// has no station yet is taken as the one meant.
func ensureStationBranch(ctx context.Context, tx pgx.Tx, p *authz.Principal, f *Facility) error {
	if f.Type != "washing_station" || f.BranchID != nil {
		return nil
	}
	var branch uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT b.id FROM branches b WHERE b.organization_id = $1 AND b.code = $2
		    AND NOT EXISTS (SELECT 1 FROM facilities x WHERE x.branch_id = b.id AND x.type = 'washing_station')`,
		p.OrgID, f.Code).Scan(&branch)
	if errors.Is(err, pgx.ErrNoRows) {
		branch = ids.New()
		code := f.Code
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE organization_id = $1 AND code = $2)`,
			p.OrgID, code).Scan(&taken); err != nil {
			return err
		}
		if taken {
			code = code[:min(len(code), 23)] + "-" + strings.ToUpper(branch.String()[28:])
		}
		_, err = tx.Exec(ctx, `INSERT INTO branches (id, organization_id, code, name, created_by) VALUES ($1, $2, $3, $4, $5)`,
			branch, p.OrgID, code, f.Name, p.UserID)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE facilities SET branch_id = $2 WHERE id = $1`, f.ID, branch); err != nil {
		return err
	}
	f.BranchID = &branch
	return nil
}

func latLng(g *GeoPoint) (lat, lng *float64) {
	if g == nil {
		return nil, nil
	}
	return &g.Lat, &g.Lng
}

// optString turns an empty string into NULL, so a field nobody filled in is
// absent rather than blank.
func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

func translateUnique(err error, code, detail string) error {
	if db.IsUniqueViolation(err) {
		return httpx.Conflict(code, detail)
	}
	return err
}

// writeRegulatorAccess makes grants the whole of what the regulator may see: it replaces whatever was
// there. Every target must be an existing cooperative.
func writeRegulatorAccess(ctx context.Context, tx pgx.Tx, regulatorID uuid.UUID, grants []RegulatorGrant) error {
	if _, err := tx.Exec(ctx, `DELETE FROM regulator_access WHERE regulator_id = $1`, regulatorID); err != nil {
		return err
	}
	for _, g := range grants {
		var isCoop bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE id = $1 AND type = 'cooperative')`,
			g.CooperativeID).Scan(&isCoop); err != nil {
			return err
		}
		if !isCoop {
			return httpx.FieldErr("regulator_access", "every organization listed must be an existing cooperative")
		}
		for _, scope := range g.Scopes {
			if _, err := tx.Exec(ctx,
				`INSERT INTO regulator_access (regulator_id, cooperative_id, scope) VALUES ($1, $2, $3)
				 ON CONFLICT DO NOTHING`, regulatorID, g.CooperativeID, scope); err != nil {
				return err
			}
		}
	}
	return nil
}

// RegulatorAccess is what a regulator is granted now.
func (s *Service) RegulatorAccess(ctx context.Context, p *authz.Principal, regulatorID uuid.UUID) ([]RegulatorGrant, error) {
	out := []RegulatorGrant{}
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := mustBeRegulator(ctx, tx, regulatorID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx,
			`SELECT cooperative_id, array_agg(scope ORDER BY scope) FROM regulator_access
			  WHERE regulator_id = $1 GROUP BY cooperative_id`, regulatorID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RegulatorGrant, error) {
			var g RegulatorGrant
			return g, r.Scan(&g.CooperativeID, &g.Scopes)
		})
		return err
	})
	return out, err
}

func mayDeclareDryMill(p *authz.Principal) error {
	if !p.IsSystemAdmin() {
		return httpx.Forbidden("platform_admin_required", "Only the platform administrator may say a cooperative has a dry mill.")
	}
	return nil
}

// writeHasDryMill records whether a cooperative mills its own parchment. One that does and has no
// dry mill site yet is given one, since its dry mill roles can only be held at such a site.
func writeHasDryMill(ctx context.Context, tx pgx.Tx, id uuid.UUID, has bool) error {
	if _, err := tx.Exec(ctx, `UPDATE organizations SET has_dry_mill = $2, updated_at = now() WHERE id = $1`, id, has); err != nil || !has {
		return err
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO facilities (id, organization_id, code, name, type)
		 SELECT $2::uuid, $1::uuid, CASE WHEN EXISTS (SELECT 1 FROM facilities WHERE organization_id = $1::uuid AND code = 'DRYMILL')
		                     THEN 'DRYMILL-' || upper(right($2::uuid::text, 4)) ELSE 'DRYMILL' END, 'Dry mill', 'dry_mill'
		  WHERE NOT EXISTS (SELECT 1 FROM facilities WHERE organization_id = $1::uuid AND type = 'dry_mill')`, id, ids.New())
	return err
}

// mayAllowPrices keeps the switch for minimum prices with the platform administrator.
func mayAllowPrices(p *authz.Principal) error {
	if !p.IsSystemAdmin() {
		return httpx.Forbidden("platform_admin_required", "Only the platform administrator may allow a regulator to set prices.")
	}
	return nil
}

func writeCanSetPrices(ctx context.Context, tx pgx.Tx, regulatorID uuid.UUID, allowed bool) error {
	_, err := tx.Exec(ctx, `UPDATE organizations SET can_set_prices = $2, updated_at = now() WHERE id = $1`, regulatorID, allowed)
	return err
}

// CanSetPrices says whether a regulator may keep minimum prices.
func (s *Service) CanSetPrices(ctx context.Context, p *authz.Principal, regulatorID uuid.UUID) (bool, error) {
	var allowed bool
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT can_set_prices FROM organizations WHERE id = $1`, regulatorID).Scan(&allowed)
	})
	return allowed, err
}

// SetRegulatorAccess replaces what a regulator may see, and, where canSetPrices is given, whether it
// may keep minimum prices.
func (s *Service) SetRegulatorAccess(ctx context.Context, p *authz.Principal, regulatorID uuid.UUID, grants []RegulatorGrant, canSetPrices *bool, m Meta) error {
	return db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if err := mustBeRegulator(ctx, tx, regulatorID); err != nil {
			return err
		}
		if err := writeRegulatorAccess(ctx, tx, regulatorID, grants); err != nil {
			return err
		}
		data := map[string]any{"regulator_access": grants}
		if canSetPrices != nil {
			var was bool
			if err := tx.QueryRow(ctx, `SELECT can_set_prices FROM organizations WHERE id = $1 FOR UPDATE`, regulatorID).Scan(&was); err != nil {
				return err
			}
			if was != *canSetPrices {
				if err := mayAllowPrices(p); err != nil {
					return err
				}
				if err := writeCanSetPrices(ctx, tx, regulatorID, *canSetPrices); err != nil {
					return err
				}
				data["can_set_prices"] = *canSetPrices
			}
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: regulatorID, ActorID: p.UserID, Action: "organization.regulator_access",
			EntityType: "organization", EntityID: regulatorID, Data: data, RequestID: m.RequestID})
	})
}

func mustBeRegulator(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE id = $1 AND type = 'regulator')`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("regulator_not_found", "No such regulator.")
	}
	return nil
}

// UpdateDetailsInput is everything about an organization that can be corrected after it was registered.
// The code is not here: it appears in reports. Changing the type clears what was set up for the old one.
type UpdateDetailsInput struct {
	Type            string `json:"type" binding:"required,oneof=cooperative washing_station processor exporter transport_company regulator other"`
	Name            string `json:"name" binding:"required,max=200"`
	Level           string `json:"level" binding:"required,oneof=public private semi_private"`
	District        string `json:"district" binding:"max=100"`
	Sector          string `json:"sector" binding:"max=100"`
	Cell            string `json:"cell" binding:"max=100"`
	ContactName     string `json:"contact_name" binding:"max=200"`
	ContactPhone    string `json:"contact_phone" binding:"max=32"`
	ContactEmail    string `json:"contact_email" binding:"omitempty,email,max=320"`
	Timezone        string `json:"timezone" binding:"required,max=64"`
	DefaultCurrency string `json:"default_currency" binding:"required,len=3"`
	// HasDryMill is left as it is when absent; only the platform administrator may change it.
	HasDryMill *bool `json:"has_dry_mill"`
}

// UpdateDetails replaces an organization's details with those given.
func (s *Service) UpdateDetails(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateDetailsInput, m Meta) (*Organization, error) {
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return nil, httpx.FieldErr("timezone", "must be an IANA time zone, e.g. Africa/Kigali")
	}
	phone := strings.TrimSpace(in.ContactPhone)
	if phone != "" {
		normalized, ok := contact.NormalizePhone(phone)
		if !ok {
			return nil, httpx.FieldErr("contact_phone", "must be a phone number, e.g. 0788123456")
		}
		phone = normalized
	}
	var org Organization
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var status, was string
		var hadMill bool
		if err := tx.QueryRow(ctx, `SELECT status, type, has_dry_mill FROM organizations WHERE id = $1 FOR UPDATE`, id).Scan(&status, &was, &hadMill); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound("organization_not_found", "No such organization.")
			}
			return err
		}
		if status == "closed" {
			return httpx.Conflict("organization_closed", "This organization is closed and cannot be changed.")
		}
		if was != in.Type {
			// Access was granted to a regulator, or over a cooperative; neither survives the change.
			if _, err := tx.Exec(ctx, `DELETE FROM regulator_access WHERE regulator_id = $1 OR cooperative_id = $1`, id); err != nil {
				return err
			}
			if err := writeCanSetPrices(ctx, tx, id, false); err != nil {
				return err
			}
		}
		hasMill := hadMill
		if in.HasDryMill != nil && *in.HasDryMill != hadMill {
			if err := mayDeclareDryMill(p); err != nil {
				return err
			}
			hasMill = *in.HasDryMill
		}
		if hasMill && in.Type != "cooperative" {
			if in.HasDryMill != nil && *in.HasDryMill {
				return httpx.FieldErr("has_dry_mill", "only a cooperative has a dry mill")
			}
			hasMill = false
		}
		if hasMill != hadMill {
			if err := writeHasDryMill(ctx, tx, id, hasMill); err != nil {
				return err
			}
		}
		var err error
		org, err = scanOrg(tx.QueryRow(ctx,
			`UPDATE organizations SET type = $12, name = $2, level = $3, district = $4, sector = $5, cell = $6,
			   contact_name = $7, contact_phone = $8, contact_email = $9, timezone = $10, default_currency = $11,
			   updated_at = now()
			 WHERE id = $1 RETURNING `+orgColumns,
			id, strings.TrimSpace(in.Name), in.Level, optString(in.District), optString(in.Sector), optString(in.Cell),
			optString(in.ContactName), optString(phone), optString(contact.NormalizeEmail(in.ContactEmail)),
			in.Timezone, strings.ToUpper(in.DefaultCurrency), in.Type))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: id, ActorID: p.UserID, Action: "organization.update",
			EntityType: "organization", EntityID: id, Data: map[string]any{"name": org.Name, "level": org.Level, "type": org.Type, "was_type": was, "has_dry_mill": org.HasDryMill},
			RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &org, nil
}
