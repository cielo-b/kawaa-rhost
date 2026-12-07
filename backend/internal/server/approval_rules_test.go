package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// How many people must approve, and who may: a Director sets rules by amount for each kind of approval,
// each person's approval is kept, and the payment goes ahead only when enough of the right people have
// given theirs.
func TestApprovalRules(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	member := func(phone, role string) (token, id string) {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "rule-pass-1",
			"roles": []any{map[string]any{"role_code": role}},
		}), 201)
		tok := a.token(phone, "rule-pass-1")
		me := a.expect(a.call("GET", "/api/v1/me", tok, nil), 200)
		return tok, str(resp{Body: me.Body["user"].(map[string]any)}, "id")
	}

	clerk, clerkID := member("0788980100", "expense_clerk")
	ann, annID := member("0788980101", "finance_officer")
	ben, benID := member("0788980102", "finance_officer")

	admin := f.adminTok

	power := str(a.expect(a.call("POST", "/api/v1/expense-categories", admin, map[string]any{"name": "Electricity", "treatment": "overhead"}), 201), "id")
	spend := func(tok, amount string) string {
		return str(a.expect(a.call("POST", "/api/v1/expenses", tok, map[string]any{"id": uuid.NewString(), "facility_id": f.site1, "category_id": power,
			"amount": amount, "incurred_on": time.Now().Format("2006-01-02"), "paid_from": "cash"}), 201), "id")
	}
	decide := func(tok, id, decision string) resp {
		return a.call("POST", "/api/v1/expenses/"+id+"/decision", tok, map[string]any{"decision": decision, "reason": "because"})
	}
	get := func(id string) map[string]any {
		for _, x := range a.expect(a.call("GET", "/api/v1/expenses", ann, nil), 200).Body["items"].([]any) {
			if m := x.(map[string]any); m["id"] == id {
				return m
			}
		}
		t.Fatalf("expense %s not listed", id)
		return nil
	}
	approval := func(id string) map[string]any {
		ap, _ := get(id)["approval"].(map[string]any)
		return ap
	}
	setRules := func(tok, kind string, bands ...map[string]any) resp {
		return a.call("PUT", "/api/v1/approval-rules/"+kind, tok, map[string]any{"bands": bands, "reason": "Policy"})
	}
	band := func(min string, required int, all bool, people ...string) map[string]any {
		return map[string]any{"min_amount": min, "required": required, "require_all": all, "approver_ids": people}
	}

	// With no rule, one approver is enough, as it always was.
	one := spend(clerk, "20000")
	if ap := approval(one); ap["needed"] != float64(1) || ap["have"] != float64(0) {
		t.Fatalf("by default one approval is needed: %v", ap)
	}
	a.expect(decide(ann, one, "approve"), 200)
	if get(one)["approval"] != nil {
		t.Fatal("a decided expense shows no approval progress")
	}

	// Only a Director sets the rules; whoever approves may read them.
	a.expect(setRules(ann, "expense", band("0", 1, false)), 403)
	a.expect(a.call("GET", "/api/v1/approval-rules", clerk, nil), 403)
	a.expect(a.call("GET", "/api/v1/approval-rules", ann, nil), 200)
	a.expect(a.call("GET", "/api/v1/approval-rules/candidates?kind=expense", ann, nil), 403)

	// What cannot be set.
	a.expect(setRules(admin, "salary", band("0", 1, false)), 422)
	a.expect(setRules(admin, "expense", band("1000", 1, false)), 422)                                       // must start at 0
	a.expect(setRules(admin, "expense", band("0", 1, false), band("0", 2, false)), 422)                     // same start twice
	a.expect(setRules(admin, "expense", band("0", 3, false, annID, benID)), 422)                            // more than the list
	a.expect(setRules(admin, "expense", band("0", 1, true)), 422)                                           // all of nobody
	a.expect(setRules(admin, "expense", band("0", 1, false, clerkID)), 422)                                 // cannot approve at all
	a.expect(setRules(admin, "expense", band("0", 1, false, uuid.NewString())), 422)                        // not a person here
	a.expect(a.call("PUT", "/api/v1/approval-rules/expense", admin, map[string]any{"bands": []any{}}), 422) // a reason

	cands := a.expect(a.call("GET", "/api/v1/approval-rules/candidates?kind=expense", admin, nil), 200).Body["items"].([]any)
	seen := map[string]bool{}
	for _, c := range cands {
		seen[c.(map[string]any)["id"].(string)] = true
	}
	if !seen[annID] || !seen[benID] || seen[clerkID] {
		t.Fatalf("candidates are those who can approve: %v", cands)
	}

	// Two approvers above 50,000; one below it.
	a.expect(setRules(admin, "expense", band("0", 1, false), band("50000", 2, false)), 200)
	small, big := spend(clerk, "10000"), spend(clerk, "60000")
	if ap := approval(small); ap["needed"] != float64(1) {
		t.Fatalf("small needs one: %v", ap)
	}
	if ap := approval(big); ap["needed"] != float64(2) {
		t.Fatalf("big needs two: %v", ap)
	}
	if r := a.expect(decide(ann, big, "approve"), 200).Body; r["status"] != "pending" {
		t.Fatalf("one approval is not enough: %v", r)
	}
	if ap := approval(big); ap["have"] != float64(1) || len(ap["voters"].([]any)) != 1 {
		t.Fatalf("one has approved: %v", ap)
	}
	a.expect(decide(ann, big, "approve"), 409) // nobody approves twice
	if r := a.expect(decide(ben, big, "approve"), 200).Body; r["status"] != "approved" {
		t.Fatalf("the second approval does it: %v", r)
	}
	a.expect(decide(admin, small, "approve"), 200)

	// One rejection ends it, however many have approved.
	rej := spend(clerk, "70000")
	a.expect(decide(ann, rej, "approve"), 200)
	if r := a.expect(decide(ben, rej, "reject"), 200).Body; r["status"] != "rejected" {
		t.Fatalf("a rejection ends it: %v", r)
	}

	// An allowed list: only these people may approve or reject.
	a.expect(setRules(admin, "expense", band("0", 1, false, benID)), 200)
	listed := spend(clerk, "5000")
	if ap := approval(listed); len(ap["allowed"].([]any)) != 1 {
		t.Fatalf("the list is shown: %v", ap)
	}
	if r := a.expect(decide(ann, listed, "approve"), 403); r.Body["code"] != "not_an_approver" {
		t.Fatalf("not on the list: %v", r.Body)
	}
	a.expect(decide(ann, listed, "reject"), 403)
	a.expect(decide(ben, listed, "approve"), 200)

	// All of the list: each of them, and nobody else.
	a.expect(setRules(admin, "expense", band("0", 1, true, annID, benID)), 200)
	both := spend(clerk, "5000")
	if ap := approval(both); ap["needed"] != float64(2) {
		t.Fatalf("both must approve: %v", ap)
	}
	a.expect(decide(admin, both, "approve"), 403) // a Director who is not on the list
	a.expect(decide(ben, both, "approve"), 200)
	if get(both)["status"] != "pending" {
		t.Fatal("one of the two is not enough")
	}
	a.expect(decide(ann, both, "approve"), 200)
	if get(both)["status"] != "approved" {
		t.Fatal("both approved")
	}
	// Whoever recorded it is not counted among those who must approve it.
	mine := spend(ann, "5000")
	if ap := approval(mine); ap["needed"] != float64(1) {
		t.Fatalf("the recorder cannot approve, so only the other is needed: %v", ap)
	}
	a.expect(decide(ann, mine, "approve"), 409)
	a.expect(decide(ben, mine, "approve"), 200)

	// Each approval is in the audit log, and so is the change of rule.
	votes, changes := 0, 0
	for _, x := range a.expect(a.call("GET", "/api/v1/audit-logs?limit=200", admin, nil), 200).Body["items"].([]any) {
		switch x.(map[string]any)["action"] {
		case "expense.vote":
			votes++
		case "approval.rules.change":
			changes++
		}
	}
	if votes != 3 || changes != 3 {
		t.Fatalf("audit: %d votes, %d rule changes", votes, changes)
	}

	// Back to the default.
	a.expect(setRules(admin, "expense"), 200)
	if rules := a.expect(a.call("GET", "/api/v1/approval-rules", ann, nil), 200).Body["items"].([]any); len(rules) != 0 {
		t.Fatalf("no rules set: %v", rules)
	}
}

