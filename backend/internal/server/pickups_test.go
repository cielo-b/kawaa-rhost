package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPickupsHandoversAndTransportFees(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	issueFloat(a, f, "500000")

	// Site rate: 20 RWF/kg, farmer pays 25%.
	rates := idsOf(a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/transport-rates", f.adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": f.site1, "coffee_form": "cherry", "model": "per_kg", "rate": "20", "payer": "split", "farmer_share_percent": "25"},
	}}), 201))
	a.expect(a.call("POST", "/api/v1/transport-rates/approve", f.finTok, map[string]any{"ids": rates}), 200)

	// A motorcycle transporter with their own phone.
	moto := a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Moto Jean", "phone": "0788700800", "vehicle_type": "motorcycle", "facility_ids": []string{f.site1},
		"login": map[string]any{"password": "moto-pass-12"},
	}), 201)
	motoTok := a.token("0788700800", "moto-pass-12")
	motoDevice := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", motoTok, map[string]any{"device_id": motoDevice, "platform": "android"}), 200)

	var farmers []string
	for _, name := range []string{"Farmer One", "Farmer Two", "Farmer Three"} {
		farmers = append(farmers, str(a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{
			"full_name": name, "home_facility_id": f.site1, "phone": "0788" + strings.Repeat(string(rune('1'+len(farmers))), 6)}), 201), "id"))
	}

	// The transporter's phone only gets what it needs about farmers.
	snap, _, _, _ := pullAll(a, motoTok, motoDevice, "", 1000)
	if len(snap["farmers"]) != 3 {
		t.Fatalf("transporter should see the site's farmers: %v", snap["farmers"])
	}
	if _, hasPhone := snap["farmers"][0]["phone"]; hasPhone {
		t.Fatalf("transporter must not receive farmer contact details: %v", snap["farmers"][0])
	}

	// The phone must be able to tell which transporter is holding it, so the
	// pickup screen can pre-select them: the pulled transporter carries
	// member_id and /me returns the same membership.
	me := a.expect(a.call("GET", "/api/v1/me", motoTok, nil), 200)
	myMember, ok := me.Body["member_id"].(string)
	if !ok || myMember == "" {
		t.Fatalf("/me should return the caller's member_id: %s", me.Raw)
	}
	var mine map[string]any
	for _, row := range snap["transporters"] {
		if row["id"] == str(moto, "id") {
			mine = row
		}
	}
	if mine == nil {
		t.Fatalf("the transporter should receive their own profile: %v", snap["transporters"])
	}
	if mine["member_id"] != myMember {
		t.Fatalf("pulled transporter member_id = %v, want %s", mine["member_id"], myMember)
	}

	// One trip, three farmers, recorded offline on the transporter's phone.
	tripID := uuid.NewString()
	pickupIDs := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	weights := []string{"50", "30", "20"}
	var txs []map[string]any
	for i := range farmers {
		txs = append(txs, map[string]any{"client_transaction_id": pickupIDs[i], "type": "transport_pickup",
			"device_recorded_at": time.Now().UTC().Format(time.RFC3339Nano),
			"payload": map[string]any{"trip_id": tripID, "session_id": f.session, "facility_id": f.site1, "transporter_id": str(moto, "id"),
				"farmer_id": farmers[i], "slip_number": "T1-000" + string(rune('1'+i)), "sacks": 1, "pickup_weight_kg": weights[i]}})
	}
	res := a.expect(a.call("POST", "/api/v1/sync/push", motoTok, map[string]any{"device_id": motoDevice, "transactions": txs}), 200)
	for _, r := range res.Body["results"].([]any) {
		if r.(map[string]any)["status"] != "accepted" {
			t.Fatalf("pickups should be accepted: %s", res.Raw)
		}
	}

	// The site agent's phone sees the trip and its pickups.
	agentSnap, _, _, _ := pullAll(a, f.agentTok, f.deviceID, "", 1000)
	if len(agentSnap["transport_trips"]) != 1 || len(agentSnap["pickups"]) != 3 {
		t.Fatalf("agent should see the incoming trip: trips=%d pickups=%d", len(agentSnap["transport_trips"]), len(agentSnap["pickups"]))
	}

	handover := func(i int, farmer, net, receipt string) map[string]any {
		return deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1,
			"farmer_id": farmer, "receipt_number": receipt, "pickup_id": pickupIDs[i],
			"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": net, "sacks": 1}}})
	}
	results := f.push(a,
		handover(0, farmers[0], "49.6", "S1-D001-000101"), // 0.8% lighter: within the 1% tolerance
		handover(1, farmers[1], "28.5", "S1-D001-000102"), // 5% lighter: flagged
		handover(2, farmers[0], "20", "S1-D001-000103"),   // slip belongs to Farmer Three
		handover(0, farmers[0], "49.6", "S1-D001-000104"), // already handed over
	)
	first, second := record(results[0]), record(results[1])
	if results[0]["status"] != "accepted" || len(first["review_reasons"].([]any)) != 0 || first["transporter_id"] != str(moto, "id") {
		t.Fatalf("first handover should be clean and linked to the transporter: %v", results[0])
	}
	if results[1]["status"] != "accepted" || !strings.Contains(strings.Join(toStrings(second["review_reasons"]), ","), "weight_variance") {
		t.Fatalf("5%% loss should be flagged: %v", results[1])
	}
	if results[2]["code"] != "pickup_farmer_mismatch" || results[3]["code"] != "pickup_not_in_transit" {
		t.Fatalf("expected mismatch and already-delivered rejections: %v / %v", results[2], results[3])
	}

	// The trip completes when its last pickup is resolved (here: cancelled).
	trip := a.expect(a.call("GET", "/api/v1/transport-trips/"+tripID, f.adminTok, nil), 200)
	if str(trip, "status") != "in_transit" {
		t.Fatalf("trip still has a pickup in transit: %s", trip.Raw)
	}
	a.expect(a.call("POST", "/api/v1/pickups/"+pickupIDs[2]+"/cancel", f.agentTok, map[string]any{"reason": "farmer kept the coffee"}), 200)
	trip = a.expect(a.call("GET", "/api/v1/transport-trips/"+tripID, f.adminTok, nil), 200)
	// 78.1 kg x 20 RWF = 1,562 RWF, shared 992 / 570 by weight; the farmer pays 25% of each share.
	if str(trip, "status") != "handed_over" || str(trip, "fee_status") != "calculated" || str(trip, "fee_total") != "1562.00" {
		t.Fatalf("unexpected trip after handover: %s", trip.Raw)
	}
	fees := map[string]map[string]any{}
	for _, fe := range trip.Body["fees"].([]any) {
		m := fe.(map[string]any)
		fees[m["delivery_id"].(string)] = m
	}
	f1, f2 := fees[first["id"].(string)], fees[second["id"].(string)]
	if f1["amount"] != "992.00" || f1["farmer_amount"] != "248.00" || f1["cooperative_amount"] != "744.00" {
		t.Fatalf("unexpected fee for farmer one: %v", f1)
	}
	if f2["amount"] != "570.00" || f2["farmer_amount"] != "143.00" || f2["cooperative_amount"] != "427.00" {
		t.Fatalf("unexpected fee for farmer two: %v", f2)
	}

	// The site manager decides about the flagged weight loss.
	a.expect(a.call("POST", "/api/v1/deliveries/"+second["id"].(string)+"/variance-decision", f.agentTok,
		map[string]any{"decision": "transporter_liable", "reason": "sacks were open"}), 403)
	v := a.expect(a.call("POST", "/api/v1/deliveries/"+second["id"].(string)+"/variance-decision", f.adminTok,
		map[string]any{"decision": "transporter_liable", "reason": "sacks were open"}), 200)
	if str(v, "status") != "transporter_liable" || str(v, "variance_kg") != "1.500" || str(v, "variance_percent") != "5.00" {
		t.Fatalf("unexpected variance: %s", v.Raw)
	}
	a.expect(a.call("POST", "/api/v1/deliveries/"+first["id"].(string)+"/variance-decision", f.adminTok,
		map[string]any{"decision": "normal_loss", "reason": "fine"}), 409)

	// ---------------------------------------------------------------------
	// Paying the transporter: the agent hands over the cash, from the
	// cooperative's float or out of their own pocket.
	// ---------------------------------------------------------------------
	feesOf := func(tok string) resp {
		a.t.Helper()
		return a.expect(a.call("GET", "/api/v1/transporters/"+str(moto, "id")+"/fees?facility_id="+f.site1, tok, nil), 200)
	}
	owed := feesOf(f.agentTok)
	switch {
	case str(owed, "fee_total") != "1562.00" || str(owed, "balance") != "1562.00" || str(owed, "paid") != "0.00":
		t.Fatalf("the agent should see what this transporter has earned: %s", owed.Raw)
	// 248 + 143 of the fee falls on the farmers, 744 + 427 on the cooperative.
	case str(owed, "farmer_share") != "391.00" || str(owed, "cooperative_share") != "1171.00":
		t.Fatalf("the split should say who bears the fee: %s", owed.Raw)
	case str(owed, "delivered_kg") != "78.100" || owed.Body["trips"] != float64(1):
		t.Fatalf("unexpected weight carried: %s", owed.Raw)
	}

	// Part now, out of the cooperative's float.
	a.expect(a.call("POST", "/api/v1/transporters/"+str(moto, "id")+"/payments", f.agentTok, map[string]any{
		"facility_id": f.site1, "cash_source": "cooperative_float", "amount": "1000", "note": "today's loads"}), 201)
	if after := feesOf(f.agentTok); str(after, "paid") != "1000.00" || str(after, "balance") != "562.00" {
		t.Fatalf("the balance should come down: %s", after.Raw)
	}

	// The rest from the agent's own pocket, recorded offline on the phone.
	ownPayment := uuid.NewString()
	payTx := map[string]any{"client_transaction_id": ownPayment, "type": "transporter_payment",
		"device_recorded_at": time.Now().UTC().Format(time.RFC3339Nano),
		"payload": map[string]any{"transporter_id": str(moto, "id"), "facility_id": f.site1,
			"cash_source": "agent_own", "amount": "562"}}
	if r := f.push(a, payTx); r[0]["status"] != "accepted" {
		t.Fatalf("an offline transporter payment should be accepted: %v", r[0])
	}
	if again := f.push(a, payTx); again[0]["status"] != "duplicate" {
		t.Fatalf("sending it twice must not pay twice: %v", again[0])
	}
	settled := feesOf(f.agentTok)
	switch {
	case str(settled, "balance") != "0.00" || str(settled, "paid") != "1562.00":
		t.Fatalf("the transporter should be fully paid: %s", settled.Raw)
	case str(settled, "paid_from_float") != "1000.00" || str(settled, "paid_from_own_money") != "562.00":
		t.Fatalf("whose money paid should be kept apart: %s", settled.Raw)
	}

	// The books: 1,562 of transport, 1,000 out of the float and 562 the cooperative owes the agent. The
	// offline payment sent twice was posted once.
	if b := account(a, f.adminTok, "5020"); b["name"] != "Transport" || b["debit"] != "1562.00" {
		t.Fatalf("1,562 of transport, once: %v", b)
	}
	if b := account(a, f.adminTok, "2200"); b["credit"] != "562.00" {
		t.Fatalf("the agent's own 562 is owed back: %v", b)
	}

	// The agent's own figures: the float is down by what they handed over, and
	// their own 562 is owed back to them.
	cash := a.expect(a.call("GET", "/api/v1/me/agent-cash", f.agentTok, nil), 200)
	if str(cash, "float_spent") == "0.00" || !strings.Contains(cash.Raw, "562.00") {
		t.Fatalf("transporter payments should move the agent's cash: %s", cash.Raw)
	}

	// And a statement pays that own money back.
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"email": "accountant-t@kawaa.test", "full_name": "Accountant", "password": "acct-pass-12",
		"roles": []any{map[string]any{"role_code": "finance_officer"}}}), 201)
	acctTok := a.token("accountant-t@kawaa.test", "acct-pass-12")
	agentID := items(a.expect(a.call("GET", "/api/v1/agents", f.adminTok, nil), 200))[0].(map[string]any)["id"].(string)
	statement := a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/settlements", acctTok, nil), 201)
	covers := false
	for _, it := range statement.Body["items"].([]any) {
		if it.(map[string]any)["kind"] == "own_money_transporter_payment" && it.(map[string]any)["amount"] == "562.00" {
			covers = true
		}
	}
	if !covers {
		t.Fatalf("the statement should pay back what the agent gave the transporter: %s", statement.Raw)
	}

	// The transporter sees their trip; another cooperative does not.
	if n := len(items(a.expect(a.call("GET", "/api/v1/transport-trips", motoTok, nil), 200))); n != 1 {
		t.Fatalf("transporter should see their trip, saw %d", n)
	}
	otherTok, _, _ := coop(a, "COOP-B", "admin-b@kawaa.test")
	a.expect(a.call("GET", "/api/v1/transport-trips/"+tripID, otherTok, nil), 404)
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}
