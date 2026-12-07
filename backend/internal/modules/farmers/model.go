// Package farmers manages farmers, their farms/plots, farmer groups, consent
// records, duplicate detection and merging.
package farmers

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"kawaa/internal/platform/geo"
	"kawaa/internal/platform/pii"
)

// ---------------------------------------------------------------------------
// Views (API responses)
// ---------------------------------------------------------------------------

type Farmer struct {
	ID               uuid.UUID  `json:"id"`
	FarmerNumber     string     `json:"farmer_number"`
	FullName         string     `json:"full_name"`
	Gender           string     `json:"gender"`
	YearOfBirth      *int       `json:"year_of_birth"`
	Phone            *string    `json:"phone"`
	NationalIDMasked *string    `json:"national_id_masked"` // the full number is never returned
	HomeFacilityID   uuid.UUID  `json:"home_facility_id"`
	GroupID          *uuid.UUID `json:"group_id"`
	Province         *string    `json:"province"`
	District         *string    `json:"district"`
	Sector           *string    `json:"sector"`
	Cell             *string    `json:"cell"`
	Village          *string    `json:"village"`
	MembershipStatus string     `json:"membership_status"`
	MembershipDate   *string    `json:"membership_date"` // YYYY-MM-DD
	PayoutMethod     string     `json:"payout_method"`
	PayoutAccount    *string    `json:"payout_account"`
	Status           string     `json:"status"`
	MergedIntoID     *uuid.UUID `json:"merged_into_id"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// FarmerDetail is a single-farmer response: the farmer plus farms and the
// current consent per type. Lists return plain Farmer rows.
type FarmerDetail struct {
	Farmer
	Farms    []Farm    `json:"farms"`
	Consents []Consent `json:"consents"`
}

type Farm struct {
	ID           uuid.UUID       `json:"id"`
	FarmerID     uuid.UUID       `json:"farmer_id"`
	Name         string          `json:"name"`
	AreaHectares *string         `json:"area_hectares"` // decimal string
	TreeCount    *int            `json:"tree_count"`
	Varieties    []string        `json:"varieties"`
	Location     *geo.Point      `json:"location"`
	Boundary     json.RawMessage `json:"boundary"` // GeoJSON Polygon/MultiPolygon or null
	AltitudeM    *int            `json:"altitude_m"`
	Status       string          `json:"status"`
	// EUDRStatus: ok | location_required | polygon_required (plots >= 4 ha need a boundary).
	EUDRStatus string    `json:"eudr_status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Consent struct {
	ID          uuid.UUID  `json:"id"`
	ConsentType string     `json:"consent_type"`
	Granted     bool       `json:"granted"`
	Method      string     `json:"method"`
	Notes       *string    `json:"notes"`
	RecordedBy  *uuid.UUID `json:"recorded_by"`
	RecordedAt  time.Time  `json:"recorded_at"`
}

