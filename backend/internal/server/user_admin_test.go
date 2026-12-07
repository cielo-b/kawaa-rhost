package server_test

import (
	"testing"
	"time"
)

// The cooperative administrator sets up and looks after the cooperative's people: it adds users, gives
// them roles (the Director's included) and disables them. It can disable and change everybody except a
// Director, and can never change its own roles, so it cannot make itself a Director.
func TestCooperativeAdministratorManagesUsers(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")
	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "ukuri", "name": "UKURI", "type": "cooperative",
		"admin": map[string]any{"email": "director@ukuri.test", "full_name": "Director", "password": "director-pass-123"},
	}), 201)
	director := a.token("director@ukuri.test", "director-pass-123")

	add := func(tok, email, role string) resp {
		return a.call("POST", "/api/v1/members", tok, map[string]any{
			"full_name": "Person " + email, "email": email, "password": "person-pass-123",
			"roles": []any{map[string]any{"role_code": role}},
		})
	}
	a.expect(add(director, "grace@ukuri.test", "cooperative_admin"), 201)
	grace := a.token("grace@ukuri.test", "person-pass-123")
	members := func(tok string) map[string]string { // name -> id
		out := map[string]string{}
		for _, m := range items(a.expect(a.call("GET", "/api/v1/members", tok, nil), 200)) {
			row := m.(map[string]any)
			out[row["full_name"].(string)] = row["id"].(string)
		}
		return out
	}
	status := func(tok, id, to string) resp {
		return a.call("PATCH", "/api/v1/members/"+id, tok, map[string]any{"status": to, "reason": "test"})
	}
	roles := func(tok, id string, codes ...string) resp {
		rs := []any{}
		for _, c := range codes {
			rs = append(rs, map[string]any{"role_code": c})
		}
		return a.call("PUT", "/api/v1/members/"+id+"/roles", tok, map[string]any{"roles": rs})
	}

	// The role is offered in the pickers, and the Director can give it from the Users screen.
	listed := false
	for _, r := range items(a.expect(a.call("GET", "/api/v1/roles", director, nil), 200)) {
		if m := r.(map[string]any); m["code"] == "cooperative_admin" && m["assignable"] == true {
			listed = true
		}
	}
	if !listed {
		t.Fatal("the cooperative administrator role must be assignable by hand")
	}
	a.expect(roles(director, members(director)["Person grace@ukuri.test"], "cooperative_admin"), 200)

	// The administrator creates staff with roles it does not hold itself.
	accountant := a.expect(add(grace, "acc@ukuri.test", "finance_officer"), 201)
	a.expect(add(grace, "store@ukuri.test", "warehouse_manager"), 201)
	a.expect(add(grace, "peer@ukuri.test", "cooperative_admin"), 201) // another administrator is fine
	accID := str(accountant, "id")

	// It may give the Director role too: to a new user, and by promotion.
	a.expect(add(grace, "boss@ukuri.test", "organization_admin"), 201)
	bossTok := a.token("boss@ukuri.test", "person-pass-123")
	a.expect(a.call("GET", "/api/v1/members", bossTok, nil), 200)
	if r := a.call("GET", "/api/v1/expense-settings", bossTok, nil); r.Code != 200 {
		t.Fatalf("somebody made a Director by the administrator has a Director's access: %v", r)
	}
	a.expect(roles(grace, accID, "finance_officer", "organization_admin"), 200)
	a.expect(roles(grace, accID, "finance_officer"), 200) // and may take it away again: the administrator may change a Director

	// It gives and changes roles, and disables and re-enables users.
	a.expect(roles(grace, accID, "finance_officer", "finance_manager"), 200)
	accTok := a.token("acc@ukuri.test", "person-pass-123")
	a.expect(a.call("GET", "/api/v1/farmers", accTok, nil), 200)
	if r := status(grace, accID, "suspended"); r.Code != 200 || r.Body["status"] != "suspended" {
		t.Fatalf("an administrator disables a user: %v", r)
	}
	a.expect(a.call("GET", "/api/v1/farmers", accTok, nil), 403) // at once
	a.expect(status(grace, accID, "active"), 200)
	a.expect(a.call("GET", "/api/v1/farmers", accTok, nil), 200)
	a.expect(a.call("PATCH", "/api/v1/members/"+accID+"/details", grace, map[string]any{"full_name": "Accountant Renamed"}), 200)

	// The administrator may change a Director too, as it may already give anybody the Director role.
	all := members(director)
	directorID := all["Director"]
	a.expect(a.call("PATCH", "/api/v1/members/"+directorID+"/details", grace, map[string]any{"full_name": "Director Renamed"}), 200)
	a.expect(status(grace, directorID, "suspended"), 200)
	a.expect(status(grace, directorID, "active"), 200)
	a.expect(add(director, "deputy@ukuri.test", "organization_admin"), 201)
	deputyID := members(director)["Person deputy@ukuri.test"]
	a.expect(status(grace, deputyID, "suspended"), 200)
	a.expect(status(grace, deputyID, "active"), 200)

	// Nobody changes themselves, and the Director's rights are unchanged.
	graceID := members(director)["Person grace@ukuri.test"]
	a.expect(status(grace, graceID, "suspended"), 422)
	a.expect(roles(grace, graceID, "cooperative_admin", "organization_admin"), 422) // it cannot make itself a Director
	a.expect(status(director, graceID, "suspended"), 200)                           // a Director may disable the administrator
	a.expect(a.call("GET", "/api/v1/members", grace, nil), 403)
	a.expect(status(director, graceID, "active"), 200)
	a.expect(roles(director, accID, "finance_officer", "organization_admin"), 200)

	// The administrator still cannot define roles, and an ordinary member cannot manage anybody.
	a.expect(a.call("POST", "/api/v1/roles", grace, map[string]any{"code": "mine", "name": "Mine", "permissions": []string{"member.read"}}), 403)
	storeID := members(director)["Person store@ukuri.test"]
	storeTok := a.token("store@ukuri.test", "person-pass-123")
	a.expect(status(storeTok, accID, "suspended"), 403)
	a.expect(add(storeTok, "x@ukuri.test", "auditor"), 403)
	_ = storeID

	// Every change is on the audit log, with who made it.
	logs := items(a.expect(a.call("GET", "/api/v1/audit-logs?action=member.status", director, nil), 200))
	if len(logs) < 2 {
		t.Fatalf("suspending and reinstating are audited: %v", logs)
	}
}
