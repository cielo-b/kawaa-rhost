package offline

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/modules/collection"
	"kawaa/internal/modules/transport"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/siteaccess"
)

// How pull works
//
// Every synced table has change_xid, the transaction id that last wrote the
// row. A pull covers the window lo <= change_xid < hi, where hi is the oldest
// transaction still running when the window starts. Every transaction below
// hi has finished, so nothing can later appear inside a window the phone has
// already consumed. The next window starts at hi.
//
// The cursor also carries a hash of the caller's sites. If the sites change
// (an agent is assigned somewhere new), the hash no longer matches and the
// phone receives a full snapshot (reset=true) so it never misses a site's
// existing data. Large windows are paged by entity and id.

// ScopePermissions decide which sites' data a phone receives.
var ScopePermissions = []string{"collection.create", "farmer.read", "pricing.view", "transport.pickup", "dispatch.create", "dispatch.receive"}

type entity struct {
	name   string
	scoped bool // filtered by the caller's sites ($4 all, $5 site ids)
	// withFull appends a final boolean parameter: whether the caller may see
	// full farmer details (farmer.read) or only what a transporter needs.
	withFull bool
	// query selects (id, json) for rows in the window. Parameters: $1 org,
	// $2 lo, $3 hi, then for scoped entities $4 all, $5 site ids, then the
	// last two are "after id" and limit.
	query string
}

