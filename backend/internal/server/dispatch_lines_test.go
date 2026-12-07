package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func gradeKg(pairs ...string) []any {
	out := []any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, map[string]any{"grade_id": pairs[i], "kg": pairs[i+1]})
	}
	return out
}

// linesByGrade indexes a load's lines by grade id.
func linesByGrade(load map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	list, _ := load["lines"].([]any)
	for _, v := range list {
		m := v.(map[string]any)
		out[m["grade_id"].(string)] = m
	}
	return out
}

// Loads sent as a total, weighed by grade at the station, and valued at the sending site's prices.
func TestDispatchesByGrade(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a) // site 1 pays 600 for A and 450 for B, now
	buyAtSite(a, f, "5000")
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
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

	send := func(id, slip string, extra map[string]any) map[string]any {
		payload := map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station,
			"transporter_id": truck, "slip_number": slip}
		for k, v := range extra {
			payload[k] = v
		}
		return dispatchTx("dispatch", id, time.Now(), payload)
	}
	receive := func(load string, extra map[string]any) map[string]any {
		payload := map[string]any{"dispatch_id": load}
		for k, v := range extra {
			payload[k] = v
		}
		return pushAs(a, staffTok, staffDevice, dispatchTx("dispatch_receipt", uuid.NewString(), time.Now(), payload))[0]
	}

	// 80 kg leave as one total.
	loadID := uuid.NewString()
	if r := f.push(a, send(loadID, "S1-D001-T0001", map[string]any{"dispatched_kg": "80"}))[0]; r["status"] != "accepted" ||
		len(linesByGrade(record(r))) != 0 {
		t.Fatalf("a load should be accepted with its total: %v", r)
	}

	// Wrong grades at the station are refused, and save nothing.
	for i, extra := range []map[string]any{
		{"lines": gradeKg(f.gradeA, "50", f.gradeA, "30")},
		{"lines": gradeKg(f.gradeA, "0")},
		{"lines": gradeKg(f.gradeA, "40", uuid.NewString(), "5")},
		{"lines": gradeKg(f.gradeA, "50"), "received_kg": "60"},
		{},
	} {
		if r := receive(loadID, extra); r["status"] != "rejected" || r["code"] != "validation_failed" {
			t.Fatalf("bad receipt %d should be refused: %v", i, r)
		}
	}

	// The station weighs 40 kg of A and 40 of B. It gets its own grades back,
	// and still not the sent weight.
	r := receive(loadID, map[string]any{"lines": gradeKg(f.gradeA, "40", f.gradeB, "40")})
	if d := record(r); r["status"] != "accepted" || d["received_kg"] != "80.000" || d["dispatched_kg"] != nil ||
		d["variance_status"] != nil || linesByGrade(d)[f.gradeA]["received_kg"] != "40.000" {
		t.Fatalf("a graded receipt should be accepted without the sent weight: %v", r)
	}
	full := a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, f.adminTok, nil), 200)
	if str(full, "variance_status") != "within_tolerance" || len(linesByGrade(full.Body)) != 2 {
		t.Fatalf("the totals agree: %s", full.Raw)
	}
	snap, _, _, _ := pullAll(a, f.agentTok, f.deviceID, "", 1000)
	if got := linesByGrade(snap["dispatches"][0]); got[f.gradeB]["received_kg"] != "40.000" {
		t.Fatalf("the site's phone should get the station's grades: %v", got)
	}

	// A grade weighing nothing is left out.
	second := uuid.NewString()
	f.push(a, send(second, "S1-D001-T0002", map[string]any{"dispatched_kg": "20"}))
	if r := receive(second, map[string]any{"lines": gradeKg(f.gradeA, "0", f.gradeB, "20")}); r["status"] != "accepted" ||
		len(linesByGrade(record(r))) != 1 {
		t.Fatalf("only the grades found are kept: %v", r)
	}

	// An older app at the station sends a total. Accepted, but those kilos have
	// no grade, so no price.
	old := uuid.NewString()
	f.push(a, send(old, "S1-D001-T0003", map[string]any{"dispatched_kg": "10"}))
	if r := receive(old, map[string]any{"received_kg": "10"}); r["status"] != "accepted" {
		t.Fatalf("a total-only receipt must still be accepted: %v", r)
	}

	account := func() resp {
		return a.expect(a.call("GET", "/api/v1/me/agent-cash?session_id="+f.session, f.agentTok, nil), 200)
	}
	// A 40 x 600 + B (40 + 20) x 450 = 51,000. 10 kg are unpriced.
	check := func(when string) {
		n := account()
		if str(n, "station_kg") != "110.000" || str(n, "station_unpriced_kg") != "10.000" ||
			str(n, "station_value") != "51000.00" || str(n, "float_unexplained") != "-51000.00" {
			t.Fatalf("%s: station kilos should be valued at the site's prices: %s", when, n.Raw)
		}
	}
	check("at first")
	if lines := account().Body["station_lines"].([]any); len(lines) != 3 {
		t.Fatalf("want a line each for A, B and no grade: %v", lines)
	}
	// A later price change does not alter loads that already left.
	proposed := a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/prices", f.adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeA, "price_per_kg": "900"},
	}}), 201)
	a.expect(a.call("POST", "/api/v1/prices/approve", f.finTok, map[string]any{"ids": idsOf(proposed)}), 200)
	check("after a price change")
}
