package server_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// coop sets up a cooperative with two collection sites and returns the admin
// token and site ids.
func coop(a *api, code, adminEmail string) (adminTok, site1, site2 string) {
	a.t.Helper()
	rootTok := a.token("root@kawaa.test", "root-password-123")
	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": code, "name": code, "type": "cooperative",
		"admin": map[string]any{"email": adminEmail, "full_name": "Admin", "password": "password-123"},
	}), 201)
	adminTok = a.token(adminEmail, "password-123")
	site1 = str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{"code": "S1", "name": "Site 1", "type": "collection_site"}), 201), "id")
	site2 = str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{"code": "S2", "name": "Site 2", "type": "collection_site"}), 201), "id")
	return
}

func TestFarmerRegistrationScopingAndPrivacy(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, site2 := coop(a, "COOP-A", "admin-a@kawaa.test")

	// A field agent limited to Site 1.
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"phone": "0788000010", "full_name": "Agent One", "password": "agent-pass-1",
		"roles": []any{map[string]any{"role_code": "field_agent", "facility_id": site1}},
	}), 201)
	agentTok := a.token("0788000010", "agent-pass-1")

	const nid = "1199080012345678"
	marie := a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{
		"full_name": "Marie Uwimana", "gender": "female", "year_of_birth": 1985,
		"phone": "0788 100 200", "national_id": "1 1990 8 0012345 6 78",
		"home_facility_id": site1, "village": "Kabeza", "payout_method": "mtn_momo",
		"consents": []any{map[string]any{"consent_type": "data_processing", "granted": true, "method": "verbal"}},
	}), 201)
	marieID := str(marie, "id")
	if str(marie, "farmer_number") != "F000001" || str(marie, "phone") != "+250788100200" {
		t.Fatalf("unexpected farmer: %s", marie.Raw)
	}
	if str(marie, "national_id_masked") != "****5678" || strings.Contains(marie.Raw, nid) {
		t.Fatalf("national ID must only be returned masked: %s", marie.Raw)
	}
	if consents := marie.Body["consents"].([]any); len(consents) != 1 {
		t.Fatalf("expected 1 consent: %s", marie.Raw)
	}

	// The agent cannot register at a site they are not assigned to.
	a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"full_name": "X Y", "home_facility_id": site2}), 403)
	// Home site must be a collection site of this cooperative.
	a.expect(a.call("POST", "/api/v1/farmers", adminTok, map[string]any{"full_name": "X Y", "home_facility_id": "01a1d51b-0000-7000-8000-000000000000"}), 422)

	// Same person, names in a different order, same village: flagged as a possible duplicate.
	dup := a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{
		"full_name": "UWIMANA marie", "home_facility_id": site1, "village": "kabeza",
	}), 409)
	if str(dup, "code") != "possible_duplicate" || !strings.Contains(dup.Raw, marieID) {
		t.Fatalf("expected possible_duplicate pointing at Marie: %s", dup.Raw)
	}
	// Same national ID is always blocked, even when the registrar insists.
	sameNID := a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{
		"full_name": "Someone Else", "national_id": nid, "home_facility_id": site1, "allow_duplicate": true,
	}), 409)
	if str(sameNID, "code") != "duplicate_national_id" {
		t.Fatalf("expected duplicate_national_id: %s", sameNID.Raw)
	}
	// The registrar confirms it is a different person.
	twin := a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{
		"full_name": "Uwimana Marie", "home_facility_id": site1, "village": "Kabeza", "allow_duplicate": true,
	}), 201)
	twinID := str(twin, "id")

	// Offline replay: the same client-generated id returns the existing farmer.
	clientID := "01a1d600-0000-7000-8000-00000000abcd"
	first := a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"id": clientID, "full_name": "Jean Habimana", "home_facility_id": site1}), 201)
	replay := a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"id": clientID, "full_name": "Jean Habimana", "home_facility_id": site1}), 200)
	if str(first, "farmer_number") != str(replay, "farmer_number") {
		t.Fatal("replay must return the same farmer")
	}

	// A farmer at Site 2 is invisible to the Site 1 agent, for reading and for
	// editing alike: a farmer they cannot see is "not found", not "forbidden".
	other := a.expect(a.call("POST", "/api/v1/farmers", adminTok, map[string]any{"full_name": "Claude Nkurunziza", "home_facility_id": site2}), 201)
	a.expect(a.call("GET", "/api/v1/farmers/"+str(other, "id"), agentTok, nil), 404)
	a.expect(a.call("PATCH", "/api/v1/farmers/"+str(other, "id"), agentTok, map[string]any{"village": "X"}), 404)

	// An agent may correct the farmers they registered themselves — the common
	// case of a misheard phone number — and nothing else.
	fixed := a.expect(a.call("PATCH", "/api/v1/farmers/"+clientID, agentTok, map[string]any{
		"full_name": "Jean Habimana Jr", "phone": "0788456789", "village": "Nyange"}), 200)
	if str(fixed, "full_name") != "Jean Habimana Jr" || str(fixed, "phone") != "+250788456789" {
		t.Fatalf("the registrar should be able to correct their own entry: %s", fixed.Raw)
	}
	// Not somebody else's entry, even at their own site: the office registered
	// this one, so correcting it is the office's to do.
	byOffice := str(a.expect(a.call("POST", "/api/v1/farmers", adminTok, map[string]any{
		"full_name": "Office Entry", "home_facility_id": site1}), 201), "id")
	notMine := a.expect(a.call("PATCH", "/api/v1/farmers/"+byOffice, agentTok, map[string]any{"village": "X"}), 403)
	if notMine.Body["code"] != "not_your_farmer" {
		t.Fatalf("expected not_your_farmer, got: %s", notMine.Raw)
	}
	// And not the things that are the office's: where the money goes, membership,
	// the group, or moving the farmer to another site.
	for _, beyond := range []map[string]any{
		{"payout_account": "0788000000"},
		{"payout_method": "mtn_momo"},
		{"membership_status": "member"},
		{"status": "suspended"},
		{"home_facility_id": site2},
	} {
		r := a.expect(a.call("PATCH", "/api/v1/farmers/"+clientID, agentTok, beyond), 403)
		if r.Body["code"] != "not_your_change" {
			t.Fatalf("expected not_your_change for %v, got: %s", beyond, r.Raw)
		}
	}
	// Four at Site 1 now: Marie, her twin, the offline replay and the office's entry.
	if n := len(items(a.expect(a.call("GET", "/api/v1/farmers", agentTok, nil), 200))); n != 4 {
		t.Fatalf("agent should see 4 Site 1 farmers, saw %d", n)
	}
	if n := len(items(a.expect(a.call("GET", "/api/v1/farmers", adminTok, nil), 200))); n != 5 {
		t.Fatalf("admin should see 5 farmers, saw %d", n)
	}

	// Search by name words in any order, by phone, and by farmer number.
	if n := len(items(a.expect(a.call("GET", "/api/v1/farmers?search=uwimana", adminTok, nil), 200))); n != 2 {
		t.Fatalf("name search should find 2, found %d", n)
	}
	if res := items(a.expect(a.call("GET", "/api/v1/farmers?search=0788100200", adminTok, nil), 200)); len(res) != 1 || res[0].(map[string]any)["id"] != marieID {
		t.Fatalf("phone search should find Marie: %v", res)
	}
	if res := items(a.expect(a.call("GET", "/api/v1/farmers?search=f000001", adminTok, nil), 200)); len(res) != 1 {
		t.Fatalf("number search should find 1: %v", res)
	}

	// Another cooperative cannot see any of this.
	otherTok, otherSite, _ := coop(a, "COOP-B", "admin-b@kawaa.test")
	a.expect(a.call("GET", "/api/v1/farmers/"+marieID, otherTok, nil), 404)
	if n := len(items(a.expect(a.call("GET", "/api/v1/farmers", otherTok, nil), 200))); n != 0 {
		t.Fatalf("other cooperative should see no farmers, saw %d", n)
	}
	// A national ID is unique per cooperative, not globally.
	a.expect(a.call("POST", "/api/v1/farmers", otherTok, map[string]any{"full_name": "Marie Uwimana", "national_id": nid,
		"home_facility_id": otherSite}), 201)

	// The plaintext national ID is stored nowhere: not in farmers, not in the audit log.
	err := db.InTx(context.Background(), a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		var leaks int
		if err := tx.QueryRow(context.Background(),
			`SELECT (SELECT count(*) FROM farmers WHERE farmers::text LIKE '%' || $1 || '%')
			      + (SELECT count(*) FROM audit_logs WHERE data::text LIKE '%' || $1 || '%')`, nid).Scan(&leaks); err != nil {
			return err
		}
		if leaks != 0 {
			t.Fatalf("plaintext national ID found in %d rows", leaks)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Merge the twin into Marie (organization-wide permission required).
	a.expect(a.call("POST", "/api/v1/farmers/"+twinID+"/merge", agentTok, map[string]any{"target_farmer_id": marieID, "reason": "duplicate"}), 403)
	a.expect(a.call("POST", "/api/v1/farmers/"+twinID+"/farms", adminTok, map[string]any{"name": "Twin plot", "area_hectares": "0.5"}), 201)
	merged := a.expect(a.call("POST", "/api/v1/farmers/"+twinID+"/merge", adminTok, map[string]any{"target_farmer_id": marieID, "reason": "Same person registered twice"}), 200)
	if farms := merged.Body["farms"].([]any); len(farms) != 1 {
		t.Fatalf("the twin's farm should move to Marie: %s", merged.Raw)
	}
	src := a.expect(a.call("GET", "/api/v1/farmers/"+twinID, adminTok, nil), 200)
	if str(src, "status") != "merged" || src.Body["merged_into_id"] != marieID {
		t.Fatalf("source should point at Marie: %s", src.Raw)
	}
	a.expect(a.call("PATCH", "/api/v1/farmers/"+twinID, adminTok, map[string]any{"village": "X"}), 409)
	a.expect(a.call("POST", "/api/v1/farmers/"+twinID+"/merge", adminTok, map[string]any{"target_farmer_id": marieID, "reason": "again"}), 409)
	if n := len(items(a.expect(a.call("GET", "/api/v1/farmers?search=uwimana", adminTok, nil), 200))); n != 1 {
		t.Fatalf("merged farmers are hidden from search, expected 1, got %d", n)
	}
}

func TestFarmsGroupsAndConsents(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, _ := coop(a, "COOP-A", "admin-a@kawaa.test")

	group := a.expect(a.call("POST", "/api/v1/farmer-groups", adminTok, map[string]any{"code": "kabeza-1", "name": "Kabeza group", "facility_id": site1}), 201)
	a.expect(a.call("POST", "/api/v1/farmer-groups", adminTok, map[string]any{"code": "KABEZA-1", "name": "Dup"}), 409)
	farmer := a.expect(a.call("POST", "/api/v1/farmers", adminTok, map[string]any{"full_name": "Jean Bosco", "home_facility_id": site1, "group_id": str(group, "id")}), 201)
	fid := str(farmer, "id")

	big := a.expect(a.call("POST", "/api/v1/farmers/"+fid+"/farms", adminTok, map[string]any{
		"name": "Hill plot", "area_hectares": "5.5", "tree_count": 2400, "varieties": []string{"Bourbon", "bourbon", "Jackson"},
		"location": map[string]any{"lat": -1.43, "lng": 29.59},
	}), 201)
	if str(big, "eudr_status") != "polygon_required" || str(big, "area_hectares") != "5.5000" {
		t.Fatalf("a 5.5 ha plot without boundary needs a polygon: %s", big.Raw)
	}
	if v := big.Body["varieties"].([]any); len(v) != 2 {
		t.Fatalf("varieties should be de-duplicated: %v", v)
	}
	farmPath := "/api/v1/farmers/" + fid + "/farms/" + str(big, "id")
	a.expect(a.call("PATCH", farmPath, adminTok, map[string]any{
		"boundary": map[string]any{"type": "Polygon", "coordinates": [][][]float64{{{29.59, -1.43}, {29.60, -1.43}, {29.60, -1.44}}}},
	}), 422)
	fixed := a.expect(a.call("PATCH", farmPath, adminTok, map[string]any{
		"boundary": map[string]any{"type": "Polygon", "coordinates": [][][]float64{{{29.59, -1.43}, {29.60, -1.43}, {29.60, -1.44}, {29.59, -1.43}}}},
	}), 200)
	if str(fixed, "eudr_status") != "ok" {
		t.Fatalf("plot with boundary should be EUDR ok: %s", fixed.Raw)
	}
	a.expect(a.call("POST", "/api/v1/farmers/"+fid+"/farms", adminTok, map[string]any{"name": "Bad", "area_hectares": "-1"}), 422)
	a.expect(a.call("POST", "/api/v1/farmers/"+fid+"/farms", adminTok, map[string]any{"name": "Bad", "area_hectares": "0"}), 422)

	// Consent history: the latest decision per type wins.
	a.expect(a.call("POST", "/api/v1/farmers/"+fid+"/consents", adminTok, map[string]any{"consent_type": "sms", "granted": true, "method": "verbal"}), 201)
	withdrawn := a.expect(a.call("POST", "/api/v1/farmers/"+fid+"/consents", adminTok, map[string]any{"consent_type": "sms", "granted": false, "method": "signed_form"}), 201)
	cs := withdrawn.Body["consents"].([]any)
	if len(cs) != 1 || cs[0].(map[string]any)["granted"] != false {
		t.Fatalf("latest sms consent should be withdrawn: %s", withdrawn.Raw)
	}

	// Updating: phone normalization, national ID set then cleared.
	upd := a.expect(a.call("PATCH", "/api/v1/farmers/"+fid, adminTok, map[string]any{"phone": "0722 333 444", "national_id": "AB123456", "clear_group": true}), 200)
	if str(upd, "phone") != "+250722333444" || str(upd, "national_id_masked") != "****3456" || upd.Body["group_id"] != nil {
		t.Fatalf("unexpected update result: %s", upd.Raw)
	}
	cleared := a.expect(a.call("PATCH", "/api/v1/farmers/"+fid, adminTok, map[string]any{"national_id": ""}), 200)
	if cleared.Body["national_id_masked"] != nil {
		t.Fatalf("national ID should be cleared: %s", cleared.Raw)
	}
	a.expect(a.call("PATCH", "/api/v1/farmers/"+fid, adminTok, map[string]any{"phone": "12"}), 422)

	check := a.expect(a.call("POST", "/api/v1/farmers/duplicate-check", adminTok, map[string]any{"full_name": "Bosco Jean"}), 200)
	if len(check.Body["candidates"].([]any)) != 1 {
		t.Fatalf("duplicate check should find Jean Bosco: %s", check.Raw)
	}
}
