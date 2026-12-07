package farmers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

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
)

type Service struct {
	pool *pgxpool.Pool
	pii  *pii.Protector
}

func NewService(pool *pgxpool.Pool, protector *pii.Protector) *Service {
	return &Service{pool: pool, pii: protector}
}

type Meta struct{ RequestID string }

var (
	errMerged      = httpx.Conflict("farmer_merged", "This farmer was merged into another record; use merged_into_id.")
	errNotYourSite = httpx.Forbidden("permission_denied", "You do not have this permission at the farmer's collection site.")
)

const farmerColumns = `id, farmer_number, full_name, gender, year_of_birth, phone, national_id_last4,
  home_facility_id, group_id, province, district, sector, cell, village,
  membership_status, membership_date::text, payout_method, payout_account, status, merged_into_id,
  created_at, updated_at`

func scanFarmer(row pgx.Row) (Farmer, error) {
	var f Farmer
	var last4 *string
	err := row.Scan(&f.ID, &f.FarmerNumber, &f.FullName, &f.Gender, &f.YearOfBirth, &f.Phone, &last4,
		&f.HomeFacilityID, &f.GroupID, &f.Province, &f.District, &f.Sector, &f.Cell, &f.Village,
		&f.MembershipStatus, &f.MembershipDate, &f.PayoutMethod, &f.PayoutAccount, &f.Status, &f.MergedIntoID,
		&f.CreatedAt, &f.UpdatedAt)
	if last4 != nil {
		m := "****" + *last4
		f.NationalIDMasked = &m
	}
	return f, err
}

func getFarmer(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID, forUpdate bool) (Farmer, error) {
	q := `SELECT ` + farmerColumns + ` FROM farmers WHERE id = $1 AND organization_id = $2`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	return scanFarmer(tx.QueryRow(ctx, q, id, orgID))
}

// loadDetail returns a farmer with farms and current consents.
func loadDetail(ctx context.Context, tx pgx.Tx, orgID, id uuid.UUID) (*FarmerDetail, error) {
	f, err := getFarmer(ctx, tx, orgID, id, false)
	if err != nil {
		return nil, err
	}
	d := &FarmerDetail{Farmer: f}
	if d.Farms, err = listFarms(ctx, tx, id); err != nil {
		return nil, err
	}
	if d.Consents, err = currentConsents(ctx, tx, id); err != nil {
		return nil, err
	}
	return d, nil
}

// ---------------------------------------------------------------------------
// Personal data
// ---------------------------------------------------------------------------

type nationalID struct {
	encrypted, index, last4 *string
}

// protectNationalID validates, encrypts and indexes a national ID. An empty
// input yields all-nil fields (no national ID).
func (s *Service) protectNationalID(orgID uuid.UUID, raw string) (nationalID, error) {
	v := normalizeNationalID(raw)
	if v == "" {
		return nationalID{}, nil
	}
	if !nationalIDPattern.MatchString(v) {
		return nationalID{}, httpx.FieldErr("national_id", "must be 6-32 letters or digits")
	}
	enc, err := s.pii.Encrypt(v, orgID.String())
	if err != nil {
		return nationalID{}, err
	}
	idx := s.pii.BlindIndex(orgID.String(), v)
	last4 := v[len(v)-4:]
	return nationalID{encrypted: &enc, index: &idx, last4: &last4}, nil
}

func normalizePhoneField(raw string) (*string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	p, ok := contact.NormalizePhone(raw)
	if !ok {
		return nil, httpx.FieldErr("phone", "must be a valid phone number, e.g. 0788123456")
	}
	return &p, nil
}

// ---------------------------------------------------------------------------
// Duplicate detection
// ---------------------------------------------------------------------------

type dupQuery struct {
	nameSearch string
	phone      string
	nidIndex   string
	village    string
	excludeID  uuid.UUID
}

