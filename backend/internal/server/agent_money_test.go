package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// The money side of an agent: the float the cooperative hands them, the money
// they put in from their own pocket, and the commission they earn per kilo.
func TestAgentFloatOwnMoneyAndCommission(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)

	// An accountant (cash.float.issue, payment.create, payment.execute). The
	// finance manager from fieldSetup holds cash.reimburse.approve.
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"email": "accountant@kawaa.test", "full_name": "Accountant", "password": "acct-pass-12",
		"roles": []any{map[string]any{"role_code": "finance_officer"}},
	}), 201)
	acctTok := a.token("accountant@kawaa.test", "acct-pass-12")

	// The agent created by fieldSetup.
	list := items(a.expect(a.call("GET", "/api/v1/agents", f.adminTok, nil), 200))
	if len(list) != 1 {
		t.Fatalf("expected one agent: %v", list)
	}
	agent := list[0].(map[string]any)
	agentID := agent["id"].(string)
	if agent["commission_per_kg"] != "0.00" {
		t.Fatalf("a new agent earns no commission until a rate is set: %v", agent)
	}

	// The administrator sets what the agent earns per kilo: no second approval.
	updated := a.expect(a.call("PATCH", "/api/v1/agents/"+agentID, f.adminTok, map[string]any{"commission_per_kg": "20"}), 200)
	if str(updated, "commission_per_kg") != "20.00" {
		t.Fatalf("rate not stored: %s", updated.Raw)
	}
	// An agent cannot set their own rate.
	a.expect(a.call("PATCH", "/api/v1/agents/"+agentID, f.agentTok, map[string]any{"commission_per_kg": "500"}), 403)

	// The accountant hands over 500,000 RWF of cooperative cash for Site 1.
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/cash-floats", acctTok, map[string]any{
		"facility_id": f.site1, "kind": "issued", "amount": "500000", "method": "cash", "reference": "VOUCHER-1",
	}), 201)
	// Not the agent themselves, and not at a site they do not work at.
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/cash-floats", f.agentTok, map[string]any{
		"facility_id": f.site1, "kind": "issued", "amount": "1000"}), 403)
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/cash-floats", acctTok, map[string]any{
		"facility_id": f.site2, "kind": "issued", "amount": "1000"}), 409)

	cash := func(tok string) map[string]any {
		a.t.Helper()
		r := a.expect(a.call("GET", "/api/v1/agents/"+agentID+"/cash", tok, nil), 200)
		m, _ := r.Body["money"].(map[string]any)
		if m == nil {
			t.Fatalf("no money in %s", r.Raw)
		}
		return m
	}
	// The accountant does not hold agent.read, so the position itself says where the agent works.
	a.expect(a.call("GET", "/api/v1/agents", acctTok, nil), 403)
	sites, _ := cash(acctTok)["sites"].([]any)
	if len(sites) != 1 || sites[0].(map[string]any)["facility_id"] != f.site1 || sites[0].(map[string]any)["facility_name"] != "Site 1" {
		t.Fatalf("the position names the one site the agent works at: %v", sites)
	}
	if m := cash(acctTok); m["float_issued"] != "500000.00" || m["float_in_hand"] != "500000.00" {
		t.Fatalf("the agent is holding the float: %v", m)
	}

	// Two farmers, two deliveries: one paid out of the float, one paid with the
	// agent's own money because the float ran short.
	farmers := []string{}
	for i, name := range []string{"Alice Mukamana", "Bosco Nkurunziza"} {
		farmers = append(farmers, str(a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{
			"full_name": name, "home_facility_id": f.site1, "phone": "078810020" + itoa(i)}), 201), "id"))
	}
	now := time.Now()
	fromFloat := deliveryTx(uuid.NewString(), now, map[string]any{
		"session_id": f.session, "facility_id": f.site1, "farmer_id": farmers[0], "receipt_number": "S1-D001-000001",
		"cash_paid_at_delivery": true, "cash_source": "cooperative_float",
		"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "100", "price_id": f.priceA}}, // 100 kg × 600 = 60,000
	})
	fromPocket := deliveryTx(uuid.NewString(), now, map[string]any{
		"session_id": f.session, "facility_id": f.site1, "farmer_id": farmers[1], "receipt_number": "S1-D001-000002",
		"cash_paid_at_delivery": true, "cash_source": "agent_own",
		"lines": []any{map[string]any{"grade_id": f.gradeB, "gross_kg": "40", "price_id": f.priceB}}, // 40 kg × 450 = 18,000
	})
	res := f.push(a, fromFloat, fromPocket)
	for _, r := range res {
		if r["status"] != "accepted" {
			t.Fatalf("deliveries should be accepted: %v", res)
		}
	}

	m := cash(acctTok)
	switch {
	case m["float_spent"] != "60000.00" || m["float_in_hand"] != "440000.00":
		t.Fatalf("cooperative cash spent should come off the float: %v", m)
	case m["own_money_spent"] != "18000.00":
		t.Fatalf("the agent's own money should be owed back: %v", m)
	case m["commission_earned"] != "2800.00" || m["commission_kg"] != "140.000":
		t.Fatalf("commission is 20/kg over 140 kg: %v", m)
	case m["owed_unclaimed"] != "20800.00":
		t.Fatalf("own money plus commission is outstanding: %v", m)
	}

	// The books say the same as the agent's screen. The coffee bought is stock (78,000). The float
	// the agent holds is the cooperative's cash still in their pocket (500,000 out, 60,000 spent). What
	// the cooperative owes the agent is their own money plus the commission, the same 20,800.
	if b := account(a, f.adminTok, "1200"); b["name"] != "Coffee stock" || b["balance"] != "78000.00" {
		t.Fatalf("78,000 of coffee bought: %v", b)
	}
	if b := account(a, f.adminTok, "1300"); b["name"] != "Cash held by agents" || b["balance"] != m["float_in_hand"] {
		t.Fatalf("the float in the books is what the agent is holding: %v vs %v", b, m["float_in_hand"])
	}
	if b := account(a, f.adminTok, "2200"); b["name"] != "Owed to agents" || b["balance"] != m["owed_unclaimed"] {
		t.Fatalf("what is owed to the agent in the books is what the screen says: %v vs %v", b, m["owed_unclaimed"])
	}
	if b := account(a, f.adminTok, "5010"); b["name"] != "Agent commission" || b["balance"] != "2800.00" {
		t.Fatalf("commission is a cost as it is earned: %v", b)
	}
	if b := account(a, f.adminTok, "1000"); b["credit"] != "500000.00" {
		t.Fatalf("the float came out of the cash box: %v", b)
	}

	// The agent sees their own money on their phone, nobody else's.
	mine := a.expect(a.call("GET", "/api/v1/me/agent-cash", f.agentTok, nil), 200)
	if str(mine, "float_in_hand") != "440000.00" || str(mine, "owed_unclaimed") != "20800.00" {
		t.Fatalf("the field app should see the same numbers: %s", mine.Raw)
	}
	a.expect(a.call("GET", "/api/v1/me/agent-cash", acctTok, nil), 404)

	// The accountant draws up the statement; the finance manager approves it.
	st := a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/settlements", acctTok, map[string]any{"note": "week 1"}), 201)
	stID := str(st, "id")
	switch {
	case st.Body["own_money_amount"] != "18000.00" || st.Body["commission_amount"] != "2800.00" || st.Body["total_amount"] != "20800.00":
		t.Fatalf("unexpected statement: %s", st.Raw)
	case st.Body["status"] != "pending_approval":
		t.Fatalf("a statement waits for approval: %s", st.Raw)
	// It names what it covers: the own-money delivery and the two accruals.
	case len(st.Body["items"].([]any)) != 3:
		t.Fatalf("the statement should name every record it pays: %s", st.Raw)
	}
	// Nothing is left outstanding while the statement is live, so a second one has nothing to cover.
	if m := cash(acctTok); m["owed_unclaimed"] != "0.00" || m["awaiting_payment"] != "20800.00" {
		t.Fatalf("the claim should be waiting for payment: %v", m)
	}
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/settlements", acctTok, nil), 409)

	// Four eyes: the person who drew it up cannot approve it, and it cannot be
	// paid before it is approved.
	a.expect(a.call("POST", "/api/v1/agent-settlements/"+stID+"/approve", acctTok, nil), 403)
	a.expect(a.call("POST", "/api/v1/agent-settlements/"+stID+"/pay", acctTok, map[string]any{"method": "cash"}), 409)
	a.expect(a.call("POST", "/api/v1/agent-settlements/"+stID+"/approve", f.finTok, nil), 200)
	paid := a.expect(a.call("POST", "/api/v1/agent-settlements/"+stID+"/pay", acctTok, map[string]any{
		"method": "mtn_momo", "reference": "MOMO-99"}), 200)
	if paid.Body["status"] != "paid" || paid.Body["payout_reference"] != "MOMO-99" {
		t.Fatalf("unexpected payment: %s", paid.Raw)
	}
	if m := cash(acctTok); m["paid"] != "20800.00" || m["awaiting_payment"] != "0.00" || m["owed_unclaimed"] != "0.00" {
		t.Fatalf("after payment nothing is owed: %v", m)
	}

	// Paying the statement settles what was owed, out of mobile money.
	if b := account(a, f.adminTok, "2200"); b["balance"] != "0.00" {
		t.Fatalf("nothing is owed to the agent after the statement is paid: %v", b)
	}
	if b := account(a, f.adminTok, "1020"); b["credit"] != "20800.00" {
		t.Fatalf("20,800 left through mobile money: %v", b)
	}

	// More coffee, bought with the agent's own money again, and a rejected
	// statement: its items go back to being outstanding.
	third := deliveryTx(uuid.NewString(), now, map[string]any{
		"session_id": f.session, "facility_id": f.site1, "farmer_id": farmers[0], "receipt_number": "S1-D001-000003",
		"cash_paid_at_delivery": true, "cash_source": "agent_own",
		"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10", "price_id": f.priceA}}, // 6,000 + 200 commission
	})
	if r := f.push(a, third); r[0]["status"] != "accepted" {
		t.Fatalf("third delivery: %v", r)
	}
	second := a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/settlements", acctTok, nil), 201)
	if second.Body["total_amount"] != "6200.00" {
		t.Fatalf("only the new coffee and its commission: %s", second.Raw)
	}
	a.expect(a.call("POST", "/api/v1/agent-settlements/"+str(second, "id")+"/reject", f.finTok, map[string]any{"reason": "wait for the receipt"}), 200)
	if m := cash(acctTok); m["owed_unclaimed"] != "6200.00" || m["awaiting_payment"] != "0.00" {
		t.Fatalf("a rejected statement frees what it covered: %v", m)
	}

	if b := account(a, f.adminTok, "2200"); b["balance"] != "6200.00" {
		t.Fatalf("the new coffee and its commission are owed again: %v", b)
	}

	// The agent hands back what is left of the float, and cannot hand back more.
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/cash-floats", acctTok, map[string]any{
		"facility_id": f.site1, "kind": "returned", "amount": "500000"}), 422)
	a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/cash-floats", acctTok, map[string]any{
		"facility_id": f.site1, "kind": "returned", "amount": "440000", "note": "end of week"}), 201)
	// 500,000 handed out, 60,000 of it spent on farmers, the rest handed back.
	if m := cash(acctTok); m["float_in_hand"] != "0.00" || m["float_returned"] != "440000.00" {
		t.Fatalf("the float is settled: %v", m)
	}

	if b := account(a, f.adminTok, "1300"); b["balance"] != "0.00" {
		t.Fatalf("the float is back with the cooperative, so no cash is held by the agent: %v", b)
	}
	if b := account(a, f.adminTok, "1000"); b["debit"] != "440000.00" || b["credit"] != "500000.00" {
		t.Fatalf("440,000 came back into the cash box: %v", b)
	}
	// Every entry balances, so the books as a whole do.
	var debits, credits int64
	for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance", f.adminTok, nil), 200).Body["items"].([]any) {
		debits += cents(x.(map[string]any)["debit"].(string))
		credits += cents(x.(map[string]any)["credit"].(string))
	}
	if debits != credits || debits == 0 {
		t.Fatalf("the trial balance must balance: debits %d, credits %d", debits, credits)
	}

	// The accountant's overview lists every agent's position.
	all := items(a.expect(a.call("GET", "/api/v1/agent-cash", acctTok, nil), 200))
	if len(all) != 1 || all[0].(map[string]any)["agent_id"] != agentID {
		t.Fatalf("unexpected overview: %v", all)
	}
}