var entities = []entity{
	{name: "facilities", scoped: true, query: `
		SELECT id, jsonb_build_object('id', id, 'code', code, 'name', name, 'type', type, 'status', status,
		         'latitude', latitude, 'longitude', longitude)::text
		  FROM facilities WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND ($4 OR id = ANY ($5::uuid[]) OR type = 'washing_station'
		        -- sites: where a load that arrives with no slip came from, for whoever works at a station
		        OR (type = 'collection_site' AND EXISTS (SELECT 1 FROM facilities w WHERE w.id = ANY ($5::uuid[]) AND w.type = 'washing_station')))
		   AND id > $6 ORDER BY id LIMIT $7`}, // stations: dispatch destinations
	{name: "grades", query: `
		SELECT id, jsonb_build_object('id', id, 'coffee_type_id', coffee_type_id, 'coffee_form', coffee_form, 'code', code,
		         'name', name, 'sort_order', sort_order, 'status', status)::text
		  FROM coffee_grades WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND id > $4 ORDER BY id LIMIT $5`},
	{name: "sessions", query: `
		SELECT id, jsonb_build_object('id', id, 'code', code, 'name', name, 'currency', currency, 'starts_on', starts_on,
		         'ends_on', ends_on, 'status', status)::text
		  FROM coffee_sessions WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND id > $4 ORDER BY id LIMIT $5`},
	{name: "session_sites", scoped: true, query: `
		SELECT id, jsonb_build_object('id', id, 'session_id', session_id, 'facility_id', facility_id, 'status', status,
		         'opened_at', opened_at, 'closed_at', closed_at)::text
		  FROM session_sites WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND ($4 OR facility_id = ANY ($5::uuid[])) AND id > $6 ORDER BY id LIMIT $7`},
	{name: "prices", scoped: true, query: `
		SELECT id, jsonb_build_object('id', id, 'session_id', session_id, 'facility_id', facility_id, 'grade_id', grade_id,
		         'payment_terms', payment_terms, 'version', version, 'currency', currency, 'price_per_kg', price_per_kg::text,
		         'deferred_due_days', deferred_due_days, 'effective_from', effective_from)::text
		  FROM coffee_prices WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND status = 'approved' AND ($4 OR facility_id = ANY ($5::uuid[])) AND id > $6 ORDER BY id LIMIT $7`},
	{name: "transport_rates", scoped: true, query: `
		SELECT id, jsonb_build_object('id', id, 'session_id', session_id, 'facility_id', facility_id, 'zone', zone,
		         'vehicle_type', vehicle_type, 'coffee_form', coffee_form, 'version', version, 'currency', currency,
		         'model', model, 'rate', rate::text, 'minimum_per_trip', minimum_per_trip::text, 'payer', payer,
		         'farmer_share_percent', farmer_share_percent::text, 'effective_from', effective_from)::text
		  FROM transport_rates WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND status = 'approved' AND ($4 OR facility_id = ANY ($5::uuid[])) AND id > $6 ORDER BY id LIMIT $7`},
	{name: "transporters", scoped: true, query: `
		SELECT t.id, jsonb_build_object('id', t.id, 'transporter_code', t.transporter_code, 'kind', t.kind, 'name', t.name,
		         'phone', t.phone, 'vehicle_type', t.vehicle_type, 'plate_number', t.plate_number, 'status', t.status,
		         'member_id', t.member_id, 'contact_person', t.contact_person,
		         -- Who registered them (the created_by column), so the app can
		         -- offer their details for correction to that agent alone.
		         'registered_by', t.created_by)::text
		  FROM transporters t WHERE t.organization_id = $1 AND t.change_xid >= $2::xid8 AND t.change_xid < $3::xid8
		   AND ($4 OR EXISTS (SELECT 1 FROM transporter_assignments x WHERE x.transporter_id = t.id AND x.facility_id = ANY ($5::uuid[])))
		   AND t.id > $6 ORDER BY t.id LIMIT $7`},
	{name: "transporter_assignments", scoped: true, query: `
		SELECT id, jsonb_build_object('id', id, 'transporter_id', transporter_id, 'facility_id', facility_id,
		         'started_at', started_at, 'ended_at', ended_at)::text
		  FROM transporter_assignments WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND ($4 OR facility_id = ANY ($5::uuid[])) AND id > $6 ORDER BY id LIMIT $7`},
	// Trips and pickups heading to the caller's sites, so the site agent can
	// hand over coffee that the transporter's phone recorded.
	{name: "transport_trips", scoped: true, query: `
		SELECT id, jsonb_build_object('id', id, 'session_id', session_id, 'facility_id', facility_id,
		         'transporter_id', transporter_id, 'coffee_form', coffee_form, 'vehicle_type', vehicle_type, 'zone', zone,
		         'status', status, 'started_at', started_at, 'handed_over_at', handed_over_at)::text
		  FROM transport_trips WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND ($4 OR facility_id = ANY ($5::uuid[])) AND id > $6 ORDER BY id LIMIT $7`},
	{name: "pickups", scoped: true, query: `
		SELECT p.id, jsonb_build_object('id', p.id, 'trip_id', p.trip_id, 'farmer_id', p.farmer_id, 'slip_number', p.slip_number,
		         'sacks', p.sacks, 'pickup_weight_kg', p.pickup_weight_kg::text, 'recorded_at', p.recorded_at,
		         'status', p.status, 'delivery_id', p.delivery_id)::text
		  FROM pickups p JOIN transport_trips t ON t.id = p.trip_id
		 WHERE p.organization_id = $1 AND p.change_xid >= $2::xid8 AND p.change_xid < $3::xid8
		   AND ($4 OR t.facility_id = ANY ($5::uuid[])) AND p.id > $6 ORDER BY p.id LIMIT $7`},
	// Farmers who moved away from the caller's sites come back as {id, removed: true}
	// so the phone drops them; no personal data leaves their new site. Callers
	// without farmer.read (transporters) get only what identifies the farmer.
	{name: "farmers", scoped: true, withFull: true, query: `
		SELECT id, CASE
		       WHEN NOT ($4 OR home_facility_id = ANY ($5::uuid[])) THEN jsonb_build_object('id', id, 'removed', true)
		       WHEN $8 THEN
		         jsonb_build_object('id', id, 'farmer_number', farmer_number, 'full_name', full_name, 'gender', gender,
		           'year_of_birth', year_of_birth, 'phone', phone,
		           'national_id_masked', CASE WHEN national_id_last4 IS NULL THEN NULL ELSE '****' || national_id_last4 END,
		           'home_facility_id', home_facility_id, 'group_id', group_id, 'village', village, 'cell', cell,
		           'sector', sector, 'payout_method', payout_method, 'status', status, 'merged_into_id', merged_into_id,
		           -- Who registered them, so the app can offer "correct the
		           -- details" to that agent and to nobody else.
		           'registered_by', registered_by)
		       ELSE jsonb_build_object('id', id, 'farmer_number', farmer_number, 'full_name', full_name, 'village', village,
		           'home_facility_id', home_facility_id, 'status', status, 'merged_into_id', merged_into_id)
		       END::text
		  FROM farmers WHERE organization_id = $1 AND change_xid >= $2::xid8 AND change_xid < $3::xid8
		   AND ($4 OR home_facility_id = ANY ($5::uuid[]) OR prev_home_facility_id = ANY ($5::uuid[]))
		   AND id > $6 ORDER BY id LIMIT $7`},
	// Loads between a collection site and a washing station, for phones at
	// either end. The station does not see the dispatched weight until it has
	// weighed the load itself (blind weighing).
	{name: "dispatches", scoped: true, query: `
		SELECT d.id, jsonb_build_object('id', d.id, 'session_id', d.session_id,
		         'from_facility_id', d.from_facility_id, 'from_facility_name', ff.name,
		         'to_facility_id', d.to_facility_id, 'to_facility_name', tf.name,
		         'transporter_id', d.transporter_id, 'transporter_name', t.name, 'transporter_phone', t.phone,
		         'vehicle_type', d.vehicle_type,
		         'coffee_form', d.coffee_form, 'slip_number', d.slip_number, 'sacks', d.sacks,
		         'dispatched_kg', CASE WHEN d.arrival_only THEN NULL ELSE d.dispatched_kg::text END, -- redacted per caller, see redactDispatch
		         'arrival_only', d.arrival_only,
		         'dispatched_at', d.dispatched_at, 'status', d.status, 'received_kg', d.received_kg::text,
		         'received_sacks', d.received_sacks, 'received_at', d.received_at, 'variance_kg', CASE WHEN d.arrival_only THEN NULL ELSE d.variance_kg::text END,
		         'variance_percent', CASE WHEN d.arrival_only THEN NULL ELSE d.variance_percent::text END,
		         'variance_status', CASE WHEN d.arrival_only THEN NULL ELSE d.variance_status END,
		         'lines', ` + transport.LinesJSON + `)::text
		  FROM dispatches d JOIN facilities ff ON ff.id = d.from_facility_id JOIN facilities tf ON tf.id = d.to_facility_id
		  JOIN transporters t ON t.id = d.transporter_id
		 WHERE d.organization_id = $1 AND d.change_xid >= $2::xid8 AND d.change_xid < $3::xid8
		   AND ($4 OR d.from_facility_id = ANY ($5::uuid[]) OR d.to_facility_id = ANY ($5::uuid[]))
		   AND d.id > $6 ORDER BY d.id LIMIT $7`},
}

