package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// buyAtSite puts coffee at Site 1, so that there is something to send: one
// delivery recorded from the web, which touches no agent's money.
func buyAtSite(a *api, f field, kg string) {
	a.t.Helper()
	farmer := str(a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{
		"full_name": "Stock Farmer", "home_facility_id": f.site1, "allow_duplicate": true}), 201), "id")
	a.expect(a.call("POST", "/api/v1/deliveries", f.adminTok, map[string]any{"session_id": f.session, "facility_id": f.site1,
		"farmer_id": farmer, "lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": kg}}}), 201)
}

// issueFloat hands the agent cooperative cash at Site 1.
func issueFloat(a *api, f field, amount string) {
	a.t.Helper()
	email := "cashier-" + uuid.NewString()[:8] + "@kawaa.test"
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"email": email, "full_name": "Cashier", "password": "cashier-pass-1",
		"roles": []any{map[string]any{"role_code": "finance_officer"}}}), 201)
	agent := items(a.expect(a.call("GET", "/api/v1/agents", f.adminTok, nil), 200))[0].(map[string]any)["id"].(string)
	a.expect(a.call("POST", "/api/v1/agents/"+agent+"/cash-floats", a.token(email, "cashier-pass-1"), map[string]any{
		"facility_id": f.site1, "kind": "issued", "amount": amount}), 201)
}

// An agent cannot send more coffee than was bought at the site and is still there.
func TestNoMoreCoffeeThanWaiting(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "vehicle_type": "truck", "facility_ids": []string{f.site1}}), 201), "id")
	send := func(id, slip, kg string) map[string]any {
		return f.push(a, dispatchTx("dispatch", id, time.Now(), map[string]any{"session_id": f.session, "from_facility_id": f.site1,
			"to_facility_id": station, "transporter_id": truck, "slip_number": slip, "dispatched_kg": kg}))[0]
	}
	refused := func(r map[string]any) {
		t.Helper()
		if r["status"] != "rejected" || r["code"] != "coffee_not_available" {
			t.Fatalf("more than is waiting should be refused: %v", r)
		}
	}

	refused(send(uuid.NewString(), "S1-D001-T0001", "1")) // nothing bought yet
	buyAtSite(a, f, "1000")
	first := uuid.NewString()
	if r := send(first, "S1-D001-T0002", "800"); r["status"] != "accepted" {
		t.Fatalf("800 of 1000 kg: %v", r)
	}
	// 200 kg are left.
	late := uuid.NewString()
	refused(send(late, "S1-D001-T0003", "250"))
	if r := send(first, "S1-D001-T0002", "800"); r["status"] != "duplicate" {
		t.Fatalf("a retry is not a second load: %v", r)
	}
	// Once more has been bought, the same load is accepted.
	buyAtSite(a, f, "50")
	if r := send(late, "S1-D001-T0003", "250"); r["status"] != "accepted" {
		t.Fatalf("250 of 250 kg: %v", r)
	}
	refused(send(uuid.NewString(), "S1-D001-T0004", "0.001"))
}

// An agent cannot pay out more of the cooperative's money than they hold.
func TestNoMoreCooperativeMoneyThanHeld(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	now := time.Now()
	farmer := uuid.NewString()
	f.push(a, map[string]any{"client_transaction_id": farmer, "type": "farmer_registration", "device_recorded_at": now.UTC().Format(time.RFC3339),
		"payload": map[string]any{"full_name": "Alice Mukamana", "home_facility_id": f.site1}})
	n := 0
	deliver := func(id string, extra map[string]any) map[string]any {
		n++
		p := map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmer, "receipt_number": "S1-D001-00000" + itoa(n),
			"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}}} // 6,000
		for k, v := range extra {
			p[k] = v
		}
		return f.push(a, deliveryTx(id, now, p))[0]
	}
	cash := map[string]any{"cash_paid_at_delivery": true, "cash_source": "cooperative_float"}
	refused := func(r map[string]any) {
		t.Helper()
		if r["status"] != "rejected" || r["code"] != "float_not_enough" {
			t.Fatalf("more than the agent holds should be refused: %v", r)
		}
	}
	accepted := func(r map[string]any) {
		t.Helper()
		if r["status"] != "accepted" {
			t.Fatalf("should be accepted: %v", r)
		}
	}

	atScale := uuid.NewString()
	refused(deliver(atScale, cash)) // nothing handed out yet
	issueFloat(a, f, "10000")
	accepted(deliver(atScale, cash)) // 4,000 left
	refused(deliver(uuid.NewString(), cash))
	accepted(deliver(uuid.NewString(), map[string]any{"cash_paid_at_delivery": true, "cash_source": "agent_own"}))
	unpaid := uuid.NewString()
	accepted(deliver(unpaid, nil))
	pay := func(amount string) map[string]any {
		return f.push(a, paymentTx(uuid.NewString(), now, map[string]any{"facility_id": f.site1, "delivery_ids": []string{unpaid},
			"cash_source": "cooperative_float", "amount": amount}))[0]
	}
	refused(pay("4001"))
	accepted(pay("4000"))
	refused(pay("1"))
}
