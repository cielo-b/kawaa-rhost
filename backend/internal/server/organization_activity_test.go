package server_test

import (
	"testing"
	"time"
)

func TestOrganizationActivityCountsOnlyTheClientsOwnPeople(t *testing.T) {
	a := newAPI(t, time.Minute)
	root := a.token("root@kawaa.test", "root-password-123")
	a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
		"code": "coop-a", "name": "Cooperative A", "type": "cooperative",
		"admin": map[string]any{"email": "director@coop-a.test", "full_name": "Director A", "password": "password-a-123"},
	}), 201)

	activity := func() map[string]any {
		t.Helper()
		r := a.expect(a.call("GET", "/api/v1/platform/organization-activity", root, nil), 200)
		if len(items(r)) != 1 {
			t.Fatalf("items: %s", r.Raw)
		}
		return items(r)[0].(map[string]any)
	}
	never := activity()
	if never["last_login_at"] != nil || never["last_active_at"] != nil || never["active_users_30d"] != float64(0) {
		t.Fatalf("before anybody signed in: %v", never)
	}

	director := a.token("director@coop-a.test", "password-a-123")
	used := activity()
	if used["last_login_at"] == nil || used["last_active_at"] == nil || used["last_login_by"] != "Director A" || used["active_users_30d"] != float64(1) {
		t.Fatalf("after the director signed in: %v", used)
	}

	a.expect(a.call("GET", "/api/v1/platform/organization-activity", director, nil), 403)
}