type cursor struct {
	Lo     string `json:"lo"`
	Hi     string `json:"hi,omitempty"` // set while paging through a window
	Scope  string `json:"s"`
	Entity int    `json:"e,omitempty"`
	After  string `json:"a,omitempty"`
}

var xidPattern = regexp.MustCompile(`^\d{1,20}$`)

func decodeCursor(s string) (cursor, error) {
	c := cursor{Lo: "0"}
	if s == "" {
		return c, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(raw, &c)
	}
	if err != nil || !xidPattern.MatchString(c.Lo) || (c.Hi != "" && !xidPattern.MatchString(c.Hi)) ||
		c.Entity < 0 || c.Entity >= len(entities) {
		return c, httpx.BadRequest("invalid_cursor", "The sync cursor is not valid; pull again without a cursor.")
	}
	if c.After != "" {
		if _, err := uuid.Parse(c.After); err != nil {
			return c, httpx.BadRequest("invalid_cursor", "The sync cursor is not valid; pull again without a cursor.")
		}
	}
	return c, nil
}

func (c cursor) encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// redactDispatch removes from a pulled load what this caller may not be told:
// the same rule the REST endpoints apply (transport.SeesSentWeight).
func redactDispatch(p *authz.Principal, data string) (string, error) {
	var row map[string]any
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&row); err != nil {
		return "", err
	}
	id := func(key string) uuid.UUID {
		s, _ := row[key].(string)
		v, _ := uuid.Parse(s)
		return v
	}
	status, _ := row["status"].(string)
	if transport.SeesSentWeight(p, id("from_facility_id"), id("to_facility_id"), status) {
		return data, nil
	}
	for _, key := range []string{"dispatched_kg", "variance_kg", "variance_percent", "variance_status"} {
		row[key] = nil
	}
	out, err := json.Marshal(row)
	return string(out), err
}

// redactionRules is part of the cursor's scope. Change it whenever what a phone
// may be sent is narrowed: rows downloaded under the old rules have not changed,
// so only a fresh snapshot takes them off the phone. +blind2: the sent weight
// and difference of a weighed load now need dispatch.view_difference.
const redactionRules = "+blind2+arr1"

// differenceScope tells apart callers who see different columns of the same
// loads, so that granting or removing dispatch.view_difference downloads them
// afresh: the loads themselves have not changed.
func differenceScope(p *authz.Principal) string {
	all, ids := p.Grants.FacilityScope("dispatch.view_difference")
	if !all && len(ids) == 0 {
		return ""
	}
	return "+d:" + scopeHash(all, ids)
}

