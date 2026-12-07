package server_test

import (
	"strings"
	"testing"
	"time"
)

func assignmentID(r resp, facilityID string, active bool) string {
	for _, a := range r.Body["assignments"].([]any) {
		m := a.(map[string]any)
		if m["facility_id"] == facilityID && (m["ended_at"] == nil) == active {
			return m["id"].(string)
		}
	}
	return ""
}

func facilityIDs(r resp) []string {
	var out []string
	for _, it := range items(r) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func TestFieldAgentsAssignmentsDriveSiteAccess(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, site2 := coop(a, "COOP-A", "admin-a@kawaa.test")

	agent := a.expect(a.call("POST", "/api/v1/agents", adminTok, map[string]any{
		"user":         map[string]any{"phone": "0788200300", "full_name": "Eric Agent", "password": "agent-pass-1"},
		"facility_ids": []string{site1}, "employment_type": "commissioned", "payout_method": "mtn_momo", "payout_account": "0788200300",
	}), 201)
	agentID := str(agent, "id")
	if str(agent, "agent_code") != "A0001" || str(agent, "phone") != "+250788200300" || len(agent.Body["assignments"].([]any)) != 1 {
		t.Fatalf("unexpected agent: %s", agent.Raw)
	}

	// The assignment gives the agent the field_agent role at Site 1 only.
	agentTok := a.token("0788200300", "agent-pass-1")
	if ids := facilityIDs(a.expect(a.call("GET", "/api/v1/facilities", agentTok, nil), 200)); len(ids) != 1 || ids[0] != site1 {
		t.Fatalf("agent should see only Site 1: %v", ids)
	}
	a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"full_name": "Farmer One", "home_facility_id": site1}), 201)
	a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"full_name": "Farmer Two", "home_facility_id": site2}), 403)

	// Moving the agent: assign Site 2, end Site 1.
	moved := a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/assignments", adminTok, map[string]any{"facility_id": site2}), 200)
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/assignments", adminTok, map[string]any{"facility_id": site2}), 409)
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/assignments/"+assignmentID(moved, site1, true)+"/end", adminTok, nil), 200)
	if ids := facilityIDs(a.expect(a.call("GET", "/api/v1/facilities", agentTok, nil), 200)); len(ids) != 1 || ids[0] != site2 {
		t.Fatalf("agent should now see only Site 2: %v", ids)
	}
	a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"full_name": "Farmer Three", "home_facility_id": site1}), 403)
	a.expect(a.call("POST", "/api/v1/farmers", agentTok, map[string]any{"full_name": "Farmer Four", "home_facility_id": site2}), 201)

	// History is kept on the detail view.
	detail := a.expect(a.call("GET", "/api/v1/agents/"+agentID, adminTok, nil), 200)
	if len(detail.Body["assignments"].([]any)) != 2 || assignmentID(detail, site1, false) == "" {
		t.Fatalf("detail should keep the ended Site 1 assignment: %s", detail.Raw)
	}

	// An existing member can become an agent; only once.
	mgr := a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "mgr@kawaa.test", "full_name": "Site Manager", "password": "manager-pass-1",
		"roles": []any{map[string]any{"role_code": "collection_site_manager", "facility_id": site1}},
	}), 201)
	a.expect(a.call("POST", "/api/v1/agents", adminTok, map[string]any{"member_id": str(mgr, "id"), "facility_ids": []string{site1}}), 201)
	a.expect(a.call("POST", "/api/v1/agents", adminTok, map[string]any{"member_id": str(mgr, "id"), "facility_ids": []string{site1}}), 409)
	a.expect(a.call("POST", "/api/v1/agents", adminTok, map[string]any{"facility_ids": []string{site1}}), 422)

	// A Site 1 manager sees only agents currently at Site 1, and cannot manage agents.
	mgrTok := a.token("mgr@kawaa.test", "manager-pass-1")
	list := items(a.expect(a.call("GET", "/api/v1/agents", mgrTok, nil), 200))
	if len(list) != 1 || list[0].(map[string]any)["agent_code"] != "A0002" {
		t.Fatalf("manager should see only the Site 1 agent: %v", list)
	}
	a.expect(a.call("GET", "/api/v1/agents/"+agentID, mgrTok, nil), 404)
	a.expect(a.call("PATCH", "/api/v1/agents/"+agentID, mgrTok, map[string]any{"notes": "x"}), 403)

	// Deactivating ends all assignments and removes site access.
	inactive := a.expect(a.call("PATCH", "/api/v1/agents/"+agentID, adminTok, map[string]any{"status": "inactive"}), 200)
	if assignmentID(inactive, site2, true) != "" {
		t.Fatalf("all assignments should be ended: %s", inactive.Raw)
	}
	a.expect(a.call("GET", "/api/v1/facilities", agentTok, nil), 403)
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/assignments", adminTok, map[string]any{"facility_id": site1}), 409)
}