// Cash out above the limit follows its own rule, separate from expenses.
func TestApprovalRulesCashOut(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	member := func(phone string) (string, string) {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "rule-pass-1",
			"roles": []any{map[string]any{"role_code": "finance_officer"}},
		}), 201)
		tok := a.token(phone, "rule-pass-1")
		me := a.expect(a.call("GET", "/api/v1/me", tok, nil), 200)
		return tok, me.Body["user"].(map[string]any)["id"].(string)
	}
	ann, _ := member("0788981101")
	ben, _ := member("0788981102")
	admin := f.adminTok

	a.expect(a.call("PUT", "/api/v1/expense-settings", admin, map[string]any{"approval_limit": "10000", "reason": "test"}), 200)
	a.expect(a.call("POST", "/api/v1/expense-categories", admin, map[string]any{"name": "Electricity", "treatment": "overhead"}), 201)
	var purpose string
	for _, x := range a.expect(a.call("GET", "/api/v1/cashbook/purposes", ann, nil), 200).Body["items"].([]any) {
		if m := x.(map[string]any); m["code"] == "6000" {
			purpose = m["id"].(string)
		}
	}
	a.expect(a.call("PUT", "/api/v1/approval-rules/cash_out", admin, map[string]any{"reason": "Policy",
		"bands": []any{map[string]any{"min_amount": "0", "required": 2, "require_all": false, "approver_ids": []string{}}}}), 200)

	out := a.expect(a.call("POST", "/api/v1/cashbook/entries", admin, map[string]any{"id": uuid.NewString(), "direction": "out",
		"money_account": "cash", "purpose_id": purpose, "amount": "50000", "entry_on": time.Now().UTC().Format("2006-01-02"), "reason": "Generator repair"}), 201).Body
	id := out["id"].(string)
	if ap := out["approval"].(map[string]any); ap["needed"] != float64(2) {
		t.Fatalf("cash out needs two: %v", ap)
	}
	decide := func(tok string) map[string]any {
		return a.expect(a.call("POST", "/api/v1/cashbook/entries/"+id+"/decision", tok, map[string]any{"decision": "approve"}), 200).Body
	}
	if r := decide(ann); r["status"] != "pending" {
		t.Fatalf("one is not enough: %v", r)
	}
	a.expect(a.call("POST", "/api/v1/cashbook/entries/"+id+"/decision", ann, map[string]any{"decision": "approve"}), 409)
	if r := decide(ben); r["status"] != "approved" {
		t.Fatalf("two approved it: %v", r)
	}
}
