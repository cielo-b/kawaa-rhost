package server_test

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func idsOf(r resp) []string {
	var out []string
	for _, it := range items(r) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func TestSessionsGradesAndPrices(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, site2 := coop(a, "COOP-A", "admin-a@kawaa.test")
	site3 := str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{"code": "S3", "name": "Site 3", "type": "collection_site"}), 201), "id")

	// A finance manager approves what the administrator proposes (four eyes).
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "finance@kawaa.test", "full_name": "Finance", "password": "finance-pass-1",
		"roles": []any{map[string]any{"role_code": "finance_manager"}},
	}), 201)
	finTok := a.token("finance@kawaa.test", "finance-pass-1")

	// Catalog.
	arabica := str(a.expect(a.call("POST", "/api/v1/coffee-types", adminTok, map[string]any{"code": "arabica", "name": "Arabica"}), 201), "id")
	gradeA := str(a.expect(a.call("POST", "/api/v1/grades", adminTok, map[string]any{"coffee_type_id": arabica, "coffee_form": "cherry", "code": "A", "name": "Red ripe cherry", "sort_order": 1}), 201), "id")
	gradeB := str(a.expect(a.call("POST", "/api/v1/grades", adminTok, map[string]any{"coffee_type_id": arabica, "coffee_form": "cherry", "code": "B", "name": "Floaters", "sort_order": 2}), 201), "id")
	a.expect(a.call("POST", "/api/v1/grades", adminTok, map[string]any{"coffee_type_id": arabica, "coffee_form": "cherry", "code": "a", "name": "Dup"}), 409)

	// Session with two sites; opening opens both.
	sess := a.expect(a.call("POST", "/api/v1/sessions", adminTok, map[string]any{
		"code": "2026-a", "name": "Season A 2026/27", "starts_on": "2026-03-01", "ends_on": "2026-07-31", "facility_ids": []string{site1, site2},
	}), 201)
	sid := str(sess, "id")
	if str(sess, "status") != "draft" || str(sess, "currency") != "RWF" {
		t.Fatalf("unexpected session: %s", sess.Raw)
	}
	opened := a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/open", adminTok, nil), 200)
	for _, s := range opened.Body["sites"].([]any) {
		if s.(map[string]any)["status"] != "open" {
			t.Fatalf("all sites should open: %s", opened.Raw)
		}
	}
	// A site can be open in only one session at a time.
	other := str(a.expect(a.call("POST", "/api/v1/sessions", adminTok, map[string]any{
		"code": "2026-fly", "name": "Fly crop", "starts_on": "2026-08-01", "ends_on": "2026-09-30", "facility_ids": []string{site1},
	}), 201), "id")
	if r := a.expect(a.call("POST", "/api/v1/sessions/"+other+"/open", adminTok, nil), 409); str(r, "code") != "site_open_elsewhere" {
		t.Fatalf("expected site_open_elsewhere: %s", r.Raw)
	}

	// Regulator floor price for cherry.
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/reference-prices", adminTok, map[string]any{"coffee_form": "cherry", "price_per_kg": "500"}), 201)

	// Proposals.
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "grade_id": gradeA, "payment_terms": "deferred", "price_per_kg": "630"},
	}}), 422)
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site3, "grade_id": gradeA, "price_per_kg": "600"},
	}}), 422)
	proposed := a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "grade_id": gradeA, "price_per_kg": "600"},
		map[string]any{"facility_id": site1, "grade_id": gradeB, "price_per_kg": "450"},
		map[string]any{"facility_id": site1, "grade_id": gradeA, "payment_terms": "deferred", "price_per_kg": "630", "deferred_due_days": 60},
		map[string]any{"facility_id": site2, "grade_id": gradeA, "price_per_kg": "620"},
	}}), 201)
	all := idsOf(proposed)
	var belowID string
	for _, it := range items(proposed) {
		m := it.(map[string]any)
		if m["below_reference"] == true {
			belowID = m["id"].(string)
		}
	}
	if len(all) != 4 || belowID == "" {
		t.Fatalf("expected 4 proposals, one below reference: %s", proposed.Raw)
	}

	lookup := func(tok, facility, grade, terms, at string) resp {
		q := url.Values{"session_id": {sid}, "facility_id": {facility}, "grade_id": {grade}, "payment_terms": {terms}}
		if at != "" {
			q.Set("at", at)
		}
		return a.call("GET", "/api/v1/prices/lookup?"+q.Encode(), tok, nil)
	}
	// Nothing is approved yet: no price, never a default.
	if r := a.expect(lookup(adminTok, site1, gradeA, "paid_now", ""), 404); str(r, "code") != "no_approved_price" {
		t.Fatalf("expected no_approved_price: %s", r.Raw)
	}

	// Four eyes: the proposer cannot approve.
	if r := a.expect(a.call("POST", "/api/v1/prices/approve", adminTok, map[string]any{"ids": all}), 403); str(r, "code") != "four_eyes_required" {
		t.Fatalf("expected four_eyes_required: %s", r.Raw)
	}
	// Below-reference prices need explicit confirmation.
	if r := a.expect(a.call("POST", "/api/v1/prices/approve", finTok, map[string]any{"ids": all}), 409); str(r, "code") != "confirm_below_reference_required" {
		t.Fatalf("expected confirm_below_reference_required: %s", r.Raw)
	}
	a.expect(a.call("POST", "/api/v1/prices/approve", finTok, map[string]any{"ids": all, "confirm_below_reference": true}), 200)
	a.expect(a.call("POST", "/api/v1/prices/approve", finTok, map[string]any{"ids": all[:1], "confirm_below_reference": true}), 409) // already approved

	p1 := a.expect(lookup(adminTok, site1, gradeA, "paid_now", ""), 200)
	if str(p1, "price_per_kg") != "600.00" || p1.Body["version"].(float64) != 1 {
		t.Fatalf("unexpected price: %s", p1.Raw)
	}
	if d := a.expect(lookup(adminTok, site1, gradeA, "deferred", ""), 200); str(d, "price_per_kg") != "630.00" || d.Body["deferred_due_days"].(float64) != 60 {
		t.Fatalf("unexpected deferred price: %s", d.Raw)
	}

	// A new version applies only from its approval; history stays queryable.
	beforeV2 := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(20 * time.Millisecond)
	v2 := idsOf(a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "grade_id": gradeA, "price_per_kg": "650"},
	}}), 201))
	if p := a.expect(lookup(adminTok, site1, gradeA, "paid_now", ""), 200); str(p, "price_per_kg") != "600.00" {
		t.Fatal("a pending version must not apply")
	}
	a.expect(a.call("POST", "/api/v1/prices/approve", finTok, map[string]any{"ids": v2}), 200)
	if p := a.expect(lookup(adminTok, site1, gradeA, "paid_now", ""), 200); str(p, "price_per_kg") != "650.00" || p.Body["version"].(float64) != 2 {
		t.Fatalf("version 2 should apply now: %s", p.Raw)
	}
	if p := a.expect(lookup(adminTok, site1, gradeA, "paid_now", beforeV2), 200); str(p, "price_per_kg") != "600.00" {
		t.Fatalf("a delivery before the change keeps the old price: %s", p.Raw)
	}

	// Reject needs a reason; only the proposer can withdraw.
	v3 := idsOf(a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site2, "grade_id": gradeB, "price_per_kg": "520"},
	}}), 201))
	a.expect(a.call("POST", "/api/v1/prices/reject", finTok, map[string]any{"ids": v3}), 422)
	a.expect(a.call("POST", "/api/v1/prices/withdraw", finTok, map[string]any{"ids": v3}), 403)
	a.expect(a.call("POST", "/api/v1/prices/withdraw", adminTok, map[string]any{"ids": v3}), 200)

	// The price board: current prices per site and grade.
	board := a.expect(a.call("GET", "/api/v1/sessions/"+sid+"/price-board", adminTok, nil), 200)
	if n := len(board.Body["prices"].([]any)); n != 4 || board.Body["missing_prices"].(float64) != 1 || board.Body["pending_count"].(float64) != 0 {
		t.Fatalf("unexpected board: %s", board.Raw)
	}
	// A field agent at Site 1 sees only Site 1 and cannot look up Site 2.
	a.expect(a.call("POST", "/api/v1/agents", adminTok, map[string]any{
		"user": map[string]any{"phone": "0788200302", "full_name": "Agent", "password": "agent-pass-1"}, "facility_ids": []string{site1},
	}), 201)
	agentTok := a.token("0788200302", "agent-pass-1")
	ab := a.expect(a.call("GET", "/api/v1/sessions/"+sid+"/price-board", agentTok, nil), 200)
	if sites := ab.Body["sites"].([]any); len(sites) != 1 || sites[0].(map[string]any)["facility_id"] != site1 {
		t.Fatalf("agent board should only show Site 1: %s", ab.Raw)
	}
	a.expect(lookup(agentTok, site2, gradeA, "paid_now", ""), 403)
	a.expect(lookup(agentTok, site1, gradeA, "paid_now", ""), 200)

	// Lifecycle: close sites, then the session; reopening needs a reason.
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/start-closing", adminTok, nil), 200)
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/sites/"+site1+"/close", adminTok, nil), 200)
	if r := a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/close", adminTok, nil), 409); str(r, "code") != "sites_still_open" || !strings.Contains(r.Raw, "S2") {
		t.Fatalf("expected sites_still_open S2: %s", r.Raw)
	}
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/sites/"+site2+"/close", adminTok, map[string]any{"reason": "end of harvest"}), 200)
	closed := a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/close", adminTok, nil), 200)
	if str(closed, "status") != "closed" {
		t.Fatalf("session should be closed: %s", closed.Raw)
	}
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "grade_id": gradeA, "price_per_kg": "700"}}}), 409)
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/reopen", adminTok, map[string]any{}), 422)
	reopened := a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/reopen", adminTok, map[string]any{"reason": "late deliveries from Site 2"}), 200)
	if str(reopened, "status") != "open" || reopened.Body["reopen_count"].(float64) != 1 || !strings.Contains(reopened.Raw, "late deliveries from Site 2") {
		t.Fatalf("unexpected reopened session: %s", reopened.Raw)
	}

	// Another cooperative sees none of it.
	otherTok, _, _ := coop(a, "COOP-B", "admin-b@kawaa.test")
	a.expect(a.call("GET", "/api/v1/sessions/"+sid, otherTok, nil), 404)
	if n := len(items(a.expect(a.call("GET", "/api/v1/grades", otherTok, nil), 200))); n != 0 {
		t.Fatalf("other cooperative should have no grades, has %d", n)
	}
}

