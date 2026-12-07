package server_test

import (
	"testing"
	"time"
)

// The tier above an organization: a system administrator runs the platform and
// appoints administrators, a national administrator onboards and supports
// cooperatives, and neither is a member of any organization.
//
// Rwanda is the only country, so the national tier is a split of capability,
// not of geography — "every organization in the country" and "every
// organization" are the same set. See migration 000014.
func TestAdminTiers(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	// A cooperative to look into, with its own administrator.
	org := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "kopakama", "name": "KOPAKAMA", "type": "cooperative",
		"admin": map[string]any{
			"email": "director@kopakama.test", "full_name": "Director", "password": "director-pass-123",
		},
	}), 201)
	orgID := str(org, "id")

	t.Run("a system admin reports its tier and may appoint either kind", func(t *testing.T) {
		me := a.expect(a.call("GET", "/api/v1/me", rootTok, nil), 200)
		if me.Body["admin_level"] != "system" {
			t.Fatalf("admin_level = %v, want system", me.Body["admin_level"])
		}
		levels, _ := me.Body["creatable_admin_levels"].([]any)
		if len(levels) != 2 || levels[0] != "system" || levels[1] != "national" {
			t.Fatalf("creatable_admin_levels = %v, want [system national]", levels)
		}
	})

	t.Run("a system admin reads any organization's members", func(t *testing.T) {
		res := a.expect(a.call("GET", "/api/v1/organizations/"+orgID+"/members", rootTok, nil), 200)
		list := items(res)
		if len(list) != 1 {
			t.Fatalf("expected the organization's one member, got %d: %s", len(list), res.Raw)
		}
		m := list[0].(map[string]any)
		if m["full_name"] != "Director" {
			t.Fatalf("full_name = %v", m["full_name"])
		}
		// Every role carries its site's name, so no caller needs /facilities.
		roles, _ := m["roles"].([]any)
		if len(roles) == 0 {
			t.Fatal("the first administrator should hold a role")
		}
		for _, r := range roles {
			if _, ok := r.(map[string]any)["facility_name"]; !ok {
				t.Fatalf("role is missing facility_name: %v", r)
			}
		}
	})

	t.Run("an unknown organization is 404, not an empty list", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/organizations/"+uuidZero+"/members", rootTok, nil), 404)
	})

	var nationalTok string
	t.Run("a system admin appoints a national admin", func(t *testing.T) {
		created := a.expect(a.call("POST", "/api/v1/admins", rootTok, map[string]any{
			"level": "national",
			"user": map[string]any{
				"email": "national@kawaa.test", "full_name": "National Operator",
				"password": "national-pass-123",
			},
		}), 201)
		if created.Body["level"] != "national" {
			t.Fatalf("level = %v, want national", created.Body["level"])
		}
		if created.Body["country_code"] != nil {
			t.Fatalf("country_code = %v, want null: there is one country", created.Body["country_code"])
		}
		nationalTok = a.token("national@kawaa.test", "national-pass-123")
	})

	t.Run("a national admin stays above the organizations", func(t *testing.T) {
		me := a.expect(a.call("GET", "/api/v1/me", nationalTok, nil), 200)
		if me.Body["admin_level"] != "national" {
			t.Fatalf("admin_level = %v, want national", me.Body["admin_level"])
		}
		if me.Body["active_organization_id"] != nil {
			t.Fatal("a national admin belongs to no organization")
		}
		// They may not appoint anyone, so the dashboard offers no levels.
		if levels, _ := me.Body["creatable_admin_levels"].([]any); len(levels) != 0 {
			t.Fatalf("creatable_admin_levels = %v, want empty", levels)
		}
	})

	t.Run("a national admin onboards cooperatives and reads their members", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/organizations/"+orgID+"/members", nationalTok, nil), 200)
		a.expect(a.call("GET", "/api/v1/organizations", nationalTok, nil), 200)
		a.expect(a.call("POST", "/api/v1/organizations", nationalTok, map[string]any{
			"code": "coop-two", "name": "Second Cooperative", "type": "cooperative",
			"admin": map[string]any{
				"email": "two@kawaa.test", "full_name": "Two", "password": "two-pass-1234",
			},
		}), 201)
	})

	t.Run("a national admin may not appoint administrators", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/admins", nationalTok, nil), 403)
		a.expect(a.call("POST", "/api/v1/admins", nationalTok, map[string]any{
			"level": "national",
			"user": map[string]any{
				"email": "sneaky@kawaa.test", "full_name": "Sneaky", "password": "sneaky-pass-123",
			},
		}), 403)
	})

	t.Run("a cooperative's own administrator reaches none of it", func(t *testing.T) {
		directorTok := a.token("director@kopakama.test", "director-pass-123")
		// They are a member, so they have no tier above the organization.
		me := a.expect(a.call("GET", "/api/v1/me", directorTok, nil), 200)
		if me.Body["admin_level"] != nil {
			t.Fatalf("admin_level = %v, want null for a member", me.Body["admin_level"])
		}
		a.expect(a.call("GET", "/api/v1/admins", directorTok, nil), 403)
		// Not even their own organization: this route is for the tier above.
		a.expect(a.call("GET", "/api/v1/organizations/"+orgID+"/members", directorTok, nil), 403)
	})

	t.Run("either tier appoints an organization administrator", func(t *testing.T) {
		// The reason this exists: POST /members needs member.manage inside the
		// organization, so an organization whose last administrator is gone
		// could never appoint another.
		appointed := a.expect(a.call("POST", "/api/v1/organizations/"+orgID+"/administrators", nationalTok,
			map[string]any{
				"full_name": "Second Director", "email": "second@kopakama.test",
				"password": "second-pass-123",
			}), 201)
		if appointed.Body["full_name"] != "Second Director" {
			t.Fatalf("full_name = %v", appointed.Body["full_name"])
		}
		roles, _ := appointed.Body["roles"].([]any)
		if len(roles) != 1 {
			t.Fatalf("expected exactly the administrator role, got %v", roles)
		}
		if code := roles[0].(map[string]any)["code"]; code != "user_admin" {
			t.Fatalf("role code = %v, want user_admin", code)
		}

		// And they can really sign in to manage its users, a new Director included.
		tok := a.token("second@kopakama.test", "second-pass-123")
		me := a.expect(a.call("GET", "/api/v1/me", tok, nil), 200)
		if me.Body["active_organization_id"] != orgID {
			t.Fatalf("the new administrator should land in the organization, got %v",
				me.Body["active_organization_id"])
		}
		a.expect(a.call("GET", "/api/v1/members", tok, nil), 200)
		a.expect(a.call("POST", "/api/v1/members", tok, map[string]any{
			"email": "third@kopakama.test", "full_name": "Third Director", "password": "third-pass-123",
			"roles": []any{map[string]any{"role_code": "organization_admin"}},
		}), 201)
	})

	t.Run("appointing needs an identifier and a real organization", func(t *testing.T) {
		a.expect(a.call("POST", "/api/v1/organizations/"+orgID+"/administrators", rootTok,
			map[string]any{"full_name": "No Way To Sign In"}), 422)
		a.expect(a.call("POST", "/api/v1/organizations/"+uuidZero+"/administrators", rootTok,
			map[string]any{
				"full_name": "Nobody", "email": "nobody@kawaa.test", "password": "nobody-pass-123",
			}), 404)
	})

	t.Run("a cooperative administrator cannot appoint through this route", func(t *testing.T) {
		// It is the tier above an organization reaching in; a member uses
		// POST /members, which checks member.manage and escalation.
		directorTok := a.token("director@kopakama.test", "director-pass-123")
		a.expect(a.call("POST", "/api/v1/organizations/"+orgID+"/administrators", directorTok,
			map[string]any{
				"full_name": "Sneaky", "email": "sneaky2@kawaa.test", "password": "sneaky-pass-123",
			}), 403)
	})

	t.Run("both tiers are listed, and one cannot disable itself", func(t *testing.T) {
		res := a.expect(a.call("GET", "/api/v1/admins", rootTok, nil), 200)
		if len(items(res)) != 2 {
			t.Fatalf("expected the system and national admins, got %s", res.Raw)
		}
		filtered := a.expect(a.call("GET", "/api/v1/admins?level=national", rootTok, nil), 200)
		if len(items(filtered)) != 1 {
			t.Fatalf("level filter did not narrow: %s", filtered.Raw)
		}

		me := a.expect(a.call("GET", "/api/v1/me", rootTok, nil), 200)
		self := me.Body["user"].(map[string]any)["id"].(string)
		a.expect(a.call("PATCH", "/api/v1/admins/"+self, rootTok,
			map[string]any{"status": "disabled"}), 422)
	})

	t.Run("disabling a national admin ends their session", func(t *testing.T) {
		list := items(a.expect(a.call("GET", "/api/v1/admins?level=national", rootTok, nil), 200))
		id := list[0].(map[string]any)["id"].(string)
		a.expect(a.call("PATCH", "/api/v1/admins/"+id, rootTok,
			map[string]any{"status": "disabled", "reason": "left the programme"}), 200)
		// The access token is still valid until it expires, but the account is
		// disabled, so a fresh sign-in must fail.
		a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{
			"identifier": "national@kawaa.test", "password": "national-pass-123",
		}), 403)
	})
}

const uuidZero = "00000000-0000-0000-0000-000000000000"
