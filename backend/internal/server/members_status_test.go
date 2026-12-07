package server_test

import (
	"testing"
	"time"
)

// An organization administrator suspends and reinstates its own people.
//
// Suspension is from this organization, not from Kawaa: authz.LoadGrants stops
// a suspended member on their next request, and their login is left alone
// because the same person may belong to other organizations.
func TestMemberSuspendAndReinstate(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	org := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "kopakama", "name": "KOPAKAMA", "type": "cooperative",
		"admin": map[string]any{
			"email": "director@kopakama.test", "full_name": "Director", "password": "director-pass-123",
		},
	}), 201)
	orgID := str(org, "id")
	directorTok := a.token("director@kopakama.test", "director-pass-123")

	// A second administrator, so the lockout guard is not what we trip over.
	a.expect(a.call("POST", "/api/v1/members", directorTok, map[string]any{
		"full_name": "Deputy", "email": "deputy@kopakama.test", "password": "deputy-pass-123",
		"roles": []any{map[string]any{"role_code": "organization_admin"}},
	}), 201)

	// And an ordinary member to act on.
	staff := a.expect(a.call("POST", "/api/v1/members", directorTok, map[string]any{
		"full_name": "Site Manager", "email": "manager@kopakama.test", "password": "manager-pass-123",
		"roles": []any{map[string]any{"role_code": "collection_site_manager"}},
	}), 201)
	staffID := str(staff, "id")

	t.Run("a suspended member loses the organization at once", func(t *testing.T) {
		staffTok := a.token("manager@kopakama.test", "manager-pass-123")
		a.expect(a.call("GET", "/api/v1/farmers", staffTok, nil), 200)

		res := a.expect(a.call("PATCH", "/api/v1/members/"+staffID, directorTok,
			map[string]any{"status": "suspended", "reason": "left the cooperative"}), 200)
		if res.Body["status"] != "suspended" {
			t.Fatalf("status = %v, want suspended", res.Body["status"])
		}

		// The access token they already hold stops working for the tenant.
		a.expect(a.call("GET", "/api/v1/farmers", staffTok, nil), 403)
	})

	t.Run("their login still works; the suspension is from this organization", func(t *testing.T) {
		// Signing in must still succeed, because the same person could belong
		// to another organization. They simply have no active one here.
		login := a.login("manager@kopakama.test", "manager-pass-123")
		if login.Body["active_organization_id"] != nil {
			t.Fatalf("a suspended member should have no active organization, got %v",
				login.Body["active_organization_id"])
		}
	})

	t.Run("reinstating gives the organization back", func(t *testing.T) {
		a.expect(a.call("PATCH", "/api/v1/members/"+staffID, directorTok,
			map[string]any{"status": "active"}), 200)
		staffTok := a.token("manager@kopakama.test", "manager-pass-123")
		a.expect(a.call("GET", "/api/v1/farmers", staffTok, nil), 200)
	})

	t.Run("the list shows the status, and setting it again is harmless", func(t *testing.T) {
		a.expect(a.call("PATCH", "/api/v1/members/"+staffID, directorTok,
			map[string]any{"status": "active"}), 200)
		for _, m := range items(a.expect(a.call("GET", "/api/v1/members", directorTok, nil), 200)) {
			row := m.(map[string]any)
			if row["id"] == staffID && row["status"] != "active" {
				t.Fatalf("status = %v, want active", row["status"])
			}
		}
	})

	t.Run("nobody suspends themselves", func(t *testing.T) {
		me := a.expect(a.call("GET", "/api/v1/me", directorTok, nil), 200)
		self, _ := me.Body["member_id"].(string)
		if self == "" {
			t.Fatal("the director should have a member_id")
		}
		a.expect(a.call("PATCH", "/api/v1/members/"+self, directorTok,
			map[string]any{"status": "suspended"}), 422)
	})

	t.Run("an organization cannot be left with nobody to manage its people", func(t *testing.T) {
		// There is no separate guard for this: suspending is only open to an
		// active member who holds member.manage across the organization, and
		// nobody may suspend themselves, so the one doing it is always still
		// there afterwards. Suspend every other manager and check that holds.
		var deputyID string
		for _, m := range items(a.expect(a.call("GET", "/api/v1/members", directorTok, nil), 200)) {
			row := m.(map[string]any)
			if row["full_name"] == "Deputy" {
				deputyID = row["id"].(string)
			}
		}
		a.expect(a.call("PATCH", "/api/v1/members/"+deputyID, directorTok,
			map[string]any{"status": "suspended"}), 200)

		deputyTok := a.token("deputy@kopakama.test", "deputy-pass-123")
		a.expect(a.call("GET", "/api/v1/members", deputyTok, nil), 403)

		// The director is now the only manager, and still works.
		a.expect(a.call("GET", "/api/v1/members", directorTok, nil), 200)
		me := a.expect(a.call("GET", "/api/v1/me", directorTok, nil), 200)
		self, _ := me.Body["member_id"].(string)
		a.expect(a.call("PATCH", "/api/v1/members/"+self, directorTok,
			map[string]any{"status": "suspended"}), 422)

		a.expect(a.call("PATCH", "/api/v1/members/"+deputyID, directorTok,
			map[string]any{"status": "active"}), 200)
	})

	t.Run("a member without member.manage cannot change anyone", func(t *testing.T) {
		staffTok := a.token("manager@kopakama.test", "manager-pass-123")
		a.expect(a.call("PATCH", "/api/v1/members/"+staffID, staffTok,
			map[string]any{"status": "suspended"}), 403)
	})

	t.Run("an unknown member is 404 and another organization's is not reachable", func(t *testing.T) {
		a.expect(a.call("PATCH", "/api/v1/members/"+uuidZero, directorTok,
			map[string]any{"status": "suspended"}), 404)

		other := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
			"code": "other-coop", "name": "Other", "type": "cooperative",
			"admin": map[string]any{
				"email": "other@kawaa.test", "full_name": "Other Director", "password": "other-pass-123",
			},
		}), 201)
		otherTok := a.token("other@kawaa.test", "other-pass-123")
		otherMembers := items(a.expect(a.call("GET", "/api/v1/members", otherTok, nil), 200))
		otherID := otherMembers[0].(map[string]any)["id"].(string)
		_ = str(other, "id")

		// Row-level security scopes the update, so it is simply not there.
		a.expect(a.call("PATCH", "/api/v1/members/"+otherID, directorTok,
			map[string]any{"status": "suspended"}), 404)
		_ = orgID
	})
}