func TestTransportRates(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, _ := coop(a, "COOP-A", "admin-a@kawaa.test")
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "finance@kawaa.test", "full_name": "Finance", "password": "finance-pass-1",
		"roles": []any{map[string]any{"role_code": "finance_manager"}},
	}), 201)
	finTok := a.token("finance@kawaa.test", "finance-pass-1")
	sid := str(a.expect(a.call("POST", "/api/v1/sessions", adminTok, map[string]any{
		"code": "2026-A", "name": "Season A", "starts_on": "2026-03-01", "ends_on": "2026-07-31", "facility_ids": []string{site1},
	}), 201), "id")

	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/transport-rates", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "coffee_form": "cherry", "model": "per_kg_with_min", "rate": "15", "payer": "farmer"},
	}}), 422)
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/transport-rates", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "coffee_form": "cherry", "model": "per_kg", "rate": "15", "payer": "split"},
	}}), 422)
	rates := idsOf(a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/transport-rates", adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": site1, "coffee_form": "cherry", "model": "per_kg", "rate": "15", "payer": "farmer"},
		map[string]any{"facility_id": site1, "coffee_form": "cherry", "zone": "Kinigi  Hill", "model": "per_kg_with_min", "rate": "25", "minimum_per_trip": "500", "payer": "split", "farmer_share_percent": "25"},
		map[string]any{"facility_id": site1, "coffee_form": "cherry", "vehicle_type": "truck", "model": "per_trip", "rate": "20000", "payer": "cooperative"},
	}}), 201))
	if len(rates) != 3 {
		t.Fatalf("expected 3 rates")
	}
	a.expect(a.call("POST", "/api/v1/transport-rates/approve", adminTok, map[string]any{"ids": rates}), 403)
	a.expect(a.call("POST", "/api/v1/transport-rates/approve", finTok, map[string]any{"ids": rates}), 200)

	lookup := func(zone, vehicle string) resp {
		q := url.Values{"session_id": {sid}, "facility_id": {site1}, "coffee_form": {"cherry"}, "zone": {zone}, "vehicle_type": {vehicle}}
		return a.expect(a.call("GET", "/api/v1/transport-rates/lookup?"+q.Encode(), adminTok, nil), 200)
	}
	if r := lookup("", ""); str(r, "rate") != "15.00" {
		t.Fatalf("site-wide rate expected: %s", r.Raw)
	}
	if r := lookup("kinigi hill", ""); str(r, "rate") != "25.00" || str(r, "farmer_share_percent") != "25.00" {
		t.Fatalf("zone rate expected: %s", r.Raw)
	}
	if r := lookup("", "truck"); str(r, "model") != "per_trip" {
		t.Fatalf("truck rate expected: %s", r.Raw)
	}
	if r := lookup("Kinigi Hill", "truck"); str(r, "rate") != "25.00" {
		t.Fatalf("zone is more specific than vehicle: %s", r.Raw)
	}
	q := url.Values{"session_id": {sid}, "facility_id": {site1}, "coffee_form": {"green"}}
	if r := a.expect(a.call("GET", "/api/v1/transport-rates/lookup?"+q.Encode(), adminTok, nil), 404); str(r, "code") != "no_approved_rate" {
		t.Fatalf("expected no_approved_rate: %s", r.Raw)
	}
}

