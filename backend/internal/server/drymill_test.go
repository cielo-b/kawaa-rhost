package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A cooperative registered with a dry mill has a storekeeper who receives parchment from a station
// and records the green coffee milled from it, by grade.
func TestDryMill(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	root := a.token("root@kawaa.test", "root-password-123")
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")

	roles := func() map[string]bool {
		out := map[string]bool{}
		for _, x := range items(a.expect(a.call("GET", "/api/v1/roles", f.adminTok, nil), 200)) {
			out[x.(map[string]any)["code"].(string)] = true
		}
		return out
	}
	if roles()["dry_mill_storekeeper"] {
		t.Fatal("no dry mill, no dry mill role")
	}
	before := items(a.expect(a.call("GET", "/api/v1/coffee-types", f.adminTok, nil), 200))
	plainGreen := str(a.expect(a.call("POST", "/api/v1/grades", f.adminTok, map[string]any{
		"coffee_type_id": before[0].(map[string]any)["id"], "coffee_form": "green", "code": "GR1", "name": "GR1"}), 201), "id")
	hasMill := func(on bool) {
		a.expect(a.call("PUT", "/api/v1/organizations/"+coop+"/details", root, map[string]any{
			"type": "cooperative", "name": "COOP-A", "level": "private", "timezone": "Africa/Kigali", "default_currency": "RWF", "has_dry_mill": on,
		}), 200)
	}
	hasMill(true)
	if !roles()["dry_mill_storekeeper"] {
		t.Fatal("a cooperative with a dry mill is offered its storekeeper")
	}

	mills := func() int {
		n := 0
		for _, x := range items(a.expect(a.call("GET", "/api/v1/facilities?limit=200", f.adminTok, nil), 200)) {
			if x.(map[string]any)["type"] == "dry_mill" {
				n++
			}
		}
		return n
	}
	hasMill(false)
	hasMill(true)
	if n := mills(); n != 1 {
		t.Fatalf("saying it has a dry mill gives it one site, once: %d", n)
	}

	site := func(code, kind string) string {
		return str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": code, "name": code, "type": kind}), 201), "id")
	}
	station, mill := site("WS1", "washing_station"), site("DM1", "dry_mill")
	member := func(phone, role, at string) string {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "station-pass-1",
			"roles": []any{map[string]any{"role_code": role, "facility_id": at}},
		}), 201)
		return a.token(phone, "station-pass-1")
	}
	// The role is held at a dry mill: for the whole organization, or at a station, it is refused.
	for i, at := range []any{nil, station} {
		role := map[string]any{"role_code": "dry_mill_storekeeper"}
		if at != nil {
			role["facility_id"] = at
		}
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": fmt.Sprintf("078895009%d", i), "full_name": "Wrong", "password": "station-pass-1", "roles": []any{role},
		}), 422)
	}
	keeper := member("0788950001", "dry_mill_storekeeper", mill)
	stationKeeper := member("0788950002", "station_storekeeper", station)
	approver := member("0788950003", "stock_approver", station)

	// With a dry mill, green coffee is sorted by screen only.
	types := items(a.expect(a.call("GET", "/api/v1/coffee-types", f.adminTok, nil), 200))
	a.expect(a.call("POST", "/api/v1/grades", f.adminTok, map[string]any{
		"coffee_type_id": types[0].(map[string]any)["id"], "coffee_form": "green", "code": "GR2", "name": "GR2"}), 422)
	screen := func(tok, code string, want int) resp {
		return a.expect(a.call("POST", "/api/v1/dry-mill/screens", tok, map[string]any{"code": code, "name": "Screen " + code}), want)
	}
	screen(stationKeeper, "15", 403)
	screen15 := str(screen(keeper, "15", 201), "id")
	screen(keeper, "15", 409)
	other := str(screen(keeper, "18", 201), "id")
	edit := func(tok string, body map[string]any, want int) resp {
		return a.expect(a.call("PATCH", "/api/v1/dry-mill/screens/"+other, tok, body), want)
	}
	edit(stationKeeper, map[string]any{"name": "Large"}, 403)
	edit(keeper, map[string]any{}, 422)
	edit(keeper, map[string]any{"name": " "}, 422)
	edit(keeper, map[string]any{"code": "15"}, 409)
	edit(keeper, map[string]any{"name": "screen 15"}, 409)
	if got := edit(keeper, map[string]any{"code": "18", "name": "Large"}, 200).Body; got["name"] != "Large" || got["status"] != "active" {
		t.Fatalf("renamed = %v", got)
	}
	if got := edit(keeper, map[string]any{"status": "inactive"}, 200).Body; got["name"] != "Large" || got["status"] != "inactive" {
		t.Fatalf("stopped = %v", got)
	}

	// The station bags 100 kg of parchment and sends it to the mill.
	a.expect(a.call("POST", "/api/v1/stock/bagging", stationKeeper, map[string]any{"id": uuid.NewString(), "facility_id": station,
		"lines": []any{map[string]any{"grade_id": f.gradeA, "kg": "100", "sacks": 2}}}), 201)
	send := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/stock/out", stationKeeper, map[string]any{"id": send, "facility_id": station, "destination_facility_id": mill,
		"lines": []any{map[string]any{"grade_id": f.gradeA, "coffee_form": "dry_parchment", "kg": "100", "sacks": 2}}}), 201)
	a.expect(approveOut(a, approver, station, send), 201)

	read := func() map[string]any {
		return a.expect(a.call("GET", "/api/v1/dry-mill?facility_id="+mill, keeper, nil), 200).Body
	}
	waiting := read()["incoming"].([]any)
	if len(waiting) != 1 || len(read()["stock"].([]any)) != 0 {
		t.Fatalf("one transfer waiting and nothing held: %v", read())
	}
	a.expect(a.call("GET", "/api/v1/dry-mill?facility_id="+mill, stationKeeper, nil), 403)
	a.expect(a.call("GET", "/api/v1/dry-mill?facility_id="+station, f.adminTok, nil), 422)

	receipt := map[string]any{"id": uuid.NewString(), "facility_id": mill, "request_id": send,
		"lines": []any{map[string]any{"line_no": 1, "kg": "98", "sacks": 2}}}
	a.expect(a.call("POST", "/api/v1/dry-mill/receipts", keeper, receipt), 201)
	a.expect(a.call("POST", "/api/v1/dry-mill/receipts", keeper, receipt), 201) // a retry records nothing more
	receipt["id"] = uuid.NewString()
	a.expect(a.call("POST", "/api/v1/dry-mill/receipts", keeper, receipt), 409)

	milling := func(in, out, outGrade string) resp {
		return a.call("POST", "/api/v1/dry-mill/millings", keeper, map[string]any{"id": uuid.NewString(), "facility_id": mill,
			"parchment": []any{map[string]any{"grade_id": f.gradeA, "kg": in, "sacks": 1}},
			"green":     []any{map[string]any{"grade_id": outGrade, "kg": out, "sacks": 1}}})
	}
	a.expect(milling("500", "10", screen15), 409)  // more than is held
	a.expect(milling("50", "60", screen15), 422)   // green heavier than its parchment
	a.expect(milling("50", "40", plainGreen), 422) // a grade is not a screen
	a.expect(milling("50", "40", f.gradeA), 422)
	done := a.expect(milling("50", "40", screen15), 201).Body
	if done["input_kg"] != "50.000" || done["output_kg"] != "40.000" {
		t.Fatalf("milling = %v", done)
	}
	held := map[string]string{}
	for _, x := range read()["stock"].([]any) {
		m := x.(map[string]any)
		held[m["coffee_form"].(string)] = m["kg"].(string)
	}
	if held["dry_parchment"] != "48.000" || held["green"] != "40.000" || len(read()["incoming"].([]any)) != 0 || len(read()["documents"].([]any)) != 2 {
		t.Fatalf("held = %v, mill = %v", held, read())
	}

	// A wrong milling is cancelled by somebody else and its coffee goes back.
	why := map[string]any{"reason": "weighed twice"}
	millID := done["id"].(string)
	mistaken := member("0788950009", "stock_approver", mill)
	a.expect(a.call("POST", "/api/v1/dry-mill/documents/"+millID+"/cancel", keeper, why), 403)
	a.expect(a.call("POST", "/api/v1/dry-mill/documents/"+millID+"/cancel", mistaken, why), 200)
	a.expect(a.call("POST", "/api/v1/dry-mill/documents/"+millID+"/cancel", mistaken, why), 409)
	for _, x := range read()["stock"].([]any) {
		if m := x.(map[string]any); m["coffee_form"] == "green" || m["kg"] != "98.000" {
			t.Fatalf("back to the parchment received: %v", read()["stock"])
		}
	}
	a.expect(milling("50", "40", screen15), 201)

	// Screens belong to the mill: no price is set against them.
	board := a.expect(a.call("GET", "/api/v1/sessions/"+f.session+"/price-board", f.adminTok, nil), 200)
	for _, g := range board.Body["grades"].([]any) {
		if g.(map[string]any)["id"] == screen15 {
			t.Fatal("a screen is not priced")
		}
	}
	a.expect(a.call("POST", "/api/v1/stock/bagging", keeper, map[string]any{"id": uuid.NewString(), "facility_id": mill,
		"lines": []any{map[string]any{"grade_id": f.gradeA, "kg": "1", "sacks": 1}}}), 422)

	// A dry mill sells: it does not send coffee out otherwise.
	a.expect(a.call("POST", "/api/v1/stock/out", keeper, map[string]any{"id": uuid.NewString(), "facility_id": mill, "destination_other": "Warehouse",
		"lines": []any{map[string]any{"grade_id": screen15, "coffee_form": "green", "kg": "1", "sacks": 0}}}), 422)
	// A sale is asked for, then approved.
	millApprover := member("0788950004", "stock_approver", mill)
	out := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/stock/out", keeper, map[string]any{"id": out, "facility_id": mill, "purpose": "sale", "buyer": "Exporter Ltd",
		"lines": []any{map[string]any{"grade_id": screen15, "coffee_form": "green", "kg": "10", "sacks": 0}}}), 201)
	moved := a.expect(approveOut(a, millApprover, mill, out), 201).Body["movements"].([]any)
	if m := moved[0].(map[string]any); m["grade_name"] != "Screen 15" || m["source"] != "sale" {
		t.Fatalf("sale = %v", m)
	}
	sources := map[string]bool{}
	for _, x := range items(a.expect(a.call("GET", "/api/v1/stock/movements?facility_id="+mill, keeper, nil), 200)) {
		sources[x.(map[string]any)["source"].(string)] = true
	}
	if !sources["milled"] || sources["cherry_used"] {
		t.Fatalf("what went into the mill reads as milled: %v", sources)
	}

	// The regulator follows the coffee through the mill, without counting any of it twice.
	reg := regulatorOver(a, coop, "purchases_stock")
	base := "/api/v1/oversight/cooperatives/" + coop
	flow := a.expect(a.call("GET", base+"/traceability", reg, nil), 200).Body["flow"].(map[string]any)
	for k, v := range map[string]string{"to_dry_mill_kg": "100.000", "dry_mill_received_kg": "98.000", "dry_mill_short_kg": "2.000",
		"milled_parchment_kg": "50.000", "green_made_kg": "40.000", "added_by_hand_kg": "0.000",
		"parchment_without_cherry_kg": "100.000", "parchment_in_stock_kg": "48.000", "green_sold_kg": "10.000"} {
		if flow[k] != v {
			t.Fatalf("%s = %v, want %s", k, flow[k], v)
		}
	}
	for _, x := range a.expect(a.call("GET", base+"/report", reg, nil), 200).Body["coffee"].([]any) {
		m := x.(map[string]any)
		want := map[string]string{"dry_parchment": "100.000", "green": "40.000"}[m["coffee_form"].(string)]
		if want != "" && m["added_kg"] != want {
			t.Fatalf("added %v = %v, want %s", m["coffee_form"], m["added_kg"], want)
		}
	}

	hasMill(false)
	a.expect(a.call("GET", "/api/v1/dry-mill?facility_id="+mill, keeper, nil), 403)
}
