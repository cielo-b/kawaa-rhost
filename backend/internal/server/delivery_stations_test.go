package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// An agent who is given delivery stations may send coffee to those only; one with none may send to any.
func TestAgentDeliveryStations(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	buyAtSite(a, f, "5000")

	facility := func(code, kind string) string {
		return str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": code, "name": code, "type": kind}), 201), "id")
	}
	one, two := facility("WS1", "washing_station"), facility("WS2", "washing_station")
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "phone": "0788700900", "vehicle_type": "truck", "facility_ids": []string{f.site1},
	}), 201), "id")
	agents := a.expect(a.call("GET", "/api/v1/agents", f.adminTok, nil), 200).Body["items"].([]any)
	if len(agents) != 1 {
		t.Fatalf("one agent is set up: %v", agents)
	}
	agent := agents[0].(map[string]any)
	if got, ok := agent["delivery_stations"].([]any); !ok || len(got) != 0 {
		t.Fatalf("an agent starts with no delivery station chosen: %v", agent)
	}
	path := "/api/v1/agents/" + agent["id"].(string) + "/delivery-stations"
	set := func(tok string, stations ...string) resp {
		return a.call("PUT", path, tok, map[string]any{"facility_ids": append([]string{}, stations...)})
	}
	slips := 0
	send := func(to string) map[string]any {
		slips++
		return f.push(a, dispatchTx("dispatch", uuid.NewString(), time.Now(), map[string]any{"session_id": f.session,
			"from_facility_id": f.site1, "to_facility_id": to, "transporter_id": truck,
			"slip_number": "S1-D001-T000" + string(rune('0'+slips)), "dispatched_kg": "100"}))[0]
	}
	chosen := func() []any {
		return a.expect(a.call("GET", "/api/v1/sync/pull?device_id="+f.deviceID, f.agentTok, nil), 200).Body["delivery_station_ids"].([]any)
	}

	if r := send(two); r["status"] != "accepted" {
		t.Fatalf("with none chosen, any station: %v", r)
	}
	a.expect(set(f.agentTok, one), 403)
	a.expect(set(f.adminTok, f.site1), 422)          // a collection site is not a station
	a.expect(set(f.adminTok, uuid.NewString()), 422) // no such site
	a.expect(a.call("PUT", path, f.adminTok, map[string]any{}), 422)
	got := a.expect(set(f.adminTok, one, one), 200).Body["delivery_stations"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["facility_id"] != one || got[0].(map[string]any)["facility_name"] != "WS1" {
		t.Fatalf("one station chosen, listed once: %v", got)
	}
	if ids := chosen(); len(ids) != 1 || ids[0] != one {
		t.Fatalf("the phone is told the agent's stations: %v", ids)
	}
	if r := send(two); r["status"] != "rejected" || r["code"] != "station_not_assigned" {
		t.Fatalf("a station that was not chosen is refused: %v", r)
	}
	if r := send(one); r["status"] != "accepted" {
		t.Fatalf("a chosen station is accepted: %v", r)
	}
	a.expect(set(f.adminTok, one, two), 200)
	if r := send(two); r["status"] != "accepted" {
		t.Fatalf("several stations may be chosen: %v", r)
	}
	a.expect(set(f.adminTok), 200)
	if ids := chosen(); len(ids) != 0 {
		t.Fatalf("cleared: %v", ids)
	}

	// Chosen when the agent is registered.
	made := a.expect(a.call("POST", "/api/v1/agents", f.adminTok, map[string]any{
		"user":         map[string]any{"full_name": "Second Agent", "phone": "0788900777", "password": "agent-pass-77"},
		"facility_ids": []string{f.site1}, "delivery_station_ids": []string{two},
	}), 201).Body
	if got := made["delivery_stations"].([]any); len(got) != 1 || got[0].(map[string]any)["facility_id"] != two {
		t.Fatalf("registered with a delivery station: %v", made)
	}
}
