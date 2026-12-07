package server_test

import (
	"testing"
	"time"
)

// An organization defining its own roles.
//
// The rule that makes this safe is the one that governs granting a role: you
// cannot put a permission in a role that you do not hold yourself, or minting
// a role would be a way around it.
func TestCustomRoles(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "kopakama", "name": "KOPAKAMA", "type": "cooperative",
		"admin": map[string]any{
			"email": "director@kopakama.test", "full_name": "Director", "password": "director-pass-123",
		},
	}), 201)
	tok := a.token("director@kopakama.test", "director-pass-123")

	var roleID string
	t.Run("a director defines a role and its permissions", func(t *testing.T) {
		res := a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{
			"code": "cherry_checker", "name": "Cherry Checker",
			"description": "Checks cherry quality on arrival",
			"permissions": []any{"collection.verify", "quality.inspect"},
		}), 201)
		roleID = str(res, "id")
		if res.Body["system"] != false {
			t.Fatalf("system = %v, want false for a role the organization defined", res.Body["system"])
		}
		if res.Body["assignable"] != true {
			t.Fatalf("assignable = %v, want true", res.Body["assignable"])
		}
		perms, _ := res.Body["permissions"].([]any)
		if len(perms) != 2 {
			t.Fatalf("permissions = %v", perms)
		}
	})

	t.Run("it appears in the list and can be granted to someone", func(t *testing.T) {
		var found bool
		for _, r := range items(a.expect(a.call("GET", "/api/v1/roles", tok, nil), 200)) {
			if r.(map[string]any)["code"] == "cherry_checker" {
				found = true
			}
		}
		if !found {
			t.Fatal("the new role should be listed")
		}

		member := a.expect(a.call("POST", "/api/v1/members", tok, map[string]any{
			"full_name": "Checker", "email": "checker@kopakama.test", "password": "checker-pass-1",
			"roles": []any{map[string]any{"role_code": "cherry_checker"}},
		}), 201)
		roles, _ := member.Body["roles"].([]any)
		if len(roles) != 1 || roles[0].(map[string]any)["name"] != "Cherry Checker" {
			t.Fatalf("roles = %v", roles)
		}

		// And the permissions really work.
		checkerTok := a.token("checker@kopakama.test", "checker-pass-1")
		me := a.expect(a.call("GET", "/api/v1/me", checkerTok, nil), 200)
		perms, _ := me.Body["permissions"].([]any)
		var codes []string
		for _, p := range perms {
			codes = append(codes, p.(map[string]any)["code"].(string))
		}
		if len(codes) != 2 {
			t.Fatalf("the member should hold exactly the role's permissions, got %v", codes)
		}
	})

	t.Run("permissions can be changed afterwards", func(t *testing.T) {
		res := a.expect(a.call("PATCH", "/api/v1/roles/"+roleID, tok, map[string]any{
			"name": "Cherry Inspector", "permissions": []any{"quality.inspect"},
		}), 200)
		if res.Body["name"] != "Cherry Inspector" {
			t.Fatalf("name = %v", res.Body["name"])
		}
		perms, _ := res.Body["permissions"].([]any)
		if len(perms) != 1 || perms[0] != "quality.inspect" {
			t.Fatalf("permissions = %v, want just quality.inspect", perms)
		}
	})

	t.Run("a code a platform role already uses is refused", func(t *testing.T) {
		// Otherwise it would shadow it: a lookup by code prefers the
		// organization's own role, so granting "director" would silently mean
		// this one instead of the platform's.
		res := a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{
			"code": "organization_admin", "name": "Mine", "permissions": []any{"facility.read"},
		}), 422)
		if res.Body["code"] != "role_code_reserved" {
			t.Fatalf("code = %v, want role_code_reserved", res.Body["code"])
		}
	})

	t.Run("the same code twice in one organization is refused", func(t *testing.T) {
		a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{
			"code": "cherry_checker", "name": "Again", "permissions": []any{"facility.read"},
		}), 422)
	})

	t.Run("a nonsense code or unknown permission is refused by field", func(t *testing.T) {
		res := a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{
			"code": "Not A Code", "name": "X", "permissions": []any{"facility.read"},
		}), 422)
		errs, _ := res.Body["errors"].([]any)
		if len(errs) == 0 || errs[0].(map[string]any)["field"] != "code" {
			t.Fatalf("expected a code field error, got %s", res.Raw)
		}
		a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{
			"code": "made_up", "name": "X", "permissions": []any{"not.a.permission"},
		}), 422)
	})

	t.Run("a platform role cannot be edited or deleted", func(t *testing.T) {
		systemID := ""
		for _, r := range items(a.expect(a.call("GET", "/api/v1/roles", tok, nil), 200)) {
			row := r.(map[string]any)
			if row["code"] == "warehouse_manager" {
				systemID = row["id"].(string)
			}
		}
		res := a.expect(a.call("PATCH", "/api/v1/roles/"+systemID, tok,
			map[string]any{"name": "Hijacked"}), 422)
		if res.Body["code"] != "role_not_editable" {
			t.Fatalf("code = %v, want role_not_editable", res.Body["code"])
		}
		a.expect(a.call("DELETE", "/api/v1/roles/"+systemID, tok, nil), 422)
	})

	t.Run("a role somebody holds cannot be deleted", func(t *testing.T) {
		res := a.expect(a.call("DELETE", "/api/v1/roles/"+roleID, tok, nil), 422)
		if res.Body["code"] != "role_in_use" {
			t.Fatalf("code = %v, want role_in_use", res.Body["code"])
		}
	})

	t.Run("nobody can mint a role out of permissions they do not hold", func(t *testing.T) {
		// Give someone role.manage and nothing else, then have them try to
		// build a role that can approve payments.
		a.expect(a.call("POST", "/api/v1/roles", tok, map[string]any{
			"code": "role_keeper", "name": "Role Keeper", "permissions": []any{"role.manage", "role.read"},
		}), 201)
		a.expect(a.call("POST", "/api/v1/members", tok, map[string]any{
			"full_name": "Keeper", "email": "keeper@kopakama.test", "password": "keeper-pass-1",
			"roles": []any{map[string]any{"role_code": "role_keeper"}},
		}), 201)
		keeperTok := a.token("keeper@kopakama.test", "keeper-pass-1")

		res := a.expect(a.call("POST", "/api/v1/roles", keeperTok, map[string]any{
			"code": "sneaky", "name": "Sneaky", "permissions": []any{"payment.approve"},
		}), 403)
		if res.Body["code"] != "privilege_escalation" {
			t.Fatalf("code = %v, want privilege_escalation", res.Body["code"])
		}
		// They can make one out of what they do hold.
		a.expect(a.call("POST", "/api/v1/roles", keeperTok, map[string]any{
			"code": "role_reader", "name": "Role Reader", "permissions": []any{"role.read"},
		}), 201)
	})

	t.Run("another organization cannot see or touch it", func(t *testing.T) {
		a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
			"code": "other", "name": "Other", "type": "cooperative",
			"admin": map[string]any{
				"email": "other@kawaa.test", "full_name": "Other", "password": "other-pass-123",
			},
		}), 201)
		otherTok := a.token("other@kawaa.test", "other-pass-123")
		for _, r := range items(a.expect(a.call("GET", "/api/v1/roles", otherTok, nil), 200)) {
			if r.(map[string]any)["code"] == "cherry_checker" {
				t.Fatal("another organization's role must not be listed")
			}
		}
		a.expect(a.call("PATCH", "/api/v1/roles/"+roleID, otherTok,
			map[string]any{"name": "Theirs"}), 404)
	})
}
