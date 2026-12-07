package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func dispatchTx(kind, id string, at time.Time, payload map[string]any) map[string]any {
	return map[string]any{"client_transaction_id": id, "type": kind, "device_recorded_at": at.UTC().Format(time.RFC3339Nano), "payload": payload}
}

func pushAs(a *api, tok, deviceID string, txs ...map[string]any) []map[string]any {
	a.t.Helper()
	r := a.expect(a.call("POST", "/api/v1/sync/push", tok, map[string]any{"device_id": deviceID, "transactions": txs}), 200)
	var out []map[string]any
	for _, x := range r.Body["results"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// Collection site → transporter → washing station, weighed again on arrival.
func TestDispatchesToWashingStation(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	buyAtSite(a, f, "5000")
	now := time.Now()

	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	station2 := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS2", "name": "Station Two", "type": "washing_station"}), 201), "id")
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788900100", "full_name": "Station Staff", "password": "station-pass-1",
		"roles": []any{map[string]any{"role_code": "washing_station_staff", "facility_id": station}},
	}), 201)
	staffTok := a.token("0788900100", "station-pass-1")
	staffDevice := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staffTok, map[string]any{"device_id": staffDevice, "platform": "android"}), 200)
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "phone": "0788700900", "vehicle_type": "truck", "facility_ids": []string{f.site1},
	}), 201), "id")

	// Site-to-station rate: 10 RWF/kg, paid by the cooperative.
	propose := func(entry map[string]any) resp {
		return a.call("POST", "/api/v1/sessions/"+f.session+"/transport-rates", f.adminTok, map[string]any{"entries": []any{entry}})
	}
	base := func() map[string]any {
		return map[string]any{"facility_id": f.site1, "leg": "site_to_station", "destination_facility_id": station,
			"coffee_form": "cherry", "model": "per_kg", "rate": "10", "payer": "cooperative"}
	}
	bad := []func(map[string]any){
		func(e map[string]any) { e["payer"] = "farmer" },
		func(e map[string]any) { delete(e, "destination_facility_id") },
		func(e map[string]any) { e["destination_facility_id"] = f.site2 },
		func(e map[string]any) { e["zone"] = "far hills" },
	}
	for i, change := range bad {
		e := base()
		change(e)
		if r := a.expect(propose(e), 422); str(r, "code") != "validation_failed" {
			t.Fatalf("bad rate %d should be refused: %s", i, r.Raw)
		}
	}
	a.expect(a.call("POST", "/api/v1/transport-rates/approve", f.finTok, map[string]any{"ids": idsOf(a.expect(propose(base()), 201))}), 200)

	// The agent sends 640 kg in 10 sacks.
	loadID := uuid.NewString()
	load := dispatchTx("dispatch", loadID, time.Now(), map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station,
		"transporter_id": truck, "slip_number": "S1-D001-T0001", "sacks": 10, "dispatched_kg": "640"})
	res := f.push(a, load)
	if d := record(res[0]); res[0]["status"] != "accepted" || d["status"] != "in_transit" || d["dispatched_kg"] != "640.000" || d["vehicle_type"] != "truck" {
		t.Fatalf("dispatch should be accepted: %v", res[0])
	}
	if again := f.push(a, load); again[0]["status"] != "duplicate" {
		t.Fatalf("a retried dispatch must be idempotent: %v", again[0])
	}
	res = f.push(a,
		dispatchTx("dispatch", uuid.NewString(), now, map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": f.site2,
			"transporter_id": truck, "slip_number": "S1-D001-T0002", "dispatched_kg": "100"}),
		dispatchTx("dispatch", uuid.NewString(), now, map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station,
			"transporter_id": truck, "slip_number": "S1-D001-T0001", "dispatched_kg": "100"}),
		dispatchTx("dispatch", uuid.NewString(), now, map[string]any{"session_id": f.session, "from_facility_id": f.site2, "to_facility_id": station,
			"transporter_id": truck, "slip_number": "S2-D001-T0001", "dispatched_kg": "100"}),
	)
	for i, want := range []string{"not_a_washing_station", "slip_number_taken", "not_assigned_to_site"} {
		if res[i]["status"] != "rejected" || res[i]["code"] != want {
			t.Fatalf("dispatch %d: want rejected %s, got %v", i, want, res[i])
		}
	}

	// The station's phone gets the load without its weight (blind weighing); the site's phone gets the weight.
	staffSnap, _, _, _ := pullAll(a, staffTok, staffDevice, "", 1000)
	if len(staffSnap["dispatches"]) != 1 || staffSnap["dispatches"][0]["dispatched_kg"] != nil || staffSnap["dispatches"][0]["from_facility_name"] != "Site 1" ||
		staffSnap["dispatches"][0]["transporter_phone"] != "+250788700900" {
		t.Fatalf("the station should see the load without its weight: %v", staffSnap["dispatches"])
	}
	agentSnap, _, _, _ := pullAll(a, f.agentTok, f.deviceID, "", 1000)
	if len(agentSnap["dispatches"]) != 1 || agentSnap["dispatches"][0]["dispatched_kg"] != "640.000" {
		t.Fatalf("the site should see its load with the weight: %v", agentSnap["dispatches"])
	}
	stations := 0
	for _, fac := range agentSnap["facilities"] {
		if fac["type"] == "washing_station" {
			stations++
		}
	}
	if stations != 2 {
		t.Fatalf("the agent needs the washing stations to choose a destination: %v", agentSnap["facilities"])
	}
	if d := a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, staffTok, nil), 200); d.Body["dispatched_kg"] != nil {
		t.Fatalf("the station must not see the dispatched weight before weighing: %s", d.Raw)
	}

	// Only the station receives.
	receipt := func(id, dispatch, kg string) map[string]any {
		return dispatchTx("dispatch_receipt", id, now.Add(2*time.Hour), map[string]any{"dispatch_id": dispatch, "received_kg": kg})
	}
	if r := f.push(a, receipt(uuid.NewString(), loadID, "640")); r[0]["code"] != "not_assigned_to_station" {
		t.Fatalf("the agent cannot receive at the station: %v", r[0])
	}

	// 620 kg arrive: 20 kg (3.13%) lost, above the 1% tolerance.
	receiptID := uuid.NewString()
	res = pushAs(a, staffTok, staffDevice, receipt(receiptID, loadID, "620"))
	d := record(res[0])
	if res[0]["status"] != "accepted" || d["status"] != "received" || d["received_kg"] != "620.000" ||
		d["fee_amount"] != "6200.00" || d["fee_problem"] != nil {
		t.Fatalf("expected a receipt with a 6,200 fee on the station weight: %v", res[0])
	}
	// The person who only weighs is not told what was sent, not even in the
	// answer to their own receipt, by any route.
	noDifference := func(how string, row map[string]any) {
		a.t.Helper()
		for _, key := range []string{"dispatched_kg", "variance_kg", "variance_percent", "variance_status"} {
			if row[key] != nil {
				t.Fatalf("%s must not show %s without dispatch.view_difference: %v", how, key, row)
			}
		}
	}
	noDifference("the receipt", d)
	noDifference("reading the load", a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, staffTok, nil), 200).Body)
	snap, staffCursor, _, _ := pullAll(a, staffTok, staffDevice, "", 1000)
	noDifference("the phone's download", snap["dispatches"][0])
	if n := len(items(a.expect(a.call("GET", "/api/v1/dispatches?variance_status=flagged", staffTok, nil), 200))); n != 0 {
		t.Fatalf("filtering by the difference would give it away, got %d", n)
	}
	// The sending side sees all of it: it is their own weight.
	if full := a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, f.agentTok, nil), 200); str(full, "variance_kg") != "20.000" ||
		str(full, "variance_status") != "flagged" || str(full, "dispatched_kg") != "640.000" {
		t.Fatalf("the site should see the difference: %s", full.Raw)
	}
	// Given the extra role as well, the same receptionist sees it, and the phone
	// is told to download again although no load has changed.
	var staffMember string
	for _, m := range items(a.expect(a.call("GET", "/api/v1/members", f.adminTok, nil), 200)) {
		if m := m.(map[string]any); m["full_name"] == "Station Staff" {
			staffMember = m["id"].(string)
		}
	}
	a.expect(a.call("PUT", "/api/v1/members/"+staffMember+"/roles", f.adminTok, map[string]any{"roles": []any{
		map[string]any{"role_code": "washing_station_staff", "facility_id": station},
		map[string]any{"role_code": "weight_difference_viewer", "facility_id": station},
	}}), 200)
	staffTok = a.token("0788900100", "station-pass-1")
	snap, _, reset, _ := pullAll(a, staffTok, staffDevice, staffCursor, 1000)
	if !reset || len(snap["dispatches"]) != 1 || snap["dispatches"][0]["variance_kg"] != "20.000" ||
		snap["dispatches"][0]["dispatched_kg"] != "640.000" {
		t.Fatalf("with the permission the phone should download the difference: reset=%v %v", reset, snap["dispatches"])
	}
	if seen := a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, staffTok, nil), 200); str(seen, "variance_status") != "flagged" {
		t.Fatalf("with the permission the receptionist sees the difference: %s", seen.Raw)
	}
	if r := pushAs(a, staffTok, staffDevice, receipt(receiptID, loadID, "620")); r[0]["status"] != "duplicate" {
		t.Fatalf("a retried receipt must be idempotent: %v", r[0])
	}
	if r := pushAs(a, staffTok, staffDevice, receipt(uuid.NewString(), loadID, "600")); r[0]["code"] != "already_received" {
		t.Fatalf("a load is received once: %v", r[0])
	}
	if r := pushAs(a, staffTok, staffDevice, receipt(uuid.NewString(), uuid.NewString(), "600")); r[0]["code"] != "dispatch_not_found" {
		t.Fatalf("expected dispatch_not_found: %v", r[0])
	}

	// A manager decides the flagged difference. Station staff may weigh a load
	// but not settle it; the station's own manager can, without having to call
	// a cooperative administrator who was not there when the lorry arrived.
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788900300", "full_name": "Station Manager", "password": "station-pass-3",
		"roles": []any{map[string]any{"role_code": "washing_station_manager", "facility_id": station}},
	}), 201)
	managerTok := a.token("0788900300", "station-pass-3")

	decide := map[string]any{"decision": "normal_loss", "reason": "cherries lost water on a hot day"}
	a.expect(a.call("POST", "/api/v1/dispatches/"+loadID+"/variance-decision", staffTok, decide), 403)
	if r := a.expect(a.call("POST", "/api/v1/dispatches/"+loadID+"/variance-decision", managerTok, decide), 200); str(r, "variance_status") != "normal_loss" {
		t.Fatalf("the station manager should settle the difference: %s", r.Raw)
	}
	a.expect(a.call("POST", "/api/v1/dispatches/"+loadID+"/variance-decision", f.adminTok, decide), 409)

	// The manager's collection.verify is scoped to their station, so it gives
	// them nothing at the cooperative's collection sites: the list is filtered
	// to the sites they may read, so no delivery of site 1 reaches them.
	if n := len(items(a.expect(a.call("GET", "/api/v1/deliveries?session_id="+f.session+"&facility_id="+f.site1, managerTok, nil), 200))); n != 0 {
		t.Fatalf("the station manager must not see collection-site deliveries, got %d", n)
	}

	// A load to a station without an approved rate: received, no fee, and the reason is kept.
	noRateID := uuid.NewString()
	f.push(a, dispatchTx("dispatch", noRateID, now, map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station2,
		"transporter_id": truck, "slip_number": "S1-D001-T0003", "dispatched_kg": "500"}))
	r := a.expect(a.call("GET", "/api/v1/dispatches?to_facility_id="+station2+"&status=in_transit", f.adminTok, nil), 200)
	if len(items(r)) != 1 {
		t.Fatalf("the admin should list the load in transit: %s", r.Raw)
	}
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788900200", "full_name": "Station Two Staff", "password": "station-pass-2",
		"roles": []any{map[string]any{"role_code": "washing_station_staff", "facility_id": station2}},
	}), 201)
	staff2Tok := a.token("0788900200", "station-pass-2")
	staff2Device := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staff2Tok, map[string]any{"device_id": staff2Device, "platform": "android"}), 200)
	res = pushAs(a, staff2Tok, staff2Device, receipt(uuid.NewString(), noRateID, "497"))
	if d := record(res[0]); res[0]["status"] != "accepted" || d["variance_status"] != nil || d["fee_amount"] != nil || d["fee_problem"] != "no_approved_rate" {
		t.Fatalf("expected a receipt within tolerance without a fee: %v", res[0])
	}
	// What the site's agent owes the truck: the fee on the load the station has
	// priced. The load with no rate is reported apart, not counted as free.
	owed := a.expect(a.call("GET", "/api/v1/transporters/"+truck+"/fees?facility_id="+f.site1, f.agentTok, nil), 200)
	if str(owed, "fee_total") != "6200.00" || str(owed, "cooperative_share") != "6200.00" || str(owed, "farmer_share") != "0.00" ||
		str(owed, "delivered_kg") != "620.000" || owed.Body["trips"] != float64(1) || owed.Body["trips_without_rate"] != float64(1) {
		t.Fatalf("a load's fee should be owed to the transporter: %s", owed.Raw)
	}
	a.expect(a.call("POST", "/api/v1/transporters/"+truck+"/payments", f.agentTok, map[string]any{
		"facility_id": f.site1, "cash_source": "agent_own", "amount": "6200"}), 201)
	if after := a.expect(a.call("GET", "/api/v1/transporters/"+truck+"/fees?facility_id="+f.site1, f.agentTok, nil), 200); str(after, "balance") != "0.00" {
		t.Fatalf("paying the load fee should clear the balance: %s", after.Raw)
	}

	// The station's kilos account for the cooperative's cash at the sending
	// site's price. These loads were weighed only as totals: no grade, so no
	// price, and nothing is claimed about the money.
	account := a.expect(a.call("GET", "/api/v1/me/agent-cash?session_id="+f.session, f.agentTok, nil), 200)
	if account.Body["station_value"] != nil || account.Body["float_unexplained"] != nil ||
		str(account, "station_kg") != "1117.000" || str(account, "station_unpriced_kg") != "1117.000" {
		t.Fatalf("total-only loads have no price: %s", account.Raw)
	}

	// Station Two's staff cannot see Station One's load.
	a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, staff2Tok, nil), 404)

	// Nor can Station One's manager reach Station Two's, for the same reason.
	a.expect(a.call("GET", "/api/v1/dispatches/"+noRateID, managerTok, nil), 404)
	if n := len(items(a.expect(a.call("GET", "/api/v1/dispatches", managerTok, nil), 200))); n != 1 {
		t.Fatalf("the station manager should see only their own station's load, got %d", n)
	}
}
