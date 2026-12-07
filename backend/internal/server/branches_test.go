package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// KOPAKAMA's shape: a branch is a washing station with its own warehouse and
// the collection sites that feed it, while the dry mill holding processed
// coffee belongs to the organization because every branch sends to it.
// See ADR 0002.
func TestBranchesGroupFacilities(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, _ := coop(a, "KOPAKAMA", "admin-kopakama@kawaa.test")

	mushubati := a.expect(a.call("POST", "/api/v1/branches", adminTok, map[string]any{
		"code": "mushubati", "name": "Mushubati", "district": "KARONGI", "sector": "RUBENGERA",
		"contact_name": "Branch Manager", "contact_phone": "0789047172",
	}), 201)
	if str(mushubati, "code") != "MUSHUBATI" {
		t.Fatalf("code should be normalized: %s", mushubati.Raw)
	}
	if str(mushubati, "contact_phone") != "+250789047172" {
		t.Fatalf("phone should be stored in E.164: %s", mushubati.Raw)
	}
	branchID := str(mushubati, "id")

	kabutare := str(a.expect(a.call("POST", "/api/v1/branches", adminTok,
		map[string]any{"code": "KABUTARE", "name": "Kabutare"}), 201), "id")

	a.expect(a.call("POST", "/api/v1/branches", adminTok, map[string]any{"code": "MUSHUBATI", "name": "Dup"}), 409)
	a.expect(a.call("POST", "/api/v1/branches", adminTok, map[string]any{"code": "BAD", "name": "Bad phone", "contact_phone": "12"}), 422)

	// A branch holds a station and a warehouse as well as its collection sites.
	station := str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "MUSH-WS", "name": "Mushubati washing station", "type": "washing_station", "branch_id": branchID,
	}), 201), "id")
	a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "MUSH-WH", "name": "Mushubati warehouse", "type": "warehouse", "branch_id": branchID,
	}), 201)
	// The dry mill and the warehouse for processed coffee are not in a branch:
	// they serve the whole organization, so they are created without one.
	mill := a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "KOPA-DM", "name": "KOPAKAMA dry mill", "type": "dry_mill",
	}), 201)
	if mill.Body["branch_id"] != nil {
		t.Fatalf("the dry mill should sit at organization level: %s", mill.Raw)
	}
	a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "KOPA-WH", "name": "Processed coffee warehouse", "type": "warehouse",
	}), 201)

	// A branch id that does not exist is a field error, not a 500.
	bad := a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "NOPE", "name": "Nowhere", "type": "warehouse", "branch_id": uuid.NewString(),
	}), 422)
	if len(bad.Body["errors"].([]any)) == 0 {
		t.Fatalf("expected a field error for branch_id: %s", bad.Raw)
	}

	// A site created before branches existed belongs to no branch, and can be
	// moved into one afterwards.
	before := a.expect(a.call("GET", "/api/v1/facilities/"+site1, adminTok, nil), 200)
	if before.Body["branch_id"] != nil {
		t.Fatalf("an unassigned facility should have no branch: %s", before.Raw)
	}
	moved := a.expect(a.call("PATCH", "/api/v1/facilities/"+site1, adminTok, map[string]any{"branch_id": branchID}), 200)
	if str(moved, "branch_id") != branchID {
		t.Fatalf("the site should now be in the branch: %s", moved.Raw)
	}

	// Filtering: by branch, and the facilities that belong to no branch.
	inBranch := items(a.expect(a.call("GET", "/api/v1/facilities?branch_id="+branchID, adminTok, nil), 200))
	if len(inBranch) != 3 { // the site, the station, the warehouse
		t.Fatalf("expected 3 facilities in Mushubati, got %d", len(inBranch))
	}
	// branch_id=none is how the organization's own places are listed: the dry
	// mill and the warehouse holding processed coffee.
	orgLevel := items(a.expect(a.call("GET", "/api/v1/facilities?branch_id=none", adminTok, nil), 200))
	codes := map[string]bool{}
	for _, it := range orgLevel {
		f := it.(map[string]any)
		if f["branch_id"] != nil {
			t.Fatalf("branch_id=none must return only organization-level facilities: %s", it)
		}
		codes[f["code"].(string)] = true
	}
	if !codes["KOPA-DM"] || !codes["KOPA-WH"] {
		t.Fatalf("the mill and its warehouse should be listed at organization level: %v", codes)
	}
	if n := len(items(a.expect(a.call("GET", "/api/v1/facilities?branch_id=none&type=dry_mill", adminTok, nil), 200))); n != 1 {
		t.Fatalf("expected exactly one organization-level dry mill, got %d", n)
	}
	// Combined with the type filter, which is how a branch's stations are found.
	stations := items(a.expect(a.call("GET", "/api/v1/facilities?branch_id="+branchID+"&type=washing_station", adminTok, nil), 200))
	if len(stations) != 1 || stations[0].(map[string]any)["id"] != station {
		t.Fatalf("expected only the station: %v", stations)
	}

	// Detaching puts a facility back under the organization itself.
	detached := a.expect(a.call("PATCH", "/api/v1/facilities/"+site1, adminTok,
		map[string]any{"branch_id": "00000000-0000-0000-0000-000000000000"}), 200)
	if detached.Body["branch_id"] != nil {
		t.Fatalf("the site should be detached: %s", detached.Raw)
	}

	// A branch is closed by making it inactive, never deleted, so its history
	// and its facilities survive.
	off := a.expect(a.call("PATCH", "/api/v1/branches/"+kabutare, adminTok, map[string]any{"status": "inactive"}), 200)
	if str(off, "status") != "inactive" {
		t.Fatalf("expected inactive: %s", off.Raw)
	}
	if n := len(items(a.expect(a.call("GET", "/api/v1/branches", adminTok, nil), 200))); n != 2 {
		t.Fatalf("both branches should still be listed, got %d", n)
	}
}

