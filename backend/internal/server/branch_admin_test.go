package server_test

import (
	"testing"
	"time"
)

// A station's Branch Admin looks after the staff of that station and its collection sites. Nobody
// elsewhere is visible or reachable, and no role beyond the station's jobs can be given.
func TestBranchAdminManagesOnlyTheirStation(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, _, _ := coop(a, "COOP-BA", "admin@ba.test")

	branch := func(code string) (string, string) {
		station := a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
			"code": code, "name": code, "type": "washing_station"}), 201)
		site := a.expect(a.call("POST", "/api/v1/facilities", adminTok, map[string]any{
			"code": code + "-CS", "name": code + " site", "type": "collection_site", "branch_id": str(station, "branch_id")}), 201)
		return str(station, "id"), str(site, "id")
	}
	mine, mySite := branch("MINE")
	theirs, _ := branch("THEIRS")

	role := func(code, at string) map[string]any {
		r := map[string]any{"role_code": code}
		if at != "" {
			r["facility_id"] = at
		}
		return r
	}
	add := func(tok, email string, roles ...any) resp {
		return a.call("POST", "/api/v1/members", tok, map[string]any{
			"email": email, "full_name": email, "password": "password-123", "roles": roles})
	}
	created := func(email string, roles ...any) string {
		return str(a.expect(add(adminTok, email, roles...), 201), "id")
	}

	a.expect(add(adminTok, "nowhere@ba.test", role("branch_admin", "")), 422)
	a.expect(add(adminTok, "atsite@ba.test", role("branch_admin", mySite)), 422)
	self := created("branchadmin@ba.test", role("branch_admin", mine))
	director := created("director@ba.test", role("branch_director", mine))
	other := created("other@ba.test", role("washing_station_staff", theirs))
	both := created("both@ba.test", role("washing_station_staff", mine), role("washing_station_staff", theirs))
	orgWide := created("orgwide@ba.test", role("finance_officer", ""))
	tok := a.token("branchadmin@ba.test", "password-123")

	// They add staff at their station and its collection site, with jobs they do not do themselves.
	clerk := a.expect(add(tok, "clerk@ba.test", role("finance_officer", mine)), 201)
	if clerk.Body["manageable"] != true {
		t.Fatalf("their own staff are manageable: %s", clerk.Raw)
	}
	id := str(clerk, "id")
	a.expect(add(tok, "weigher@ba.test", role("collection_site_manager", mySite)), 201)

	// Not elsewhere, not for the whole organization, not the roles above a station's jobs.
	a.expect(add(tok, "x1@ba.test", role("washing_station_staff", theirs)), 403)
	a.expect(add(tok, "x2@ba.test", role("washing_station_staff", "")), 403)
	for _, code := range []string{"branch_admin", "branch_director", "cooperative_admin", "organization_admin"} {
		a.expect(add(tok, "x3@ba.test", role(code, mine)), 403)
	}
	a.expect(add(tok, "x4@ba.test", role("washing_station_staff", mine), role("washing_station_staff", theirs)), 403)
	// Nor taking on an account that exists already.
	a.expect(add(tok, "root@kawaa.test", role("washing_station_staff", mine)), 409)

	listed := map[string]bool{}
	for _, x := range items(a.expect(a.call("GET", "/api/v1/members?limit=200", tok, nil), 200)) {
		m := x.(map[string]any)
		listed[m["email"].(string)] = m["manageable"] == true
	}
	want := map[string]bool{"branchadmin@ba.test": false, "director@ba.test": false, "clerk@ba.test": true, "weigher@ba.test": true}
	if len(listed) != len(want) {
		t.Fatalf("only the station's own people are listed: %v", listed)
	}
	for email, manageable := range want {
		if got, ok := listed[email]; !ok || got != manageable {
			t.Fatalf("%s: listed %v manageable %v, want manageable %v", email, ok, got, manageable)
		}
	}

	// Every way of changing a member: refused for the station's director and themselves, unknown for
	// people elsewhere.
	changes := func(member string, status int) {
		t.Helper()
		p := "/api/v1/members/" + member
		a.expect(a.call("PATCH", p, tok, map[string]any{"status": "suspended"}), status)
		a.expect(a.call("PATCH", p+"/details", tok, map[string]any{"email": "taken@ba.test"}), status)
		a.expect(a.call("PUT", p+"/roles", tok, map[string]any{"roles": []any{role("washing_station_staff", mine)}}), status)
		a.expect(a.call("PUT", p+"/2fa/require", tok, map[string]any{"required": true}), status)
		a.expect(a.call("POST", p+"/2fa/reset", tok, nil), status)
		a.expect(a.call("POST", p+"/unlock", tok, nil), status)
		a.expect(a.call("POST", p+"/password", tok, map[string]any{"password": "stolen-pass-1"}), status)
	}
	changes(director, 403)
	for _, member := range []string{other, both, orgWide} {
		changes(member, 404)
		a.expect(a.call("GET", "/api/v1/members/"+member+"/permissions", tok, nil), 404)
	}
	a.expect(a.call("PATCH", "/api/v1/members/"+self+"/details", tok, map[string]any{"full_name": "Me"}), 403)
	a.expect(a.call("PUT", "/api/v1/members/"+id+"/permissions", tok, map[string]any{"overrides": []any{}}), 403)
	a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{"code": "mine", "name": "Mine", "permissions": []any{"member.read"}}), 403)

	// Their own staff: all of it works.
	p := "/api/v1/members/" + id
	a.expect(a.call("PATCH", p+"/details", tok, map[string]any{"full_name": "Clerk"}), 200)
	a.expect(a.call("PUT", p+"/roles", tok, map[string]any{"roles": []any{role("station_storekeeper", mine)}}), 200)
	a.expect(a.call("PUT", p+"/roles", tok, map[string]any{"roles": []any{role("station_storekeeper", theirs)}}), 403)
	a.expect(a.call("PUT", p+"/roles", tok, map[string]any{"roles": []any{role("branch_admin", mine)}}), 403)
	a.expect(a.call("PUT", p+"/roles", tok, map[string]any{"roles": []any{}}), 422)
	a.expect(a.call("POST", p+"/password", tok, map[string]any{"password": "second-pass-2"}), 204)
	a.expect(a.call("POST", p+"/unlock", tok, nil), 204)
	a.expect(a.call("GET", p+"/permissions", tok, nil), 200)
	a.expect(a.call("PATCH", p, tok, map[string]any{"status": "suspended"}), 200)

	// A person who also works for another cooperative: their place here is the station's to change,
	// their account is not.
	shared := str(a.expect(add(tok, "shared@ba.test", role("washing_station_staff", mine)), 201), "id")
	otherCoop, _, _ := coop(a, "COOP-BB", "admin@bb.test")
	a.expect(add(otherCoop, "shared@ba.test", role("finance_officer", "")), 201)
	q := "/api/v1/members/" + shared
	a.expect(a.call("PATCH", q+"/details", tok, map[string]any{"email": "moved@ba.test"}), 403)
	a.expect(a.call("POST", q+"/password", tok, map[string]any{"password": "stolen-pass-1"}), 403)
	a.expect(a.call("POST", q+"/unlock", tok, nil), 403)
	a.expect(a.call("PATCH", q, tok, map[string]any{"status": "suspended"}), 200)

	// A permission allowed on top reaches the whole organization, so that person leaves the station's reach.
	a.expect(a.call("PATCH", p, adminTok, map[string]any{"status": "active"}), 200)
	a.expect(a.call("PUT", p+"/permissions", adminTok, map[string]any{
		"overrides": []any{map[string]any{"permission_code": "audit.read", "effect": "allow"}}}), 200)
	changes(id, 404)
}
