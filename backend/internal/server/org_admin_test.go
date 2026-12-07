package server_test

import (
	"testing"
	"time"
)

// The account the platform makes for a cooperative manages its users and nothing of its coffee or
// money. It appoints the Director, who does the rest.
func TestOrgAdmin(t *testing.T) {
	a := newAPI(t, time.Minute)
	root := a.token("root@kawaa.test", "root-password-123")
	a.expect(a.send("POST", "/api/v1/organizations", root, map[string]any{
		"code": "COOP-OA", "name": "Coop", "type": "cooperative",
		"admin": map[string]any{"email": "orgadmin@oa.test", "full_name": "Org Admin", "password": "password-123"},
	}), 201)
	tok := a.token("orgadmin@oa.test", "password-123")

	members := items(a.expect(a.call("GET", "/api/v1/members", tok, nil), 200))
	role := members[0].(map[string]any)["roles"].([]any)[0].(map[string]any)
	if role["code"] != "user_admin" || role["facility_id"] != nil {
		t.Fatalf("the first member is the Org Admin of the whole organization: %v", role)
	}
	a.expect(a.call("GET", "/api/v1/roles", tok, nil), 200)
	a.expect(a.call("GET", "/api/v1/facilities", tok, nil), 200)

	a.expect(a.call("POST", "/api/v1/members", tok, map[string]any{
		"email": "director@oa.test", "full_name": "Director", "password": "password-123",
		"roles": []any{map[string]any{"role_code": "organization_admin"}},
	}), 201)
	site := map[string]any{"code": "S1", "name": "Site", "type": "collection_site"}
	a.expect(a.call("POST", "/api/v1/facilities", tok, site), 403)
	for _, path := range []string{"/api/v1/farmers", "/api/v1/ledger/journal", "/api/v1/cashbook/entries"} {
		a.expect(a.call("GET", path, tok, nil), 403)
	}
	a.expect(a.call("POST", "/api/v1/facilities", a.token("director@oa.test", "password-123"), site), 201)
}
