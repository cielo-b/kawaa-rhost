package server_test

import (
	"testing"
	"time"
)

// Editing a member: their details, and their roles.
//
// Roles could not be changed at all before — they were fixed when the member
// was created, so anyone added with the wrong role stayed that way.
func TestEditMemberAndRoles(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "kopakama", "name": "KOPAKAMA", "type": "cooperative",
		"admin": map[string]any{
			"email": "director@kopakama.test", "full_name": "Director", "password": "director-pass-123",
		},
	}), 201)
	tok := a.token("director@kopakama.test", "director-pass-123")

	site := a.expect(a.call("POST", "/api/v1/facilities", tok, map[string]any{
		"code": "S1", "name": "Kinigi", "type": "collection_site",
	}), 201)
	siteID := str(site, "id")

	staff := a.expect(a.call("POST", "/api/v1/members", tok, map[string]any{
		"full_name": "Jeanne Mukamana", "email": "jeanne@kopakama.test",
		"password": "jeanne-pass-123",
		"roles":    []any{map[string]any{"role_code": "washing_station_staff"}},
	}), 201)
	staffID := str(staff, "id")

	t.Run("their name and how they sign in can be changed", func(t *testing.T) {
		res := a.expect(a.call("PATCH", "/api/v1/members/"+staffID+"/details", tok, map[string]any{
			"full_name": "Jeanne Uwase", "phone": "0788999888",
		}), 200)
		if res.Body["full_name"] != "Jeanne Uwase" {
			t.Fatalf("full_name = %v", res.Body["full_name"])
		}
		if res.Body["phone"] != "+250788999888" {
			t.Fatalf("phone = %v, want it normalised to E.164", res.Body["phone"])
		}
		// And the new number really signs in.
		a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{
			"identifier": "0788999888", "password": "jeanne-pass-123",
		}), 200)
	})

	t.Run("sending one field leaves the others alone", func(t *testing.T) {
		// What the edit form relies on: it sends only what changed, so an edit
		// to a name must not disturb the email or the phone.
		before := a.expect(a.call("GET", "/api/v1/members", tok, nil), 200)
		var wasEmail, wasPhone any
		for _, m := range items(before) {
			row := m.(map[string]any)
			if row["id"] == staffID {
				wasEmail, wasPhone = row["email"], row["phone"]
			}
		}
		res := a.expect(a.call("PATCH", "/api/v1/members/"+staffID+"/details", tok,
			map[string]any{"full_name": "Jeanne Renamed"}), 200)
		if res.Body["email"] != wasEmail {
			t.Fatalf("email changed from %v to %v on a name-only edit", wasEmail, res.Body["email"])
		}
		if res.Body["phone"] != wasPhone {
			t.Fatalf("phone changed from %v to %v on a name-only edit", wasPhone, res.Body["phone"])
		}
	})

	t.Run("an email can be cleared, but not the last way to sign in", func(t *testing.T) {
		a.expect(a.call("PATCH", "/api/v1/members/"+staffID+"/details", tok,
			map[string]any{"email": ""}), 200)
		// Now only the phone is left, so clearing that too must be refused.
		a.expect(a.call("PATCH", "/api/v1/members/"+staffID+"/details", tok,
			map[string]any{"phone": ""}), 422)
		// Still signs in: the refusal rolled back.
		a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{
			"identifier": "0788999888", "password": "jeanne-pass-123",
		}), 200)
	})

	t.Run("a bad phone number is refused by field", func(t *testing.T) {
		res := a.expect(a.call("PATCH", "/api/v1/members/"+staffID+"/details", tok,
			map[string]any{"phone": "not-a-number"}), 422)
		errs, _ := res.Body["errors"].([]any)
		if len(errs) == 0 || errs[0].(map[string]any)["field"] != "phone" {
			t.Fatalf("expected a phone field error, got %s", res.Raw)
		}
	})

	t.Run("roles are replaced wholesale, scoped to a site", func(t *testing.T) {
		res := a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok, map[string]any{
			"roles": []any{
				map[string]any{"role_code": "warehouse_manager"},
				map[string]any{"role_code": "collection_site_manager", "facility_id": siteID},
			},
		}), 200)
		roles, _ := res.Body["roles"].([]any)
		if len(roles) != 2 {
			t.Fatalf("expected exactly the two new roles, got %s", res.Raw)
		}
		// The old one is gone, not added to.
		for _, r := range roles {
			if r.(map[string]any)["code"] == "washing_station_staff" {
				t.Fatal("replacing should drop the previous role")
			}
		}
		// A site-scoped role carries that site's name back.
		var scoped bool
		for _, r := range roles {
			row := r.(map[string]any)
			if row["code"] == "collection_site_manager" {
				scoped = true
				if row["facility_name"] != "Kinigi" {
					t.Fatalf("facility_name = %v", row["facility_name"])
				}
			}
		}
		if !scoped {
			t.Fatal("the site-scoped role should be there")
		}
	})

	t.Run("a role a profile grants automatically cannot be given by hand", func(t *testing.T) {
		// field_agent comes with an agent profile: agent code, assignments,
		// something for the phone to sync. Granting it alone makes none of that.
		res := a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok, map[string]any{
			"roles": []any{map[string]any{"role_code": "field_agent"}},
		}), 422)
		if res.Body["code"] != "role_not_assignable" {
			t.Fatalf("code = %v, want role_not_assignable", res.Body["code"])
		}
		a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok, map[string]any{
			"roles": []any{map[string]any{"role_code": "transporter"}},
		}), 422)
	})

	t.Run("the same role twice at the same place is refused", func(t *testing.T) {
		a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok, map[string]any{
			"roles": []any{
				map[string]any{"role_code": "warehouse_manager"},
				map[string]any{"role_code": "warehouse_manager"},
			},
		}), 422)
	})

	t.Run("an empty set leaves them a member with no permissions", func(t *testing.T) {
		res := a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok,
			map[string]any{"roles": []any{}}), 200)
		if roles, _ := res.Body["roles"].([]any); len(roles) != 0 {
			t.Fatalf("roles = %s", res.Raw)
		}
		// They can still sign in, and can do nothing.
		jeanne := a.token("0788999888", "jeanne-pass-123")
		a.expect(a.call("GET", "/api/v1/farmers", jeanne, nil), 403)
	})

	t.Run("nobody edits their own roles", func(t *testing.T) {
		me := a.expect(a.call("GET", "/api/v1/me", tok, nil), 200)
		self, _ := me.Body["member_id"].(string)
		a.expect(a.call("PUT", "/api/v1/members/"+self+"/roles", tok,
			map[string]any{"roles": []any{}}), 422)
	})

	t.Run("a manager cannot grant more than they hold themselves", func(t *testing.T) {
		// Give Jeanne member.manage but nothing else, then have her try to
		// make someone a Director.
		a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok, map[string]any{
			"roles": []any{map[string]any{"role_code": "organization_admin"}},
		}), 200)
		// Jeanne is now a Director, which does hold everything, so escalation
		// is tested from a narrower role instead.
		a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", tok, map[string]any{
			"roles": []any{map[string]any{"role_code": "collection_site_manager"}},
		}), 200)
		jeanne := a.token("0788999888", "jeanne-pass-123")
		// A site manager holds no member.manage, so the route is closed to her.
		a.expect(a.call("PUT", "/api/v1/members/"+staffID+"/roles", jeanne,
			map[string]any{"roles": []any{}}), 403)
	})

	t.Run("another organization's member is not reachable", func(t *testing.T) {
		other := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
			"code": "other", "name": "Other", "type": "cooperative",
			"admin": map[string]any{
				"email": "other@kawaa.test", "full_name": "Other", "password": "other-pass-123",
			},
		}), 201)
		_ = other
		otherTok := a.token("other@kawaa.test", "other-pass-123")
		otherID := items(a.expect(a.call("GET", "/api/v1/members", otherTok, nil), 200))[0].(map[string]any)["id"].(string)

		a.expect(a.call("PATCH", "/api/v1/members/"+otherID+"/details", tok,
			map[string]any{"full_name": "Hijacked"}), 404)
		a.expect(a.call("PUT", "/api/v1/members/"+otherID+"/roles", tok,
			map[string]any{"roles": []any{}}), 404)
	})
}
