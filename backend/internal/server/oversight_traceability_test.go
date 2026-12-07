package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// The coffee is followed from the farmer to parchment, and a corrected weighing shows.
func TestRegulatorTraceability(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	farmer := str(a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Alice", "home_facility_id": f.site1}), 201), "id")
	a.expect(a.call("POST", "/api/v1/deliveries", f.adminTok, map[string]any{"session_id": f.session, "facility_id": f.site1,
		"farmer_id": farmer, "lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "1000"}}}), 201)
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	member := func(phone, role string) string {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "station-pass-1",
			"roles": []any{map[string]any{"role_code": role, "facility_id": station}},
		}), 201)
		return a.token(phone, "station-pass-1")
	}
	staff := member("0788940102", "washing_station_staff")
	manager := member("0788940101", "washing_station_manager")
	keeper := member("0788940100", "station_storekeeper")
	device := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staff, map[string]any{"device_id": device, "platform": "android"}), 200)
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "phone": "0788700933", "vehicle_type": "truck", "facility_ids": []string{f.site1},
	}), 201), "id")
	load := uuid.NewString()
	f.push(a, dispatchTx("dispatch", load, time.Now(), map[string]any{"session_id": f.session, "from_facility_id": f.site1,
		"to_facility_id": station, "transporter_id": truck, "slip_number": "S1-D001-T0001", "dispatched_kg": "800"}))
	pushAs(a, staff, device, dispatchTx("dispatch_receipt", uuid.NewString(), time.Now(), map[string]any{
		"dispatch_id": load, "lines": gradeKg(f.gradeA, "700")})) // 100 kg short
	a.expect(a.call("POST", "/api/v1/dispatches/"+load+"/receipt-correction", manager, map[string]any{
		"reason": "weighed again", "lines": gradeKg(f.gradeA, "720")}), 200)
	a.expect(a.call("POST", "/api/v1/stock/bagging", keeper, map[string]any{"id": uuid.NewString(), "facility_id": station,
		"lines": []any{map[string]any{"grade_id": f.gradeA, "kg": "100", "sacks": 2, "cherry_kg": "500"}}}), 201)

	reg := regulatorOver(a, coop, "purchases_stock")
	url := "/api/v1/oversight/cooperatives/" + coop + "/traceability"
	for _, q := range []string{"", "?season_id=" + f.session} {
		res := a.expect(a.call("GET", url+q, reg, nil), 200)
		flow := res.Body["flow"].(map[string]any)
		want := map[string]string{"bought_at_sites_kg": "1000.000", "sent_kg": "800.000", "received_kg": "720.000",
			"lost_kg": "80.000", "not_on_a_load_kg": "200.000"}
		if q == "" { // the season's dates are over, so today's bagging falls outside them
			want["cherry_processed_kg"], want["parchment_from_known_cherry_kg"], want["parchment_in_stock_kg"] = "500.000", "100.000", "100.000"
			y := res.Body["yields"].([]any)
			if len(y) != 1 || y[0].(map[string]any)["cherry_per_parchment_kg"] != "5.00" {
				t.Fatalf("yields = %v", y)
			}
		}
		for k, v := range want {
			if flow[k] != v {
				t.Fatalf("flow%s %s = %v, want %s", q, k, flow[k], v)
			}
		}
		ch := res.Body["changes"].(map[string]any)
		if ch["corrected_weighings"] != float64(1) || ch["corrected_kg"] != "20.000" || ch["load_losses"] != float64(1) {
			t.Fatalf("changes%s = %v", q, ch)
		}
		fix := res.Body["corrections"].([]any)[0].(map[string]any)
		if fix["reason"] != "weighed again" || fix["station"] != "Station One" {
			t.Fatalf("correction = %v", fix)
		}
		if loss := res.Body["losses"].([]any)[0].(map[string]any); loss["lost_kg"] != "80.000" {
			t.Fatalf("loss = %v", loss)
		}
	}
	a.expect(a.call("GET", url, f.adminTok, nil), 403)
	other := "/api/v1/oversight/cooperatives/" + uuid.NewString() + "/traceability"
	a.expect(a.call("GET", other, reg, nil), 404)
}
