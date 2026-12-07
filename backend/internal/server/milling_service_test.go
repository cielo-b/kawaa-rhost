package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A client's coffee is received, screened, paid for and collected, without ever becoming the
// cooperative's stock; the fee is booked as income.
func TestMillingService(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	root := a.token("root@kawaa.test", "root-password-123")
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	a.expect(a.call("PUT", "/api/v1/organizations/"+coop+"/details", root, map[string]any{
		"type": "cooperative", "name": "COOP-A", "level": "private", "timezone": "Africa/Kigali", "default_currency": "RWF", "has_dry_mill": true,
	}), 200)
	var mill string
	for _, x := range items(a.expect(a.call("GET", "/api/v1/facilities?limit=200", f.adminTok, nil), 200)) {
		if m := x.(map[string]any); m["type"] == "dry_mill" {
			mill = m["id"].(string)
		}
	}
	member := func(phone, role string, at any) string {
		r := map[string]any{"role_code": role}
		if at != nil {
			r["facility_id"] = at
		}
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "P " + phone, "password": "station-pass-1", "roles": []any{r}}), 201)
		return a.token(phone, "station-pass-1")
	}
	keeper := member("0788960001", "dry_mill_storekeeper", mill)
	approver := member("0788960002", "stock_approver", mill)
	accountant := member("0788960003", "finance_officer", nil)
	screen := str(a.expect(a.call("POST", "/api/v1/dry-mill/screens", keeper, map[string]any{"code": "15", "name": "Screen 15"}), 201), "id")

	types := items(a.expect(a.call("GET", "/api/v1/coffee-types", f.adminTok, nil), 200))
	category := func(code string) string {
		return str(a.expect(a.call("POST", "/api/v1/grades", f.adminTok, map[string]any{
			"coffee_type_id": types[0].(map[string]any)["id"], "coffee_form": "dry_parchment", "code": code, "name": "Grade " + code}), 201), "id")
	}
	gradeA, gradeB := category("PA"), category("PB")
	lot := uuid.NewString()
	weighedAs := func(lines ...any) map[string]any {
		return map[string]any{"id": lot, "facility_id": mill, "client_name": "Dukunde Cooperative", "lines": lines}
	}
	line := func(grade any, kg string, sacks int) map[string]any {
		return map[string]any{"grade_id": grade, "kg": kg, "sacks": sacks}
	}
	receive := weighedAs(line(gradeA, "70", 2), line(gradeB, "30", 1))
	a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, receive), 422) // no fee yet
	a.expect(a.call("POST", "/api/v1/dry-mill/fee", keeper, map[string]any{"price_per_kg": "50"}), 403)
	a.expect(a.call("POST", "/api/v1/dry-mill/fee", f.adminTok, map[string]any{"price_per_kg": "50"}), 201)
	a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, weighedAs(line(gradeA, "1", 0), line(gradeA, "2", 0))), 422) // twice
	a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, weighedAs(line(nil, "1", 0))), 422)                          // categories are kept
	a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, weighedAs(line(f.gradeA, "1", 0))), 422)                     // a cherry grade
	got := a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, receive), 201).Body
	if w := got["lines"].([]any); len(w) != 2 || w[0].(map[string]any)["kg"] != "70.000" || w[1].(map[string]any)["grade_name"] != "Grade PB" ||
		got["received_kg"] != "100.000" || got["received_sacks"] != float64(3) {
		t.Fatalf("weighed by category = %v", got)
	}
	if got["amount"] != "5000.00" || got["status"] != "received" || got["number"] != "LOT-00001" {
		t.Fatalf("lot = %v", got)
	}
	a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, receive), 201) // a retry receives nothing more
	// The client's work address is kept, replaced by a new one and left alone by a blank one.
	for _, step := range []struct{ given, held string }{{"Huye, Ngoma", "Huye, Ngoma"}, {"Kigali, KN 4", "Kigali, KN 4"}, {"", "Kigali, KN 4"}} {
		visit := map[string]any{"id": uuid.NewString(), "facility_id": mill, "client_name": "Abahuje Traders",
			"client_work_address": step.given, "lines": []any{line(gradeA, "1", 0)}}
		if got := a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, visit), 201).Body; got["client_work_address"] != step.held {
			t.Fatalf("work address after %q = %v", step.given, got["client_work_address"])
		}
	}
	// A later fee does not change what came in before it.
	a.expect(a.call("POST", "/api/v1/dry-mill/fee", f.adminTok, map[string]any{"price_per_kg": "70"}), 201)

	url := "/api/v1/dry-mill/lots/" + lot
	pay := func(tok, amount string) resp {
		return a.call("POST", url+"/payments", tok, map[string]any{"id": uuid.NewString(), "amount": amount, "method": "cash"})
	}
	release := func(tok string, credit bool) resp {
		return a.call("POST", url+"/release", tok, map[string]any{"collected_by": "Jean", "on_credit": credit})
	}
	a.expect(pay(accountant, "10"), 409) // nothing due before screening
	a.expect(release(keeper, false), 409)
	weigh := func(kg string) resp {
		return a.call("POST", url+"/screening", keeper, map[string]any{"lines": []any{map[string]any{"screen_id": screen, "kg": kg, "sacks": 1}}})
	}
	a.expect(weigh("101"), 422)
	done := a.expect(weigh("80"), 200).Body
	a.expect(weigh("80"), 200) // sent again after a lost answer
	a.expect(weigh("70"), 409)
	if done["status"] != "screened" || done["screened_kg"] != "80.000" || done["balance"] != "5000.00" {
		t.Fatalf("screened = %v", done)
	}
	if b := account(a, f.adminTok, "4200"); b["balance"] != "5000.00" {
		t.Fatalf("the fee is income: %v", b)
	}
	a.expect(release(keeper, false), 409) // still owed
	a.expect(release(keeper, true), 403)  // credit is the approver's
	a.expect(pay(keeper, "10"), 403)
	a.expect(pay(accountant, "6000"), 422)
	a.expect(pay(accountant, "2000"), 201)
	gone := a.expect(release(approver, true), 200).Body
	if gone["status"] != "released" || gone["on_credit"] != true || gone["balance"] != "3000.00" {
		t.Fatalf("released on credit = %v", gone)
	}
	paid := a.expect(pay(accountant, "3000"), 201).Body
	if paid["balance"] != "0.00" || len(paid["payments"].([]any)) != 2 {
		t.Fatalf("paid after = %v", paid)
	}
	if b := account(a, f.adminTok, "1150"); b["balance"] != "0.00" {
		t.Fatalf("nothing is left owed: %v", b)
	}
	// A wrong payment is cancelled and owed again; a collected lot stays.
	why := map[string]any{"reason": "wrong amount"}
	first := paid["payments"].([]any)[0].(map[string]any)["id"].(string)
	a.expect(a.call("POST", "/api/v1/dry-mill/payments/"+first+"/void", keeper, why), 403)
	voided := a.expect(a.call("POST", "/api/v1/dry-mill/payments/"+first+"/void", accountant, why), 200).Body
	if voided["balance"] != "2000.00" {
		t.Fatalf("voided = %v", voided)
	}
	if b := account(a, f.adminTok, "1150"); b["balance"] != "2000.00" {
		t.Fatalf("owed again in the books: %v", b)
	}
	a.expect(a.call("POST", url+"/cancel", approver, why), 409)

	// A lot received wrongly is cancelled by somebody else.
	wrong := uuid.NewString()
	again := weighedAs(line(gradeA, "10", 0))
	again["id"] = wrong
	a.expect(a.call("POST", "/api/v1/dry-mill/lots", keeper, again), 201)
	a.expect(a.call("POST", "/api/v1/dry-mill/lots/"+wrong+"/cancel", keeper, why), 403)
	cancelled := a.expect(a.call("POST", "/api/v1/dry-mill/lots/"+wrong+"/cancel", approver, why), 200).Body
	if cancelled["status"] != "cancelled" || cancelled["balance"] != "0.00" {
		t.Fatalf("cancelled = %v", cancelled)
	}

	// None of it is the cooperative's coffee.
	if m := a.expect(a.call("GET", "/api/v1/dry-mill?facility_id="+mill, keeper, nil), 200).Body; len(m["stock"].([]any)) != 0 {
		t.Fatalf("a client's coffee is not in stock: %v", m["stock"])
	}
}