// A one-person cooperative: the four-eyes rule is turned off for it, so the
// person who sets prices is also the one who approves them.
//
// What this pins down is that the shortcut grants no new power. The rule only
// applies to a proposer who already holds pricing.approve, a cooperative cannot
// turn it off for itself, and a price below the regulator's floor still waits
// for a deliberate confirmation however the organization is configured.
func TestPriceApprovalCanBeTurnedOffPerOrganization(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")
	adminTok, site1, _ := coop(a, "COOP-SOLO", "solo@kawaa.test")
	me := a.expect(a.call("GET", "/api/v1/me", adminTok, nil), 200)
	orgID := me.Body["organizations"].([]any)[0].(map[string]any)["id"].(string)

	// The organization's own administrator holds every permission, including
	// both pricing.create and pricing.approve, which is exactly the one-person
	// cooperative this setting is for.
	bothTok := adminTok

	// Somebody who may set prices but not approve them: a cooperative_admin,
	// which holds pricing.create and deliberately not pricing.approve.
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "setter@kawaa.test", "full_name": "Price Setter", "password": "setter-pass-1",
		"roles": []any{map[string]any{"role_code": "cooperative_admin"}},
	}), 201)
	setterTok := a.token("setter@kawaa.test", "setter-pass-1")

	arabica := str(a.expect(a.call("POST", "/api/v1/coffee-types", adminTok, map[string]any{"code": "arabica", "name": "Arabica"}), 201), "id")
	grade := str(a.expect(a.call("POST", "/api/v1/grades", adminTok, map[string]any{
		"coffee_type_id": arabica, "coffee_form": "cherry", "code": "A", "name": "Grade A", "sort_order": 1,
	}), 201), "id")
	sid := str(a.expect(a.call("POST", "/api/v1/sessions", adminTok, map[string]any{
		"code": "2026-2027-A", "name": "2026/2027 Season A", "starts_on": "2026-03-01", "ends_on": "2026-07-31",
		"facility_ids": []string{site1},
	}), 201), "id")
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/open", adminTok, nil), 200)

	propose := func(tok, price string) resp {
		return a.call("POST", "/api/v1/sessions/"+sid+"/prices", tok, map[string]any{
			"entries": []any{map[string]any{"facility_id": site1, "grade_id": grade, "price_per_kg": price}},
		})
	}
	statusOf := func(r resp) string { return items(r)[0].(map[string]any)["status"].(string) }

	// On by default: nothing changes for an organization that never asked.
	if s := statusOf(a.expect(propose(bothTok, "600"), 201)); s != "pending_approval" {
		t.Fatalf("approval is on by default, got %s", s)
	}

	// Setting it is the cooperative administrator's own call, and nobody else's.
	a.expect(a.call("PUT", "/api/v1/price-approval", setterTok, map[string]any{"approvals": 0}), 403)
	off := a.expect(a.call("PUT", "/api/v1/price-approval", adminTok, map[string]any{
		"approvals": 0, "reason": "One person runs this cooperative.",
	}), 200)
	if off.Body["prices_need_approval"].(bool) || off.Body["price_approvals_required"].(float64) != 0 {
		t.Fatalf("expected approval off: %s", off.Raw)
	}
	// The platform route is gone: it is no longer a platform decision.
	a.expect(a.call("PUT", "/api/v1/organizations/"+orgID+"/price-approval", rootTok, map[string]any{"approvals": 1}), 404)
	// Saying it twice is a conflict, not a silent no-op.
	a.expect(a.call("PUT", "/api/v1/price-approval", adminTok, map[string]any{"approvals": 0}), 409)
	a.expect(a.call("PUT", "/api/v1/price-approval", adminTok, map[string]any{"approvals": 11}), 422)

	// Now the person who holds both jobs saves a price approved, in one step.
	approved := a.expect(propose(bothTok, "610"), 201)
	if s := statusOf(approved); s != "approved" {
		t.Fatalf("expected approved on save, got %s", s)
	}
	if items(approved)[0].(map[string]any)["decided_by"] == nil {
		t.Fatalf("an approved price records who approved it: %s", approved.Raw)
	}
	// It is in force, which is the whole point: the field can apply it.
	q := url.Values{"session_id": {sid}, "facility_id": {site1}, "grade_id": {grade}}
	if r := a.expect(a.call("GET", "/api/v1/prices/lookup?"+q.Encode(), bothTok, nil), 200); str(r, "price_per_kg") != "610.00" {
		t.Fatalf("expected the price in force: %s", r.Raw)
	}

	// Someone holding pricing.create but not pricing.approve gains nothing from
	// the setting: it shortcuts the second person, it does not grant the power.
	if s := statusOf(a.expect(propose(setterTok, "620"), 201)); s != "pending_approval" {
		t.Fatalf("without pricing.approve the price must wait, got %s", s)
	}

	// A regulator floor price is a legal limit, not an internal control, so
	// going under it still waits for a deliberate confirmation.
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/reference-prices", adminTok, map[string]any{
		"coffee_form": "cherry", "price_per_kg": "700", "source": "NAEB",
	}), 201)
	under := a.expect(propose(bothTok, "650"), 201)
	if s := statusOf(under); s != "pending_approval" {
		t.Fatalf("a price below the floor must not approve itself, got %s", s)
	}
	if !items(under)[0].(map[string]any)["below_reference"].(bool) {
		t.Fatalf("expected below_reference: %s", under.Raw)
	}

	// A transport rate is set in the same grid as a price, so the setting covers
	// it too: one taking effect while the other waited would be a distinction
	// without a reason.
	station := str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "WS1", "name": "Mushubati station", "type": "washing_station",
	}), 201), "id")
	proposeRate := func(tok, rate string) resp {
		return a.call("POST", "/api/v1/sessions/"+sid+"/transport-rates", tok, map[string]any{
			"entries": []any{map[string]any{
				"facility_id": site1, "coffee_form": "cherry", "model": "per_kg", "rate": rate,
				"payer": "cooperative", "leg": "site_to_station", "destination_facility_id": station,
			}},
		})
	}
	// With the rule still off, the same person sets a rate and it is in force.
	rateOK := a.expect(proposeRate(bothTok, "30"), 201)
	if s := statusOf(rateOK); s != "approved" {
		t.Fatalf("expected the transport rate approved on save, got %s", s)
	}
	if items(rateOK)[0].(map[string]any)["decided_by"] == nil {
		t.Fatalf("an approved rate records who approved it: %s", rateOK.Raw)
	}
	// And someone who may set rates but not approve them still waits.
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "rates@kawaa.test", "full_name": "Rate Setter", "password": "rates-pass-1",
		"roles": []any{map[string]any{"role_code": "cooperative_admin"}},
	}), 201)
	ratesTok := a.token("rates@kawaa.test", "rates-pass-1")
	if s := statusOf(a.expect(proposeRate(ratesTok, "35"), 201)); s != "pending_approval" {
		t.Fatalf("without pricing.approve a rate must wait, got %s", s)
	}

	// Turned back on, everything waits again.
	a.expect(a.call("PUT", "/api/v1/price-approval", adminTok, map[string]any{"approvals": 1}), 200)
	if s := statusOf(a.expect(propose(bothTok, "720"), 201)); s != "pending_approval" {
		t.Fatalf("expected pending once approval is required again, got %s", s)
	}
	if s := statusOf(a.expect(proposeRate(bothTok, "40"), 201)); s != "pending_approval" {
		t.Fatalf("expected the rate pending once approval is required again, got %s", s)
	}
}

