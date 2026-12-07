package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A load reaches the station before the agent's phone has synced: the receptionist weighs it anyway, and the
// site's slip is attached to that load when it arrives, not counted as a second load.
func TestArrivalBeforeSlip(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	buyAtSite(a, f, "5000")
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788900100", "full_name": "Station Staff", "password": "station-pass-1",
		"roles": []any{map[string]any{"role_code": "washing_station_staff", "facility_id": station}},
	}), 201)
	staffTok := a.token("0788900100", "station-pass-1")
	staffDevice := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staffTok, map[string]any{"device_id": staffDevice, "platform": "android"}), 200)
	made := a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "phone": "0788700900", "vehicle_type": "truck", "facility_ids": []string{f.site1},
	}), 201)
	truck, code := str(made, "id"), str(made, "transporter_code")

	now := time.Now()
	arrive := func(id string, extra map[string]any) map[string]any {
		payload := map[string]any{"to_facility_id": station, "from_facility_id": f.site1, "transporter_phone": "0788 700 900",
			"lines": gradeKg(f.gradeA, "50", f.gradeB, "30")}
		for k, v := range extra {
			payload[k] = v
		}
		return pushAs(a, staffTok, staffDevice, dispatchTx("dispatch_arrival", id, now, payload))[0]
	}

	// Refused: nobody has this phone number; a site that does not exist.
	if r := arrive(uuid.NewString(), map[string]any{"transporter_phone": "0788111222"}); r["status"] != "rejected" || r["code"] != "transporter_not_found" {
		t.Fatalf("an unknown transporter should be refused: %v", r)
	}
	if r := arrive(uuid.NewString(), map[string]any{"from_facility_id": station}); r["status"] != "rejected" {
		t.Fatalf("a station is not a source: %v", r)
	}

	// Weighed with no slip.
	arrivalID := uuid.NewString()
	r := arrive(arrivalID, nil)
	if r["status"] != "accepted" {
		t.Fatalf("the arrival should be accepted: %v", r)
	}
	d := record(r)
	if d["status"] != "received" || d["received_kg"] != "80.000" || d["arrival_only"] != true || d["dispatched_kg"] != nil ||
		d["variance_status"] != nil || d["transporter_id"] != truck {
		t.Fatalf("an arrival is received, with no sent weight: %v", d)
	}
	if r := arrive(arrivalID, nil); r["status"] != "duplicate" {
		t.Fatalf("sending it again is a duplicate: %v", r)
	}
	// Not counted as sent, not shown as a sent weight to the site either.
	snap, _, _, _ := pullAll(a, f.agentTok, f.deviceID, "", 1000)
	if got := snap["dispatches"]; len(got) != 1 || got[0]["dispatched_kg"] != nil || got[0]["arrival_only"] != true {
		t.Fatalf("the site should see the arrival without a sent weight: %v", got)
	}

	// What the receptionist's phone downloads: its station, the sites (to say where a load came from), the load.
	got, _, _, _ := pullAll(a, staffTok, staffDevice, "", 1000)
	kinds := map[string]bool{}
	for _, fac := range got["facilities"] {
		kinds[fac["type"].(string)] = true
	}
	if !kinds["washing_station"] || !kinds["collection_site"] || len(got["dispatches"]) != 1 || len(got["grades"]) == 0 {
		t.Fatalf("the receptionist should download the station, the sites, the grades and the load: %v", got)
	}

	// The agent's phone syncs the slip: 85 kg left, 80 arrived.
	slipID := uuid.NewString()
	sent := dispatchTx("dispatch", slipID, now.Add(-2*time.Hour), map[string]any{"session_id": f.session, "from_facility_id": f.site1,
		"to_facility_id": station, "transporter_id": truck, "slip_number": "S1-D001-T0001", "dispatched_kg": "85"})
	res := f.push(a, sent)[0]
	if res["status"] != "accepted" {
		t.Fatalf("the slip should be accepted: %v", res)
	}
	d = record(res)
	if d["id"] != arrivalID || d["arrival_only"] != false || d["slip_number"] != "S1-D001-T0001" || d["dispatched_kg"] != "85.000" ||
		d["received_kg"] != "80.000" || d["variance_kg"] != "5.000" {
		t.Fatalf("the slip should attach to the arrival: %v", d)
	}
	if len(linesByGrade(d)) != 2 {
		t.Fatalf("the station's grades stay: %v", d)
	}
	if r := f.push(a, sent)[0]; r["status"] != "duplicate" || record(r)["id"] != arrivalID {
		t.Fatalf("the slip sent again is a duplicate of the same load: %v", r)
	}
	list := a.expect(a.call("GET", "/api/v1/dispatches", f.adminTok, nil), 200)
	if items, _ := list.Body["items"].([]any); len(items) != 1 {
		t.Fatalf("one load, not two: %s", list.Raw)
	}

	// A slip with nothing to attach to is an ordinary load in transit.
	other := f.push(a, dispatchTx("dispatch", uuid.NewString(), now, map[string]any{"session_id": f.session, "from_facility_id": f.site1,
		"to_facility_id": station, "transporter_id": truck, "slip_number": "S1-D001-T0002", "dispatched_kg": "40"}))[0]
	if record(other)["status"] != "in_transit" || record(other)["id"] == arrivalID {
		t.Fatalf("a later load is its own load: %v", other)
	}

	// By code, for a transporter with no phone number.
	if r := arrive(uuid.NewString(), map[string]any{"transporter_phone": "", "transporter_code": code, "lines": gradeKg(f.gradeA, "5")}); r["status"] != "accepted" ||
		record(r)["transporter_id"] != truck {
		t.Fatalf("the transporter's code should find them: %v", r)
	}
	if r := arrive(uuid.NewString(), map[string]any{"transporter_phone": "", "transporter_code": "T9999"}); r["code"] != "transporter_not_found" {
		t.Fatalf("an unknown code should be refused: %v", r)
	}

	// With the slip number from the paper's QR code the match is certain, whatever the time or the transporter.
	scanned := uuid.NewString()
	if r := arrive(scanned, map[string]any{"slip_number": "s1-d009-t0050", "lines": gradeKg(f.gradeA, "12")}); r["status"] != "accepted" ||
		record(r)["slip_number"] != "S1-D009-T0050" {
		t.Fatalf("an arrival keeps the slip number it was given: %v", r)
	}
	late := dispatchTx("dispatch", uuid.NewString(), now.Add(-30*24*time.Hour), map[string]any{"session_id": f.session, "from_facility_id": f.site1,
		"to_facility_id": station, "transporter_id": truck, "slip_number": "S1-D009-T0050", "dispatched_kg": "13"})
	if r := f.push(a, late)[0]; r["status"] != "accepted" || record(r)["id"] != scanned || record(r)["arrival_only"] != false || record(r)["variance_kg"] != "1.000" {
		t.Fatalf("the slip with the same number attaches: %v", r)
	}
	// The agent was online first: the load is on the server, so the scanned arrival simply weighs it, with the
	// difference and the fee worked out as for any receipt. Sent again, it is a duplicate.
	first := uuid.NewString()
	f.push(a, dispatchTx("dispatch", first, now.Add(-10*24*time.Hour), map[string]any{"session_id": f.session, "from_facility_id": f.site1,
		"to_facility_id": station, "transporter_id": truck, "slip_number": "S1-D001-T0077", "dispatched_kg": "20"}))
	scan := uuid.NewString()
	r1 := arrive(scan, map[string]any{"slip_number": "S1-D001-T0077", "lines": gradeKg(f.gradeA, "19")})
	if d := record(r1); r1["status"] != "accepted" || d["id"] != first || d["status"] != "received" || d["received_kg"] != "19.000" || d["arrival_only"] != false {
		t.Fatalf("an arrival for a load on the server weighs that load: %v", r1)
	}
	if r := arrive(scan, map[string]any{"slip_number": "S1-D001-T0077", "lines": gradeKg(f.gradeA, "19")}); r["status"] != "duplicate" {
		t.Fatalf("the same arrival again is a duplicate: %v", r)
	}
	// Weighed already (by somebody else): refused, not weighed twice.
	if r := arrive(uuid.NewString(), map[string]any{"slip_number": "S1-D001-T0077"}); r["code"] != "load_on_server" {
		t.Fatalf("a load already weighed is not weighed again: %v", r)
	}
}