type Group struct {
	ID         uuid.UUID  `json:"id"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	FacilityID *uuid.UUID `json:"facility_id"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Candidate is a possible duplicate of a farmer being registered. Only enough
// is returned to recognise the person, because candidates may belong to a site
// the caller cannot otherwise read.
type Candidate struct {
	FarmerID       uuid.UUID `json:"farmer_id"`
	FarmerNumber   string    `json:"farmer_number"`
	FullName       string    `json:"full_name"`
	Village        *string   `json:"village"`
	HomeFacilityID uuid.UUID `json:"home_facility_id"`
	Similarity     float64   `json:"similarity"`
	// Reasons: same_national_id | same_phone | similar_name_same_village | very_similar_name
	Reasons []string `json:"reasons"`
}

// ---------------------------------------------------------------------------
// Inputs
// ---------------------------------------------------------------------------

type ConsentInput struct {
	ConsentType string `json:"consent_type" binding:"required,oneof=data_processing sms photo data_sharing_buyers"`
	Granted     *bool  `json:"granted" binding:"required"`
	Method      string `json:"method" binding:"required,oneof=verbal signed_form app"`
	Notes       string `json:"notes" binding:"max=500"`
}

type CreateFarmerInput struct {
	// ID is optional. The mobile app generates it offline; sending the same ID
	// twice returns the existing farmer instead of creating a duplicate.
	ID               *uuid.UUID     `json:"id"`
	FullName         string         `json:"full_name" binding:"required,max=200"`
	Gender           string         `json:"gender" binding:"omitempty,oneof=female male other unspecified"`
	YearOfBirth      *int           `json:"year_of_birth" binding:"omitempty,gte=1900,lte=2100"`
	Phone            string         `json:"phone" binding:"max=32"`
	NationalID       string         `json:"national_id" binding:"max=40"`
	HomeFacilityID   *uuid.UUID     `json:"home_facility_id" binding:"required"`
	GroupID          *uuid.UUID     `json:"group_id"`
	Province         string         `json:"province" binding:"max=100"`
	District         string         `json:"district" binding:"max=100"`
	Sector           string         `json:"sector" binding:"max=100"`
	Cell             string         `json:"cell" binding:"max=100"`
	Village          string         `json:"village" binding:"max=100"`
	MembershipStatus string         `json:"membership_status" binding:"omitempty,oneof=member non_member applicant"`
	MembershipDate   string         `json:"membership_date" binding:"omitempty,datetime=2006-01-02"`
	PayoutMethod     string         `json:"payout_method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	PayoutAccount    string         `json:"payout_account" binding:"max=64"`
	Consents         []ConsentInput `json:"consents" binding:"max=10,dive"`
	// AllowDuplicate confirms the registrar checked the possible duplicates and
	// this is a different person. It never overrides a matching national ID.
	AllowDuplicate bool `json:"allow_duplicate"`
}

type UpdateFarmerInput struct {
	FullName         *string    `json:"full_name" binding:"omitempty,min=1,max=200"`
	Gender           *string    `json:"gender" binding:"omitempty,oneof=female male other unspecified"`
	YearOfBirth      *int       `json:"year_of_birth" binding:"omitempty,gte=1900,lte=2100"`
	Phone            *string    `json:"phone" binding:"omitempty,max=32"`       // "" clears
	NationalID       *string    `json:"national_id" binding:"omitempty,max=40"` // "" clears
	HomeFacilityID   *uuid.UUID `json:"home_facility_id"`
	GroupID          *uuid.UUID `json:"group_id"`
	ClearGroup       bool       `json:"clear_group"`
	Province         *string    `json:"province" binding:"omitempty,max=100"`
	District         *string    `json:"district" binding:"omitempty,max=100"`
	Sector           *string    `json:"sector" binding:"omitempty,max=100"`
	Cell             *string    `json:"cell" binding:"omitempty,max=100"`
	Village          *string    `json:"village" binding:"omitempty,max=100"`
	MembershipStatus *string    `json:"membership_status" binding:"omitempty,oneof=member non_member applicant"`
	MembershipDate   *string    `json:"membership_date" binding:"omitempty,datetime=2006-01-02"`
	PayoutMethod     *string    `json:"payout_method" binding:"omitempty,oneof=cash mtn_momo airtel_money bank"`
	PayoutAccount    *string    `json:"payout_account" binding:"omitempty,max=64"`
	Status           *string    `json:"status" binding:"omitempty,oneof=pending_verification active suspended exited"`
}

// OfflineUpdateInput is an update recorded on a phone: the same fields, with
// the farmer named in the body because a sync push has no path to put them in.
type OfflineUpdateInput struct {
	FarmerID *uuid.UUID `json:"farmer_id" binding:"required"`
	UpdateFarmerInput
}

type DuplicateCheckInput struct {
	FullName   string     `json:"full_name" binding:"required,max=200"`
	Phone      string     `json:"phone" binding:"max=32"`
	NationalID string     `json:"national_id" binding:"max=40"`
	Village    string     `json:"village" binding:"max=100"`
	ExcludeID  *uuid.UUID `json:"exclude_id"`
}

type MergeInput struct {
	TargetFarmerID *uuid.UUID `json:"target_farmer_id" binding:"required"`
	Reason         string     `json:"reason" binding:"required,min=3,max=500"`
}

type FarmInput struct {
	Name         string          `json:"name" binding:"required,max=120"`
	AreaHectares string          `json:"area_hectares" binding:"max=20"`
	TreeCount    *int            `json:"tree_count" binding:"omitempty,gte=0,lte=10000000"`
	Varieties    []string        `json:"varieties" binding:"max=20,dive,min=1,max=60"`
	Location     *geo.Point      `json:"location"`
	Boundary     json.RawMessage `json:"boundary"`
	AltitudeM    *int            `json:"altitude_m" binding:"omitempty,gte=0,lte=6000"`
}

type UpdateFarmInput struct {
	Name          *string         `json:"name" binding:"omitempty,min=1,max=120"`
	AreaHectares  *string         `json:"area_hectares" binding:"omitempty,max=20"`
	TreeCount     *int            `json:"tree_count" binding:"omitempty,gte=0,lte=10000000"`
	Varieties     []string        `json:"varieties" binding:"omitempty,max=20,dive,min=1,max=60"`
	Location      *geo.Point      `json:"location"`
	Boundary      json.RawMessage `json:"boundary"`
	ClearBoundary bool            `json:"clear_boundary"`
	AltitudeM     *int            `json:"altitude_m" binding:"omitempty,gte=0,lte=6000"`
	Status        *string         `json:"status" binding:"omitempty,oneof=active inactive"`
}

type GroupInput struct {
	Code       string     `json:"code" binding:"required,max=32"`
	Name       string     `json:"name" binding:"required,max=200"`
	FacilityID *uuid.UUID `json:"facility_id"`
}

type UpdateGroupInput struct {
	Name       *string    `json:"name" binding:"omitempty,min=1,max=200"`
	FacilityID *uuid.UUID `json:"facility_id"`
	Status     *string    `json:"status" binding:"omitempty,oneof=active inactive"`
}

// ---------------------------------------------------------------------------
// Normalization
// ---------------------------------------------------------------------------

var (
	farmerNumberPattern = regexp.MustCompile(`^[Ff]\d{1,9}$`)
	hectaresPattern     = regexp.MustCompile(`^\d{1,6}(\.\d{1,4})?$`)
	nationalIDPattern   = regexp.MustCompile(`^[A-Z0-9]{6,32}$`)
)

// NormalizeName lower-cases a name, keeps letters and digits, and sorts the
// words, so word order and punctuation do not affect matching.
func NormalizeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	words := strings.Fields(b.String())
	sort.Strings(words)
	return strings.Join(words, " ")
}

// normalizeNationalID removes separators and upper-cases.
func normalizeNationalID(s string) string { return pii.NormalizeID(s) }

func formatFarmerNumber(n int64) string { return "F" + leftPad(strconv.FormatInt(n, 10), 6) }

func leftPad(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return strings.Repeat("0", width-len(s)) + s
}

func optString(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func eudrStatus(f Farm) string {
	if f.Boundary != nil {
		return "ok"
	}
	if f.AreaHectares != nil {
		if a, err := strconv.ParseFloat(*f.AreaHectares, 64); err == nil && a >= 4 {
			return "polygon_required"
		}
	}
	if f.Location == nil {
		return "location_required"
	}
	return "ok"
}