func TestTransporters(t *testing.T) {
	a := newAPI(t, time.Minute)
	adminTok, site1, site2 := coop(a, "COOP-A", "admin-a@kawaa.test")

	moto := a.expect(a.call("POST", "/api/v1/transporters", adminTok, map[string]any{
		"name": "Innocent Moto", "phone": "0788400500", "national_id": "1199580012349999",
		"vehicle_type": "motorcycle", "plate_number": "rad 123 a", "facility_ids": []string{site1},
	}), 201)
	motoID := str(moto, "id")
	if str(moto, "transporter_code") != "T0001" || str(moto, "plate_number") != "RAD123A" ||
		str(moto, "national_id_masked") != "****9999" || moto.Body["has_login"] != false {
		t.Fatalf("unexpected transporter: %s", moto.Raw)
	}
	if strings.Contains(moto.Raw, "1199580012349999") {
		t.Fatal("national ID must be masked")
	}
	a.expect(a.call("POST", "/api/v1/transporters", adminTok, map[string]any{
		"name": "Copy", "national_id": "1199580012349999", "facility_ids": []string{site1}}), 409)
	a.expect(a.call("POST", "/api/v1/transporters", adminTok, map[string]any{
		"name": "Bad plate", "plate_number": "R@D", "facility_ids": []string{site1}}), 422)

	// A company with a login at Site 2: the login gets the transporter role there.
	truck := a.expect(a.call("POST", "/api/v1/transporters", adminTok, map[string]any{
		"kind": "company", "name": "Kivu Trucks Ltd", "contact_person": "Alice", "phone": "0788600700",
		"vehicle_type": "truck", "facility_ids": []string{site2},
		"login": map[string]any{"password": "truck-pass-1"},
	}), 201)
	if truck.Body["has_login"] != true {
		t.Fatalf("expected a login: %s", truck.Raw)
	}
	truckTok := a.token("0788600700", "truck-pass-1")
	me := a.expect(a.call("GET", "/api/v1/me", truckTok, nil), 200)
	if !strings.Contains(me.Raw, `"code":"transport.pickup"`) || !strings.Contains(me.Raw, site2) {
		t.Fatalf("transporter login should have transport.pickup at Site 2: %s", me.Raw)
	}

	// Field agents at Site 1 see Site 1 transporters only.
	a.expect(a.call("POST", "/api/v1/agents", adminTok, map[string]any{
		"user": map[string]any{"phone": "0788200301", "full_name": "Agent", "password": "agent-pass-1"}, "facility_ids": []string{site1},
	}), 201)
	agentTok := a.token("0788200301", "agent-pass-1")
	if list := items(a.expect(a.call("GET", "/api/v1/transporters", agentTok, nil), 200)); len(list) != 1 || list[0].(map[string]any)["id"] != motoID {
		t.Fatalf("agent should see only the Site 1 transporter: %v", list)
	}
	a.expect(a.call("GET", "/api/v1/transporters/"+str(truck, "id"), agentTok, nil), 404)
	// An agent registers transporters at their own site (TestAgentRegistersTransporter
	// covers it in full), and only there.
	a.expect(a.call("POST", "/api/v1/transporters", agentTok, map[string]any{"name": "Agent's moto", "facility_ids": []string{site1}}), 201)
	a.expect(a.call("POST", "/api/v1/transporters", agentTok, map[string]any{"name": "X", "facility_ids": []string{site2}}), 403)

	// Search by code, phone or name.
	for _, q := range []string{"t0001", "0788400500", "innocent"} {
		if list := items(a.expect(a.call("GET", "/api/v1/transporters?search="+q, adminTok, nil), 200)); len(list) != 1 {
			t.Fatalf("search %q should find 1, found %d", q, len(list))
		}
	}

	// Filters are applied by the server: by login, and by vehicle.
	withLogin := items(a.expect(a.call("GET", "/api/v1/transporters?has_login=true", adminTok, nil), 200))
	foundTruck := false
	for _, it := range withLogin {
		m := it.(map[string]any)
		if m["has_login"] != true {
			t.Fatalf("has_login=true returned one without a login: %v", m)
		}
		foundTruck = foundTruck || m["id"] == str(truck, "id")
	}
	if !foundTruck {
		t.Fatalf("has_login=true should include the company with a login")
	}
	for _, it := range items(a.expect(a.call("GET", "/api/v1/transporters?has_login=false", adminTok, nil), 200)) {
		if it.(map[string]any)["has_login"] != false {
			t.Fatalf("has_login=false returned one with a login: %v", it)
		}
	}
	truckKind := str(truck, "vehicle_type")
	for _, it := range items(a.expect(a.call("GET", "/api/v1/transporters?vehicle_type="+truckKind, adminTok, nil), 200)) {
		if it.(map[string]any)["vehicle_type"] != truckKind {
			t.Fatalf("vehicle_type filter returned another vehicle: %v", it)
		}
	}
	a.expect(a.call("GET", "/api/v1/transporters?vehicle_type=boat", adminTok, nil), 400)
	a.expect(a.call("GET", "/api/v1/transporters?has_login=maybe", adminTok, nil), 400)

	// Deactivating the company removes its login's site role.
	a.expect(a.call("PATCH", "/api/v1/transporters/"+str(truck, "id"), adminTok, map[string]any{"status": "inactive"}), 200)
	me = a.expect(a.call("GET", "/api/v1/me", truckTok, nil), 200)
	if strings.Contains(me.Raw, "transport.pickup") {
		t.Fatalf("inactive transporter should lose transport.pickup: %s", me.Raw)
	}

	// Another cooperative sees nothing.
	otherTok, _, _ := coop(a, "COOP-B", "admin-b@kawaa.test")
	a.expect(a.call("GET", "/api/v1/transporters/"+motoID, otherTok, nil), 404)
}