// A cooperative can ask for more than two people: with price_approvals_required = 2, a price stays pending
// until two different people other than its proposer have approved it, and nobody approves it twice.
func TestPriceNeedsSeveralApprovers(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, _ := coop(a, "COOP-MANY", "many@kawaa.test")
	for _, who := range []string{"second", "third"} {
		a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
			"email": who + "@kawaa.test", "full_name": who, "password": who + "-pass-123",
			"roles": []any{map[string]any{"role_code": "organization_admin"}},
		}), 201)
	}
	secondTok := a.token("second@kawaa.test", "second-pass-123")
	thirdTok := a.token("third@kawaa.test", "third-pass-123")

	arabica := str(a.expect(a.call("POST", "/api/v1/coffee-types", adminTok, map[string]any{"code": "arabica", "name": "Arabica"}), 201), "id")
	grade := str(a.expect(a.call("POST", "/api/v1/grades", adminTok, map[string]any{
		"coffee_type_id": arabica, "coffee_form": "cherry", "code": "A", "name": "Grade A", "sort_order": 1,
	}), 201), "id")
	sid := str(a.expect(a.call("POST", "/api/v1/sessions", adminTok, map[string]any{
		"code": "2026-2027-A", "name": "2026/2027 Season A", "starts_on": "2026-03-01", "ends_on": "2026-07-31",
		"facility_ids": []string{site1},
	}), 201), "id")
	a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/open", adminTok, nil), 200)

	a.expect(a.call("PUT", "/api/v1/price-approval", adminTok, map[string]any{"approvals": 2}), 200)

	price := items(a.expect(a.call("POST", "/api/v1/sessions/"+sid+"/prices", adminTok, map[string]any{
		"entries": []any{map[string]any{"facility_id": site1, "grade_id": grade, "price_per_kg": "600"}},
	}), 201))[0].(map[string]any)
	id := price["id"].(string)
	decide := func(tok string) resp {
		return a.call("POST", "/api/v1/prices/approve", tok, map[string]any{"ids": []string{id}})
	}
	status := func(r resp) (string, float64) {
		p := items(r)[0].(map[string]any)
		return p["status"].(string), p["approvals"].(float64)
	}

	if s, n := status(a.expect(decide(secondTok), 200)); s != "pending_approval" || n != 1 {
		t.Fatalf("after one approver: status %s, approvals %v; want still pending with 1", s, n)
	}
	a.expect(decide(secondTok), 409) // nobody approves twice
	if s, n := status(a.expect(decide(thirdTok), 200)); s != "approved" || n != 2 {
		t.Fatalf("after two approvers: status %s, approvals %v; want approved with 2", s, n)
	}
}