// A branch belongs to one tenant, and the composite key to branches stops a
// facility pointing at another organization's branch (ADR 0001, item 5).
func TestBranchesAreTenantScoped(t *testing.T) {
	a := newAPI(t, time.Minute)
	tokA, siteA, _ := coop(a, "COOP-A", "admin-a@branches.test")
	tokB, _, _ := coop(a, "COOP-B", "admin-b@branches.test")

	branchA := str(a.expect(a.call("POST", "/api/v1/branches", tokA, map[string]any{"code": "BR-A", "name": "Branch A"}), 201), "id")

	// B cannot see it, fetch it, or change it.
	if n := len(items(a.expect(a.call("GET", "/api/v1/branches", tokB, nil), 200))); n != 0 {
		t.Fatalf("B must see none of A's branches, got %d", n)
	}
	a.expect(a.call("GET", "/api/v1/branches/"+branchA, tokB, nil), 404)
	a.expect(a.call("PATCH", "/api/v1/branches/"+branchA, tokB, map[string]any{"name": "Stolen"}), 404)

	// And B cannot attach one of its own facilities to A's branch.
	a.expect(a.call("POST", "/api/v1/facilities", tokB, map[string]any{
		"code": "B-WH", "name": "B warehouse", "type": "warehouse", "branch_id": branchA,
	}), 422)

	// A's own facility can be attached, proving the refusal above is about the
	// tenant rather than a broken request.
	a.expect(a.call("PATCH", "/api/v1/facilities/"+siteA, tokA, map[string]any{"branch_id": branchA}), 200)
}