func scopeHash(all bool, ids []uuid.UUID) string {
	if all {
		return "all"
	}
	h := sha256.New()
	for _, id := range ids { // ids are sorted
		h.Write(id[:])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

type PullResponse struct {
	Changes     map[string][]json.RawMessage `json:"changes"`
	NextCursor  string                       `json:"next_cursor"`
	HasMore     bool                         `json:"has_more"`
	Reset       bool                         `json:"reset"` // true: replace local reference data with this snapshot
	FacilityIDs []uuid.UUID                  `json:"facility_ids,omitempty"`
	AllSites    bool                         `json:"all_sites"`
	// DeliveryStationIDs are the washing stations the caller, as an agent, may send coffee to; empty
	// means any. Sent on every page, so a change reaches the phone on its next sync.
	DeliveryStationIDs []uuid.UUID `json:"delivery_station_ids"`
	ServerTime         time.Time   `json:"server_time"`
}

// Pull returns reference data changed since the cursor, up to limit rows.
// Keep calling with next_cursor while has_more is true.
func (s *Service) Pull(ctx context.Context, p *authz.Principal, deviceID *uuid.UUID, rawCursor string, limit int) (*PullResponse, error) {
	c, err := decodeCursor(rawCursor)
	if err != nil {
		return nil, err
	}
	all, sites := p.Grants.FacilityScopeAny(ScopePermissions...)
	scope := scopeHash(all, sites) + redactionRules + differenceScope(p)
	res := &PullResponse{Changes: map[string][]json.RawMessage{}, AllSites: all, FacilityIDs: sites}
	if c.Scope != scope {
		// First sync, or the caller's sites changed: start a full snapshot. Only
		// this first page says reset, so the phone clears its data exactly once.
		res.Reset = true
		c = cursor{Lo: "0", Scope: scope}
	}
	for _, e := range entities {
		res.Changes[e.name] = []json.RawMessage{}
	}

	err = db.InTx(ctx, s.pool, p.Scope(), func(tx pgx.Tx) error {
		if deviceID != nil {
			if _, err := collection.UseDevice(ctx, tx, p, *deviceID, "pull"); err != nil {
				return err
			}
		}
		chosen, err := siteaccess.MemberDeliveryStations(ctx, tx, p.OrgID, p.MemberID)
		if err != nil {
			return err
		}
		res.DeliveryStationIDs = chosen
		if c.Hi == "" {
			if err := tx.QueryRow(ctx, `SELECT pg_snapshot_xmin(pg_current_snapshot())::text`).Scan(&c.Hi); err != nil {
				return err
			}
		}
		remaining := limit
		siteIDs := db.UUIDStrings(sites)
		for ; c.Entity < len(entities); c.Entity++ {
			e := entities[c.Entity]
			after := uuid.Nil
			if c.After != "" {
				after = uuid.MustParse(c.After)
			}
			args := []any{p.OrgID, c.Lo, c.Hi}
			if e.scoped {
				args = append(args, all, siteIDs)
			}
			args = append(args, after, remaining)
			if e.withFull {
				args = append(args, p.Grants.Has("farmer.read"))
			}
			rows, err := tx.Query(ctx, e.query, args...)
			if err != nil {
				return err
			}
			n := 0
			var last uuid.UUID
			for rows.Next() {
				var id uuid.UUID
				var data string
				if err := rows.Scan(&id, &data); err != nil {
					rows.Close()
					return err
				}
				if e.name == "dispatches" {
					if data, err = redactDispatch(p, data); err != nil {
						rows.Close()
						return err
					}
				}
				res.Changes[e.name] = append(res.Changes[e.name], json.RawMessage(data))
				last = id
				n++
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			remaining -= n
			if remaining <= 0 {
				// Page is full: continue this entity after the last id next time.
				c.After = last.String()
				res.HasMore = true
				res.NextCursor = c.encode()
				return nil
			}
			c.After = ""
		}
		// Window complete: the next pull starts where this one ended.
		res.NextCursor = cursor{Lo: c.Hi, Scope: scope}.encode()
		return nil
	})
	if err != nil {
		return nil, err
	}
	res.ServerTime = time.Now().UTC()
	return res, nil
}

// normalizeLimit keeps page sizes sensible for slow connections.
func normalizeLimit(s string) (int, error) {
	if s == "" {
		return 1000, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 5000 {
		return 0, httpx.BadRequest("invalid_limit", "limit must be between 1 and 5000.")
	}
	return n, nil
}