// findDuplicates looks across the whole organization (not just the caller's
// sites): the same farmer may already be registered at another site.
func findDuplicates(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, q dupQuery) ([]Candidate, error) {
	// Which farmers to look at is asked of farmer_duplicate_ids, which can use the
	// name index where a query under row-level security cannot (migration 000073).
	// Their details are still read through the policy.
	rows, err := tx.Query(ctx,
		`SELECT id, farmer_number, full_name, village, home_facility_id,
		        (phone IS NOT NULL AND phone = $3)                       AS same_phone,
		        (national_id_index IS NOT NULL AND national_id_index = $4) AS same_nid,
		        (village IS NOT NULL AND $5 <> '' AND lower(village) = lower($5)) AS same_village,
		        similarity(name_search, $2)                              AS sim
		   FROM farmers
		  WHERE organization_id = $1
		    AND id = ANY (ARRAY(SELECT farmer_duplicate_ids($1, $2, $3, $4, $6)))
		  ORDER BY sim DESC`,
		orgID, q.nameSearch, q.phone, q.nidIndex, q.village, q.excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Candidate{}
	for rows.Next() {
		var c Candidate
		var samePhone, sameNID, sameVillage bool
		var sim float32
		if err := rows.Scan(&c.FarmerID, &c.FarmerNumber, &c.FullName, &c.Village, &c.HomeFacilityID,
			&samePhone, &sameNID, &sameVillage, &sim); err != nil {
			return nil, err
		}
		c.Similarity = float64(int(sim*100)) / 100
		if sameNID {
			c.Reasons = append(c.Reasons, "same_national_id")
		}
		if samePhone {
			c.Reasons = append(c.Reasons, "same_phone")
		}
		switch {
		case sim >= 0.8:
			c.Reasons = append(c.Reasons, "very_similar_name")
		case sim >= 0.55 && sameVillage:
			c.Reasons = append(c.Reasons, "similar_name_same_village")
		}
		if len(c.Reasons) > 0 {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func hasReason(cs []Candidate, reason string) []Candidate {
	var out []Candidate
	for _, c := range cs {
		for _, r := range c.Reasons {
			if r == reason {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

func (s *Service) CheckDuplicates(ctx context.Context, p *authz.Principal, in DuplicateCheckInput) ([]Candidate, error) {
	q := dupQuery{nameSearch: NormalizeName(in.FullName), village: strings.TrimSpace(in.Village)}
	if phone, err := normalizePhoneField(in.Phone); err != nil {
		return nil, err
	} else if phone != nil {
		q.phone = *phone
	}
	if v := normalizeNationalID(in.NationalID); v != "" {
		q.nidIndex = s.pii.BlindIndex(p.OrgID.String(), v)
	}
	if in.ExcludeID != nil {
		q.excludeID = *in.ExcludeID
	}
	var out []Candidate
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		var err error
		out, err = findDuplicates(ctx, tx, p.OrgID, q)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Create
// ---------------------------------------------------------------------------

// Create registers a farmer. It returns created=false when the request
// replays a client-generated ID that already exists (offline retry).
func (s *Service) Create(ctx context.Context, p *authz.Principal, in CreateFarmerInput, m Meta) (*FarmerDetail, bool, error) {
	home := *in.HomeFacilityID
	if !p.Grants.HasAt("farmer.create", home) {
		return nil, false, httpx.Forbidden("permission_denied", "You cannot register farmers at this collection site.")
	}
	phone, err := normalizePhoneField(in.Phone)
	if err != nil {
		return nil, false, err
	}
	nid, err := s.protectNationalID(p.OrgID, in.NationalID)
	if err != nil {
		return nil, false, err
	}
	nameSearch := NormalizeName(in.FullName)
	if nameSearch == "" {
		return nil, false, httpx.FieldErr("full_name", "must contain letters")
	}

	var out *FarmerDetail
	created := false
	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if in.ID != nil {
			existing, err := loadDetail(ctx, tx, p.OrgID, *in.ID)
			if err == nil {
				if !p.Grants.HasAt("farmer.read", existing.HomeFacilityID) {
					return httpx.Conflict("id_in_use", "A farmer with this id already exists.")
				}
				out = existing
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if err := checkCollectionSite(ctx, tx, p.OrgID, home, "home_facility_id"); err != nil {
			return err
		}
		if in.GroupID != nil {
			if err := checkGroup(ctx, tx, p.OrgID, *in.GroupID); err != nil {
				return err
			}
		}

		q := dupQuery{nameSearch: nameSearch, village: strings.TrimSpace(in.Village)}
		if phone != nil {
			q.phone = *phone
		}
		if nid.index != nil {
			q.nidIndex = *nid.index
		}
		dups, err := findDuplicates(ctx, tx, p.OrgID, q)
		if err != nil {
			return err
		}
		if same := hasReason(dups, "same_national_id"); len(same) > 0 {
			return &httpx.Error{Status: 409, Code: "duplicate_national_id",
				Detail:  "A farmer with this national ID is already registered in the cooperative.",
				Details: map[string]any{"candidates": same}}
		}
		if len(dups) > 0 && !in.AllowDuplicate {
			return &httpx.Error{Status: 409, Code: "possible_duplicate",
				Detail:  "Similar farmers already exist. Check the candidates; if this is a different person, resend with allow_duplicate=true.",
				Details: map[string]any{"candidates": dups}}
		}

		var n int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO farmer_number_counters (organization_id, last_value) VALUES ($1, 1)
			 ON CONFLICT (organization_id) DO UPDATE SET last_value = farmer_number_counters.last_value + 1
			 RETURNING last_value`, p.OrgID).Scan(&n); err != nil {
			return err
		}
		id := ids.New()
		if in.ID != nil {
			id = *in.ID
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO farmers (id, organization_id, farmer_number, full_name, name_search, gender, year_of_birth, phone,
			   national_id_encrypted, national_id_index, national_id_last4, home_facility_id, group_id,
			   province, district, sector, cell, village, membership_status, membership_date,
			   payout_method, payout_account, registered_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20::date, $21, $22, $23)`,
			id, p.OrgID, formatFarmerNumber(n), strings.TrimSpace(in.FullName), nameSearch, defaultStr(in.Gender, "unspecified"),
			in.YearOfBirth, phone, nid.encrypted, nid.index, nid.last4, home, in.GroupID,
			optString(in.Province), optString(in.District), optString(in.Sector), optString(in.Cell), optString(in.Village),
			defaultStr(in.MembershipStatus, "member"), optString(in.MembershipDate),
			defaultStr(in.PayoutMethod, "cash"), optString(in.PayoutAccount), p.UserID); err != nil {
			if db.IsUniqueViolation(err) && nid.index != nil {
				return httpx.Conflict("duplicate_national_id", "A farmer with this national ID is already registered in the cooperative.")
			}
			return err
		}
		for _, c := range in.Consents {
			if err := insertConsent(ctx, tx, p, id, c); err != nil {
				return err
			}
		}
		dupIDs := make([]uuid.UUID, 0, len(dups))
		for _, d := range dups {
			dupIDs = append(dupIDs, d.FarmerID)
		}
		// Never put personal data (national ID, phone) in the audit log.
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer.create",
			EntityType: "farmer", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"farmer_number": formatFarmerNumber(n), "home_facility_id": home,
				"allow_duplicate": in.AllowDuplicate, "possible_duplicates": dupIDs}}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// ---------------------------------------------------------------------------
// Read
// ---------------------------------------------------------------------------

func (s *Service) Get(ctx context.Context, p *authz.Principal, id uuid.UUID) (*FarmerDetail, error) {
	var out *FarmerDetail
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		f, err := loadDetail(ctx, tx, p.OrgID, id)
		if err != nil {
			return err
		}
		if !p.Grants.HasAt("farmer.read", f.HomeFacilityID) {
			return httpx.ErrNotFound
		}
		out = f
		return nil
	})
	return out, err
}

type ListFilter struct {
	Search     string
	Status     string
	FacilityID *uuid.UUID
	GroupID    *uuid.UUID
}

type sqlBuilder struct {
	where []string
	args  []any
}

func (b *sqlBuilder) arg(v any) string {
	b.args = append(b.args, v)
	return fmt.Sprintf("$%d", len(b.args))
}

// List returns farmers whose home site the caller may read. A search matches a
// phone number, a farmer number (F000123) or name words in any order; search
// results are ranked by name similarity and are not paginated.
func (s *Service) List(ctx context.Context, p *authz.Principal, f ListFilter, page httpx.Page) (httpx.List[Farmer], error) {
	all, allowed := p.Grants.FacilityScope("farmer.read")
	b := &sqlBuilder{}
	b.where = append(b.where, "organization_id = "+b.arg(p.OrgID))
	if !all {
		b.where = append(b.where, "home_facility_id = ANY ("+b.arg(db.UUIDStrings(allowed))+"::uuid[])")
	}
	if f.Status != "" {
		b.where = append(b.where, "status = "+b.arg(f.Status))
	} else {
		b.where = append(b.where, "status <> 'merged'")
	}
	if f.FacilityID != nil {
		b.where = append(b.where, "home_facility_id = "+b.arg(*f.FacilityID))
	}
	if f.GroupID != nil {
		b.where = append(b.where, "group_id = "+b.arg(*f.GroupID))
	}

	order := "id DESC"
	paginate := true
	search := strings.TrimSpace(f.Search)
	if search != "" {
		paginate = false
		if phone, ok := contact.NormalizePhone(search); ok {
			b.where = append(b.where, "phone = "+b.arg(phone))
		} else if farmerNumberPattern.MatchString(search) {
			b.where = append(b.where, "farmer_number = "+b.arg(strings.ToUpper(search)))
		} else {
			norm := NormalizeName(search)
			if norm == "" {
				return httpx.NewList([]Farmer{}, page.Limit, farmerID), nil
			}
			patterns := []string{}
			indexable := false
			for _, w := range strings.Fields(norm) {
				patterns = append(patterns, "%"+w+"%")
				indexable = indexable || utf8.RuneCountInString(w) >= 3
			}
			if indexable {
				// Asked of farmer_name_ids, which can use the name index where a query under
				// row-level security cannot (migration 000074). $1 is the organization.
				b.where = append(b.where, "id = ANY (ARRAY(SELECT farmer_name_ids($1, "+b.arg(patterns)+"::text[])))")
			} else {
				// The index works on three letters at a time. With none to give it, the
				// farmers are read anyway, and quicker directly than by way of a list of ids.
				b.where = append(b.where, "name_search LIKE ALL ("+b.arg(patterns)+"::text[])")
			}
			order = "similarity(name_search, " + b.arg(norm) + ") DESC, id DESC"
		}
	}
	if paginate && page.After != nil {
		b.where = append(b.where, "id < "+b.arg(*page.After))
	}
	limit := page.Limit
	if paginate {
		limit++ // one extra row tells NewList there is a next page
	}
	query := `SELECT ` + farmerColumns + ` FROM farmers WHERE ` + strings.Join(b.where, " AND ") +
		` ORDER BY ` + order + ` LIMIT ` + b.arg(limit)

	var items []Farmer
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, query, b.args...)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Farmer, error) { return scanFarmer(r) })
		return err
	})
	return httpx.NewList(items, page.Limit, farmerID), err
}

func farmerID(f Farmer) uuid.UUID { return f.ID }

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (s *Service) Update(ctx context.Context, p *authz.Principal, id uuid.UUID, in UpdateFarmerInput, m Meta) (*FarmerDetail, error) {
	var out *FarmerDetail
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		f, err := farmerForUpdate(ctx, tx, p, id, in)
		if err != nil {
			return err
		}
		changed := []string{}
		set := func(name string, cond bool) {
			if cond {
				changed = append(changed, name)
			}
		}

		if in.FullName != nil {
			if NormalizeName(*in.FullName) == "" {
				return httpx.FieldErr("full_name", "must contain letters")
			}
			f.FullName = strings.TrimSpace(*in.FullName)
			set("full_name", true)
		}
		if in.Gender != nil {
			f.Gender = *in.Gender
			set("gender", true)
		}
		if in.YearOfBirth != nil {
			f.YearOfBirth = in.YearOfBirth
			set("year_of_birth", true)
		}
		if in.Phone != nil {
			if f.Phone, err = normalizePhoneField(*in.Phone); err != nil {
				return err
			}
			set("phone", true)
		}
		if in.HomeFacilityID != nil && *in.HomeFacilityID != f.HomeFacilityID {
			if !p.Grants.HasAt("farmer.update", *in.HomeFacilityID) {
				return httpx.Forbidden("permission_denied", "You cannot move farmers to that collection site.")
			}
			if err := checkCollectionSite(ctx, tx, p.OrgID, *in.HomeFacilityID, "home_facility_id"); err != nil {
				return err
			}
			f.HomeFacilityID = *in.HomeFacilityID
			set("home_facility_id", true)
		}
		if in.ClearGroup {
			f.GroupID = nil
			set("group_id", true)
		} else if in.GroupID != nil {
			if err := checkGroup(ctx, tx, p.OrgID, *in.GroupID); err != nil {
				return err
			}
			f.GroupID = in.GroupID
			set("group_id", true)
		}
		for _, fld := range []struct {
			name string
			in   *string
			dst  **string
		}{
			{"province", in.Province, &f.Province}, {"district", in.District, &f.District},
			{"sector", in.Sector, &f.Sector}, {"cell", in.Cell, &f.Cell}, {"village", in.Village, &f.Village},
			{"membership_date", in.MembershipDate, &f.MembershipDate}, {"payout_account", in.PayoutAccount, &f.PayoutAccount},
		} {
			if fld.in != nil {
				*fld.dst = optString(*fld.in)
				set(fld.name, true)
			}
		}
		if in.MembershipStatus != nil {
			f.MembershipStatus = *in.MembershipStatus
			set("membership_status", true)
		}
		if in.PayoutMethod != nil {
			f.PayoutMethod = *in.PayoutMethod
			set("payout_method", true)
		}
		if in.Status != nil {
			f.Status = *in.Status
			set("status", true)
		}

		updateNID := in.NationalID != nil
		var nid nationalID
		if updateNID {
			if nid, err = s.protectNationalID(p.OrgID, *in.NationalID); err != nil {
				return err
			}
			if nid.index != nil {
				var taken bool
				if err := tx.QueryRow(ctx,
					`SELECT EXISTS (SELECT 1 FROM farmers WHERE organization_id = $1 AND national_id_index = $2
					                 AND status <> 'merged' AND id <> $3)`, p.OrgID, *nid.index, id).Scan(&taken); err != nil {
					return err
				}
				if taken {
					return httpx.Conflict("duplicate_national_id", "Another farmer in the cooperative has this national ID.")
				}
			}
			set("national_id", true)
		}
		if len(changed) == 0 {
			out, err = loadDetail(ctx, tx, p.OrgID, id)
			return err
		}

		if _, err := tx.Exec(ctx,
			`UPDATE farmers SET
			   full_name = $3, name_search = $4, gender = $5, year_of_birth = $6, phone = $7,
			   home_facility_id = $8, group_id = $9, province = $10, district = $11, sector = $12, cell = $13, village = $14,
			   membership_status = $15, membership_date = $16::date, payout_method = $17, payout_account = $18, status = $19,
			   national_id_encrypted = CASE WHEN $20 THEN $21 ELSE national_id_encrypted END,
			   national_id_index     = CASE WHEN $20 THEN $22 ELSE national_id_index END,
			   national_id_last4     = CASE WHEN $20 THEN $23 ELSE national_id_last4 END,
			   updated_at = now()
			 WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID, f.FullName, NormalizeName(f.FullName), f.Gender, f.YearOfBirth, f.Phone,
			f.HomeFacilityID, f.GroupID, f.Province, f.District, f.Sector, f.Cell, f.Village,
			f.MembershipStatus, f.MembershipDate, f.PayoutMethod, f.PayoutAccount, f.Status,
			updateNID, nid.encrypted, nid.index, nid.last4); err != nil {
			if db.IsUniqueViolation(err) {
				return httpx.Conflict("duplicate_national_id", "Another farmer in the cooperative has this national ID.")
			}
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer.update",
			EntityType: "farmer", EntityID: id, RequestID: m.RequestID,
			Data: map[string]any{"changed_fields": changed}}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, id)
		return err
	})
	return out, err
}

// beyondRegistrar names the first field in an update that a registrar may not
// change on their own entry. An agent fixing what they typed is one thing;
// moving a farmer to another site, changing their membership, their group or
// where their money is sent is the cooperative's business, and payout details
// are where fraud would live.
func beyondRegistrar(in UpdateFarmerInput) string {
	switch {
	case in.HomeFacilityID != nil:
		return "home_facility_id"
	case in.GroupID != nil || in.ClearGroup:
		return "group_id"
	case in.MembershipStatus != nil:
		return "membership_status"
	case in.MembershipDate != nil:
		return "membership_date"
	case in.PayoutMethod != nil:
		return "payout_method"
	case in.PayoutAccount != nil:
		return "payout_account"
	case in.Status != nil:
		return "status"
	}
	return ""
}

// farmerForUpdate locks a farmer and checks the caller may change them.
//
// Two ways in. The ordinary one is farmer.update at the farmer's site. The
// other is the agent who registered them: whoever may register farmers at a
// site may correct the details of the ones they themselves entered, which is
// how a misheard phone number or a misspelt name gets fixed by the person who
// noticed, in the field, instead of waiting for the office.
func farmerForUpdate(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID, in UpdateFarmerInput) (Farmer, error) {
	f, err := getFarmer(ctx, tx, p.OrgID, id, true)
	if err != nil {
		return f, err
	}
	if !p.Grants.HasAt("farmer.read", f.HomeFacilityID) {
		return f, httpx.ErrNotFound
	}
	if !p.Grants.HasAt("farmer.update", f.HomeFacilityID) {
		var registeredBy *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT registered_by FROM farmers WHERE id = $1 AND organization_id = $2`,
			id, p.OrgID).Scan(&registeredBy); err != nil {
			return f, err
		}
		if !p.Grants.HasAt("farmer.create", f.HomeFacilityID) {
			return f, errNotYourSite
		}
		if registeredBy == nil || *registeredBy != p.UserID {
			// They may register farmers here, so the site is not the problem:
			// say what is, or they will think the app is broken.
			return f, httpx.Forbidden("not_your_farmer",
				"This farmer was registered by somebody else. Ask the office to change their details.")
		}
		if field := beyondRegistrar(in); field != "" {
			return f, httpx.Forbidden("not_your_change",
				"You may correct the details you collected for this farmer, but changing "+field+" is for the office.")
		}
	}
	if f.Status == "merged" {
		return f, errMerged
	}
	return f, nil
}

// farmerForWrite locks a farmer and checks the caller may change it.
func farmerForWrite(ctx context.Context, tx pgx.Tx, p *authz.Principal, id uuid.UUID, perm string) (Farmer, error) {
	f, err := getFarmer(ctx, tx, p.OrgID, id, true)
	if err != nil {
		return f, err
	}
	if !p.Grants.HasAt("farmer.read", f.HomeFacilityID) {
		return f, httpx.ErrNotFound
	}
	if !p.Grants.HasAt(perm, f.HomeFacilityID) {
		return f, errNotYourSite
	}
	if f.Status == "merged" {
		return f, errMerged
	}
	return f, nil
}

// ---------------------------------------------------------------------------
// Merge
// ---------------------------------------------------------------------------

// Merge folds a duplicate (source) into the farmer that is kept (target): farms
// move to the target, missing personal details are copied over, and the source
// is marked merged with a pointer to the target. Nothing is deleted.
func (s *Service) Merge(ctx context.Context, p *authz.Principal, sourceID uuid.UUID, in MergeInput, m Meta) (*FarmerDetail, error) {
	targetID := *in.TargetFarmerID
	if targetID == sourceID {
		return nil, httpx.Unprocessable("same_farmer", "A farmer cannot be merged into itself.")
	}
	var out *FarmerDetail
	err := db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		// Lock both rows in id order to avoid deadlocks between concurrent merges.
		rows, err := tx.Query(ctx,
			`SELECT id, status FROM farmers WHERE organization_id = $1 AND id = ANY ($2::uuid[]) ORDER BY id FOR UPDATE`,
			p.OrgID, db.UUIDStrings([]uuid.UUID{sourceID, targetID}))
		if err != nil {
			return err
		}
		status := map[uuid.UUID]string{}
		for rows.Next() {
			var id uuid.UUID
			var st string
			if err := rows.Scan(&id, &st); err != nil {
				rows.Close()
				return err
			}
			status[id] = st
		}
		rows.Close()
		if _, ok := status[sourceID]; !ok {
			return httpx.ErrNotFound
		}
		if _, ok := status[targetID]; !ok {
			return httpx.FieldErr("target_farmer_id", "farmer not found")
		}
		if status[sourceID] == "merged" || status[targetID] == "merged" {
			return errMerged
		}

		tag, err := tx.Exec(ctx, `UPDATE farms SET farmer_id = $2, updated_at = now() WHERE farmer_id = $1`, sourceID, targetID)
		if err != nil {
			return err
		}
		// Mark the source merged first, so its national ID no longer counts as
		// active and can move to the target without breaking uniqueness.
		if _, err := tx.Exec(ctx,
			`UPDATE farmers SET status = 'merged', merged_into_id = $2, updated_at = now() WHERE id = $1`,
			sourceID, targetID); err != nil {
			return err
		}
		// Fill gaps in the kept record from the duplicate; never overwrite.
		if _, err := tx.Exec(ctx,
			`WITH src AS (SELECT * FROM farmers WHERE id = $2)
			 UPDATE farmers t SET
			   phone         = COALESCE(t.phone, src.phone),
			   year_of_birth = COALESCE(t.year_of_birth, src.year_of_birth),
			   gender        = CASE WHEN t.gender = 'unspecified' THEN src.gender ELSE t.gender END,
			   group_id      = COALESCE(t.group_id, src.group_id),
			   village       = COALESCE(t.village, src.village),
			   national_id_encrypted = CASE WHEN t.national_id_index IS NULL THEN src.national_id_encrypted ELSE t.national_id_encrypted END,
			   national_id_last4     = CASE WHEN t.national_id_index IS NULL THEN src.national_id_last4 ELSE t.national_id_last4 END,
			   national_id_index     = COALESCE(t.national_id_index, src.national_id_index),
			   updated_at = now()
			 FROM src
			 WHERE t.id = $1`, targetID, sourceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO farmer_merges (id, organization_id, source_farmer_id, target_farmer_id, reason, data, merged_by)
			 VALUES ($1, $2, $3, $4, $5, jsonb_build_object('farms_moved', $6::int), $7)`,
			ids.New(), p.OrgID, sourceID, targetID, in.Reason, tag.RowsAffected(), p.UserID); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{OrgID: p.OrgID, ActorID: p.UserID, Action: "farmer.merge",
			EntityType: "farmer", EntityID: sourceID, RequestID: m.RequestID,
			Data: map[string]any{"target_farmer_id": targetID, "reason": in.Reason, "farms_moved": tag.RowsAffected()}}); err != nil {
			return err
		}
		out, err = loadDetail(ctx, tx, p.OrgID, targetID)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func checkCollectionSite(ctx context.Context, tx pgx.Tx, orgID, facilityID uuid.UUID, field string) error {
	var typ, status string
	err := tx.QueryRow(ctx, `SELECT type, status FROM facilities WHERE id = $1 AND organization_id = $2`,
		facilityID, orgID).Scan(&typ, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr(field, "facility not found")
	}
	if err != nil {
		return err
	}
	if typ != "collection_site" {
		return httpx.FieldErr(field, "must be a collection site")
	}
	if status != "active" {
		return httpx.FieldErr(field, "collection site is inactive")
	}
	return nil
}

func checkGroup(ctx context.Context, tx pgx.Tx, orgID, groupID uuid.UUID) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM farmer_groups WHERE id = $1 AND organization_id = $2`,
		groupID, orgID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.FieldErr("group_id", "farmer group not found")
	}
	if err != nil {
		return err
	}
	if status != "active" {
		return httpx.FieldErr("group_id", "farmer group is inactive")
	}
	return nil
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
