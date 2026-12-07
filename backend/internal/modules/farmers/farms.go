package farmers

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/audit"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/geo"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/ids"
)

// ---------------------------------------------------------------------------
// Farms / plots
// ---------------------------------------------------------------------------

const farmColumns = `id, farmer_id, name, area_hectares::text, tree_count, varieties,
  latitude, longitude, boundary::text, altitude_m, status, created_at, updated_at`

func scanFarm(row pgx.Row) (Farm, error) {
	var f Farm
	var lat, lng *float64
	var boundary *string
	err := row.Scan(&f.ID, &f.FarmerID, &f.Name, &f.AreaHectares, &f.TreeCount, &f.Varieties,
		&lat, &lng, &boundary, &f.AltitudeM, &f.Status, &f.CreatedAt, &f.UpdatedAt)
	if lat != nil && lng != nil {
		f.Location = &geo.Point{Lat: *lat, Lng: *lng}
	}
	if boundary != nil {
		f.Boundary = json.RawMessage(*boundary)
	}
	if f.Varieties == nil {
		f.Varieties = []string{}
	}
	f.EUDRStatus = eudrStatus(f)
	return f, err
}

func listFarms(ctx context.Context, tx pgx.Tx, farmerID uuid.UUID) ([]Farm, error) {
	rows, err := tx.Query(ctx, `SELECT `+farmColumns+` FROM farms WHERE farmer_id = $1 ORDER BY created_at, id`, farmerID)
	if err != nil {
		return nil, err
	}
	farms, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Farm, error) { return scanFarm(r) })
	if farms == nil {
		farms = []Farm{}
	}
	return farms, err
}

func validateHectares(raw string) (*string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, nil
	}
	if !hectaresPattern.MatchString(v) || strings.Trim(v, "0.") == "" {
		return nil, httpx.FieldErr("area_hectares", `must be a positive decimal string with up to 4 decimals, e.g. "0.75"`)
	}
	return &v, nil
}

func validateBoundary(raw json.RawMessage) (*string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if err := geo.ValidateBoundary(raw); err != nil {
		return nil, httpx.FieldErr("boundary", err.Error())
	}
	s := string(raw)
	return &s, nil
}

func cleanVarieties(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	return out
}

func (s *Service) AddFarm(ctx context.Context, p *authz.Principal, farmerID uuid.UUID, in FarmInput, m Meta) (*Farm, error) {
	area, err := validateHectares(in.AreaHectares)
	if err != nil {
		return nil, err
	}
	boundary, err := validateBoundary(in.Boundary)
	if err != nil {
		return nil, err
	}
	var lat, lng *float64
	if in.Location != nil {
		lat, lng = &in.Location.Lat, &in.Location.Lng
	}
	var out Farm
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := farmerForWrite(ctx, tx, p, farmerID, "farmer.update"); err != nil {
			return err
		}
		id := ids.New()
		out, err = scanFarm(tx.QueryRow(ctx,
			`INSERT INTO farms (id, organization_id, farmer_id, name, area_hectares, tree_count, varieties,
			   latitude, longitude, boundary, altitude_m)
			 VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8, $9, $10::jsonb, $11)
			 RETURNING `+farmColumns,
			id, p.OrgID, farmerID, strings.TrimSpace(in.Name), area, in.TreeCount, cleanVarieties(in.Varieties),
			lat, lng, boundary, in.AltitudeM))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farm.create",
			EntityType: "farm", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"farmer_id": farmerID, "area_hectares": area, "has_boundary": boundary != nil}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) UpdateFarm(ctx context.Context, p *authz.Principal, farmerID, farmID uuid.UUID, in UpdateFarmInput, m Meta) (*Farm, error) {
	var out Farm
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := farmerForWrite(ctx, tx, p, farmerID, "farmer.update"); err != nil {
			return err
		}
		f, err := scanFarm(tx.QueryRow(ctx,
			`SELECT `+farmColumns+` FROM farms WHERE id = $1 AND farmer_id = $2 FOR UPDATE`, farmID, farmerID))
		if err != nil {
			return err
		}
		changed := []string{}
		if in.Name != nil {
			f.Name = strings.TrimSpace(*in.Name)
			changed = append(changed, "name")
		}
		if in.AreaHectares != nil {
			if f.AreaHectares, err = validateHectares(*in.AreaHectares); err != nil {
				return err
			}
			changed = append(changed, "area_hectares")
		}
		if in.TreeCount != nil {
			f.TreeCount = in.TreeCount
			changed = append(changed, "tree_count")
		}
		if in.Varieties != nil {
			f.Varieties = cleanVarieties(in.Varieties)
			changed = append(changed, "varieties")
		}
		if in.Location != nil {
			f.Location = in.Location
			changed = append(changed, "location")
		}
		boundary := (*string)(nil)
		if f.Boundary != nil {
			b := string(f.Boundary)
			boundary = &b
		}
		if in.ClearBoundary {
			boundary = nil
			changed = append(changed, "boundary")
		} else if len(in.Boundary) > 0 && string(in.Boundary) != "null" {
			if boundary, err = validateBoundary(in.Boundary); err != nil {
				return err
			}
			changed = append(changed, "boundary")
		}
		if in.AltitudeM != nil {
			f.AltitudeM = in.AltitudeM
			changed = append(changed, "altitude_m")
		}
		if in.Status != nil {
			f.Status = *in.Status
			changed = append(changed, "status")
		}
		var lat, lng *float64
		if f.Location != nil {
			lat, lng = &f.Location.Lat, &f.Location.Lng
		}
		out, err = scanFarm(tx.QueryRow(ctx,
			`UPDATE farms SET name = $2, area_hectares = $3::numeric, tree_count = $4, varieties = $5,
			   latitude = $6, longitude = $7, boundary = $8::jsonb, altitude_m = $9, status = $10, updated_at = now()
			 WHERE id = $1 RETURNING `+farmColumns,
			farmID, f.Name, f.AreaHectares, f.TreeCount, f.Varieties, lat, lng, boundary, f.AltitudeM, f.Status))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farm.update",
			EntityType: "farm", EntityID: farmID, RequestID: m.RequestID,
			Data: map[string]any{"farmer_id": farmerID, "changed_fields": changed}})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ---------------------------------------------------------------------------
