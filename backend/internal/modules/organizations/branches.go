package organizations

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/contact"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// Branch groups the facilities that work together: the collection sites that
// feed a washing station, the station itself, and its warehouse. A facility
// with no branch belongs to the organization directly. See ADR 0002.
type Branch struct {
	ID                 uuid.UUID `json:"id"`
	OrganizationID     uuid.UUID `json:"organization_id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	RegistrationNumber *string   `json:"registration_number"`
	District           *string   `json:"district"`
	Sector             *string   `json:"sector"`
	Cell               *string   `json:"cell"`
	ContactName        *string   `json:"contact_name"`
	ContactPhone       *string   `json:"contact_phone"`
	ContactEmail       *string   `json:"contact_email"`
	Status             string    `json:"status"`
	Notes              *string   `json:"notes"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

const branchColumns = `id, organization_id, code, name, registration_number,
  district, sector, cell, contact_name, contact_phone, contact_email, status, notes, created_at, updated_at`

func scanBranch(row pgx.Row) (Branch, error) {
	var b Branch
	err := row.Scan(&b.ID, &b.OrganizationID, &b.Code, &b.Name, &b.RegistrationNumber,
		&b.District, &b.Sector, &b.Cell, &b.ContactName, &b.ContactPhone, &b.ContactEmail,
		&b.Status, &b.Notes, &b.CreatedAt, &b.UpdatedAt)
	return b, err
}

// ListBranches returns the organization's branches. They are reference data
// that names a facility's owner, so anyone who may read facilities gets all of
// them rather than a site-filtered subset.
func (s *Service) ListBranches(ctx context.Context, p *authz.Principal) ([]Branch, error) {
	var items []Branch
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT `+branchColumns+` FROM branches WHERE organization_id = $1 ORDER BY name`, p.OrgID)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Branch, error) { return scanBranch(r) })
		return err
	})
	if items == nil {
		items = []Branch{}
	}
	return items, err
}

func (s *Service) GetBranch(ctx context.Context, p *authz.Principal, id uuid.UUID) (*Branch, error) {
	var b Branch
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		b, err = scanBranch(tx.QueryRow(ctx,
			`SELECT `+branchColumns+` FROM branches WHERE id = $1 AND organization_id = $2`, id, p.OrgID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

type BranchInput struct {
	Code               string `json:"code" binding:"required,max=32"`
	Name               string `json:"name" binding:"required,max=200"`
	RegistrationNumber string `json:"registration_number" binding:"max=64"`
	District           string `json:"district" binding:"max=100"`
	Sector             string `json:"sector" binding:"max=100"`
	Cell               string `json:"cell" binding:"max=100"`
	ContactName        string `json:"contact_name" binding:"max=200"`
	ContactPhone       string `json:"contact_phone" binding:"max=32"`
	ContactEmail       string `json:"contact_email" binding:"omitempty,email,max=320"`
	Notes              string `json:"notes" binding:"max=1000"`
}

func (s *Service) CreateBranch(ctx context.Context, p *authz.Principal, in BranchInput, m Meta) (*Branch, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	phone, err := branchPhone(in.ContactPhone)
	if err != nil {
		return nil, err
	}

	var b Branch
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		created, err := scanBranch(tx.QueryRow(ctx,
			`INSERT INTO branches (id, organization_id, code, name, registration_number,
			   district, sector, cell, contact_name, contact_phone, contact_email, notes, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING `+branchColumns,
			ids.New(), p.OrgID, code, strings.TrimSpace(in.Name), optString(in.RegistrationNumber),
			optString(in.District), optString(in.Sector), optString(in.Cell),
			optString(in.ContactName), phone, optString(contact.NormalizeEmail(in.ContactEmail)),
			optString(in.Notes), p.UserID))
		if err != nil {
			return translateUnique(err, "branch_code_taken", "A branch with this code already exists.")
		}
		b = created
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "branch.create",
			EntityType: "branch", EntityID: b.ID,
			Data: map[string]any{"code": b.Code, "name": b.Name}, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

type UpdateBranchInput struct {
	Name               *string `json:"name" binding:"omitempty,min=1,max=200"`
	RegistrationNumber *string `json:"registration_number" binding:"omitempty,max=64"`
	District           *string `json:"district" binding:"omitempty,max=100"`
	Sector             *string `json:"sector" binding:"omitempty,max=100"`
	Cell               *string `json:"cell" binding:"omitempty,max=100"`
	ContactName        *string `json:"contact_name" binding:"omitempty,max=200"`
	ContactPhone       *string `json:"contact_phone" binding:"omitempty,max=32"`
	ContactEmail       *string `json:"contact_email" binding:"omitempty,email,max=320"`
	Notes              *string `json:"notes" binding:"omitempty,max=1000"`
	Status             *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

// UpdateBranch changes only the fields present in the request. A branch is not
// deleted: setting it inactive keeps its history and its facilities, which stay
// where they are and keep working.
func (s *Service) UpdateBranch(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateBranchInput, m Meta) (*Branch, error) {
	var phone *string
	if in.ContactPhone != nil {
		normalized, err := branchPhone(*in.ContactPhone)
		if err != nil {
			return nil, err
		}
		// An empty string clears the number; COALESCE below would keep the old
		// one, so pass through a value the query can tell apart.
		phone = normalized
		if normalized == nil {
			empty := ""
			phone = &empty
		}
	}

	var b Branch
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		updated, err := scanBranch(tx.QueryRow(ctx,
			`UPDATE branches SET
			   name                = COALESCE($3, name),
			   registration_number = COALESCE($4, registration_number),
			   district            = COALESCE($5, district),
			   sector              = COALESCE($6, sector),
			   cell                = COALESCE($7, cell),
			   contact_name        = COALESCE($8, contact_name),
			   contact_phone       = CASE WHEN $9::text IS NULL THEN contact_phone
			                              WHEN $9 = '' THEN NULL ELSE $9 END,
			   contact_email       = COALESCE($10, contact_email),
			   notes               = COALESCE($11, notes),
			   status              = COALESCE($12, status),
			   updated_at          = now()
			 WHERE id = $1 AND organization_id = $2 RETURNING `+branchColumns,
			id, p.OrgID, in.Name, in.RegistrationNumber, in.District, in.Sector, in.Cell,
			in.ContactName, phone, normalizeEmailPtr(in.ContactEmail), in.Notes, in.Status))
		if err != nil {
			return err
		}
		b = updated
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "branch.update",
			EntityType: "branch", EntityID: id, Data: map[string]any{"status": b.Status}, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// branchPhone normalizes a contact number to E.164, as everywhere else, so one
// branch is never reachable under two spellings of the same number.
func branchPhone(raw string) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	normalized, ok := contact.NormalizePhone(raw)
	if !ok {
		return nil, httpx.FieldErr("contact_phone", "must be a phone number, e.g. 0788123456")
	}
	return &normalized, nil
}

func normalizeEmailPtr(v *string) *string {
	if v == nil {
		return nil
	}
	e := contact.NormalizeEmail(*v)
	return &e
}