// A role at a washing station covers the collection sites of its branch, and no others: its holder
// reads their prices and proposes for them, and approval stays with the whole organization.
func TestStationRoleCoversItsBranchSites(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, own, other := coop(a, "BRANCHCO", "admin-branch@kawaa.test")

	facility := func(body map[string]any) string {
		return str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, body), 201), "id")
	}
	branch := str(a.expect(a.call("POST", "/api/v1/branches", adminTok,
		map[string]any{"code": "NORTH", "name": "North"}), 201), "id")
	station := facility(map[string]any{"code": "N-WS", "name": "North station", "type": "washing_station", "branch_id": branch})
	a.expect(a.call("PATCH", "/api/v1/facilities/"+own, adminTok, map[string]any{"branch_id": branch}), 200)

	season := str(a.expect(a.call("POST", "/api/v1/sessions", adminTok, map[string]any{
		"code": "S1", "name": "Season", "starts_on": "2026-03-01", "ends_on": "2026-07-31",
		"facility_ids": []string{own, other},
	}), 201), "id")
	kind := str(a.expect(a.call("POST", "/api/v1/coffee-types", adminTok,
		map[string]any{"code": "ARABICA", "name": "Arabica"}), 201), "id")
	grade := str(a.expect(a.call("POST", "/api/v1/grades", adminTok, map[string]any{
		"coffee_type_id": kind, "coffee_form": "cherry", "code": "A", "name": "Grade A",
	}), 201), "id")

	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "station-pricer@kawaa.test", "full_name": "Station Pricer", "password": "pricer-pass-1",
		"roles": []any{map[string]any{"role_code": "cooperative_admin", "facility_id": station}},
	}), 201)
	tok := a.token("station-pricer@kawaa.test", "pricer-pass-1")

	board := a.expect(a.call("GET", "/api/v1/sessions/"+season+"/price-board", tok, nil), 200)
	sites := board.Body["sites"].([]any)
	if len(sites) != 1 || sites[0].(map[string]any)["facility_id"] != own {
		t.Fatalf("a station role should see only its branch's site: %s", board.Raw)
	}

	propose := func(token, site string) resp {
		return a.call("POST", "/api/v1/sessions/"+season+"/prices", token, map[string]any{"entries": []any{
			map[string]any{"facility_id": site, "grade_id": grade, "price_per_kg": "600"},
		}})
	}
	a.expect(propose(tok, other), 403)
	mine := items(a.expect(propose(tok, own), 201))[0].(map[string]any)["id"].(string)
	a.expect(a.call("POST", "/api/v1/prices/approve", tok, map[string]any{"ids": []string{mine}}), 403)
	a.expect(a.call("POST", "/api/v1/prices/withdraw", tok, map[string]any{"ids": []string{mine}}), 200)

	// A station made without a branch is given its own, which covers no site until one is put in it.
	made := a.expect(a.call("POST", "/api/v1/facilities", adminTok,
		map[string]any{"code": "LONE-WS", "name": "Lone station", "type": "washing_station"}), 201)
	if str(made, "branch_id") == "" || str(made, "branch_id") == branch {
		t.Fatalf("a washing station should get a branch of its own: %s", made.Raw)
	}
	lone := str(made, "id")
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "lone-pricer@kawaa.test", "full_name": "Lone Pricer", "password": "pricer-pass-1",
		"roles": []any{map[string]any{"role_code": "cooperative_admin", "facility_id": lone}},
	}), 201)
	a.expect(propose(a.token("lone-pricer@kawaa.test", "pricer-pass-1"), own), 403)
}

// A branch director directs one station: the role is given at a washing station only, covers the
// station's collection sites, and opens nothing that belongs to the whole organization.
func TestBranchDirector(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, own, other := coop(a, "DIRCO", "admin-dir@kawaa.test")
	branch := str(a.expect(a.call("POST", "/api/v1/branches", adminTok,
		map[string]any{"code": "EAST", "name": "East"}), 201), "id")
	station := str(a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
		"code": "E-WS", "name": "East station", "type": "washing_station", "branch_id": branch,
	}), 201), "id")
	a.expect(a.call("PATCH", "/api/v1/facilities/"+own, adminTok, map[string]any{"branch_id": branch}), 200)

	add := func(email string, role map[string]any) resp {
		return a.call("POST", "/api/v1/members", adminTok, map[string]any{
			"email": email, "full_name": "Branch Director", "password": "director-pass-1", "roles": []any{role},
		})
	}
	a.expect(add("whole@kawaa.test", map[string]any{"role_code": "branch_director"}), 422)
	a.expect(add("at-site@kawaa.test", map[string]any{"role_code": "branch_director", "facility_id": own}), 422)
	a.expect(add("east@kawaa.test", map[string]any{"role_code": "branch_director", "facility_id": station}), 201)

	tok := a.token("east@kawaa.test", "director-pass-1")
	a.expect(a.call("GET", "/api/v1/facilities/"+own, tok, nil), 200)
	a.expect(a.call("GET", "/api/v1/facilities/"+other, tok, nil), 404)
	a.expect(a.call("GET", "/api/v1/stock/on-hand?facility_id="+station, tok, nil), 200)
	a.expect(a.call("GET", "/api/v1/ledger/journal", tok, nil), 403)
	a.expect(a.call("GET", "/api/v1/members", tok, nil), 403)
}