// Consents (append-only history)
// ---------------------------------------------------------------------------

func insertConsent(ctx context.Context, tx pgx.Tx, p *authz.Principal, farmerID uuid.UUID, c ConsentInput) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO farmer_consents (id, organization_id, farmer_id, consent_type, granted, method, notes, recorded_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		ids.New(), p.OrgID, farmerID, c.ConsentType, *c.Granted, c.Method, optString(c.Notes), p.UserID)
	return err
}

const consentColumns = `id, consent_type, granted, method, notes, recorded_by, recorded_at`

func scanConsent(r pgx.CollectableRow) (Consent, error) {
	var c Consent
	err := r.Scan(&c.ID, &c.ConsentType, &c.Granted, &c.Method, &c.Notes, &c.RecordedBy, &c.RecordedAt)
	return c, err
}

func currentConsents(ctx context.Context, tx pgx.Tx, farmerID uuid.UUID) ([]Consent, error) {
	rows, err := tx.Query(ctx,
		`SELECT DISTINCT ON (consent_type) `+consentColumns+`
		   FROM farmer_consents WHERE farmer_id = $1
		  ORDER BY consent_type, recorded_at DESC, id DESC`, farmerID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, scanConsent)
	if out == nil {
		out = []Consent{}
	}
	return out, err
}

func (s *Service) RecordConsent(ctx context.Context, p *authz.Principal, farmerID uuid.UUID, in ConsentInput, m Meta) ([]Consent, error) {
	var out []Consent
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if _, err := farmerForWrite(ctx, tx, p, farmerID, "farmer.update"); err != nil {
			return err
		}
		if err := insertConsent(ctx, tx, p, farmerID, in); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer.consent",
			EntityType: "farmer", EntityID: farmerID, RequestID: m.RequestID,
			Data: map[string]any{"consent_type": in.ConsentType, "granted": *in.Granted, "method": in.Method}}); err != nil {
			return err
		}
		var err error
		out, err = currentConsents(ctx, tx, farmerID)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Farmer groups
// ---------------------------------------------------------------------------

const groupColumns = `id, code, name, facility_id, status, created_at, updated_at`

func scanGroup(r pgx.Row) (Group, error) {
	var g Group
	err := r.Scan(&g.ID, &g.Code, &g.Name, &g.FacilityID, &g.Status, &g.CreatedAt, &g.UpdatedAt)
	return g, err
}

func (s *Service) ListGroups(ctx context.Context, p *authz.Principal) ([]Group, error) {
	var out []Group
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+groupColumns+` FROM farmer_groups WHERE organization_id = $1 ORDER BY name`, p.OrgID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Group, error) { return scanGroup(r) })
		return err
	})
	if out == nil {
		out = []Group{}
	}
	return out, err
}

func (s *Service) CreateGroup(ctx context.Context, p *authz.Principal, in GroupInput, m Meta) (*Group, error) {
	code, err := httpx.NormalizeCode("code", in.Code, 1)
	if err != nil {
		return nil, err
	}
	var out Group
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		id := ids.New()
		out, err = scanGroup(tx.QueryRow(ctx,
			`INSERT INTO farmer_groups (id, organization_id, code, name, facility_id) VALUES ($1, $2, $3, $4, $5)
			 RETURNING `+groupColumns, id, p.OrgID, code, strings.TrimSpace(in.Name), in.FacilityID))
		if err != nil {
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("group_code_taken", "A farmer group with this code already exists.")
			}
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_group.create",
			EntityType: "farmer_group", EntityID: id, Data: in, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) UpdateGroup(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateGroupInput, m Meta) (*Group, error) {
	var out Group
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = scanGroup(tx.QueryRow(ctx,
			`UPDATE farmer_groups SET name = COALESCE($3, name), facility_id = COALESCE($4, facility_id),
			   status = COALESCE($5, status), updated_at = now()
			 WHERE id = $1 AND organization_id = $2 RETURNING `+groupColumns,
			id, p.OrgID, in.Name, in.FacilityID, in.Status))
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer_group.update",
			EntityType: "farmer_group", EntityID: id, Data: in, RequestID: m.RequestID})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
