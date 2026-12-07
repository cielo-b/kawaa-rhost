package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// The accountant's single place for money in and out, with the reason. Cash in is posted at once;
// cash out above the approval limit waits for somebody else; a wrong entry is reversed; and the
// statement agrees with the books.
func TestCashBook(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	member := func(phone, role string) string {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "cash-pass-1",
			"roles": []any{map[string]any{"role_code": role}},
		}), 201)
		return a.token(phone, "cash-pass-1")
	}
	accountant := member("0788960100", "finance_officer")
	auditor := member("0788960101", "auditor")
	clerk := member("0788960102", "expense_clerk")
	admin := f.adminTok

	today := time.Now().UTC().Format("2006-01-02")
	purposes := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, x := range a.expect(a.call("GET", "/api/v1/cashbook/purposes", accountant, nil), 200).Body["items"].([]any) {
			m := x.(map[string]any)
			out[m["code"].(string)] = m
		}
		return out
	}
	// Only the accountant records; an expense clerk has nothing to do with the cash book.
	a.expect(a.call("GET", "/api/v1/cashbook/purposes", clerk, nil), 403)
	a.expect(a.call("GET", "/api/v1/cashbook", clerk, nil), 403)
	a.expect(a.call("GET", "/api/v1/cashbook", auditor, nil), 200)

	// A category the administrator adds is something money can be spent on.
	a.expect(a.call("POST", "/api/v1/expense-categories", admin, map[string]any{"name": "Electricity", "treatment": "overhead"}), 201)
	p := purposes()
	for _, code := range []string{"1000", "1010", "1020", "2100", "2300", "3000", "4100", "4900", "6000"} {
		if p[code] == nil {
			t.Fatalf("account %s should be something an entry can be for: %v", code, p)
		}
	}
	// What a workflow keeps cannot be chosen: buyers, farmers, agents, float, stock, sales, labour.
	for _, code := range []string{"1100", "1200", "1300", "2000", "2200", "4000", "5000", "5010", "5020"} {
		if p[code] != nil {
			t.Fatalf("account %s belongs to a workflow and must not be offered: %v", code, p[code])
		}
	}
	id := func(code string) string { return p[code]["id"].(string) }

	record := func(tok string, extra map[string]any) resp {
		body := map[string]any{"id": uuid.NewString(), "direction": "in", "money_account": "bank", "purpose_id": id("4100"),
			"amount": "1000000", "entry_on": today, "reason": "Grant from the district", "reference": "GR-1"}
		for k, v := range extra {
			body[k] = v
		}
		return a.call("POST", "/api/v1/cashbook/entries", tok, body)
	}
	statement := func(account, query string) map[string]any {
		return a.expect(a.call("GET", "/api/v1/cashbook?account="+account+query, accountant, nil), 200).Body
	}

	// What is refused.
	a.expect(record(clerk, nil), 403)
	a.expect(record(auditor, nil), 403)
	a.expect(record(accountant, map[string]any{"amount": "0"}), 422)
	a.expect(record(accountant, map[string]any{"reason": ""}), 422)
	a.expect(record(accountant, map[string]any{"reason": "   "}), 422)
	a.expect(record(accountant, map[string]any{"direction": "sideways"}), 422)
	a.expect(record(accountant, map[string]any{"money_account": "wallet"}), 422)
	a.expect(record(accountant, map[string]any{"entry_on": "2999-01-01"}), 422)
	a.expect(record(accountant, map[string]any{"purpose_id": uuid.NewString()}), 422)
	a.expect(record(accountant, map[string]any{"purpose_id": id("1010")}), 422) // bank to bank
	// A purpose kept by a workflow is refused even if its id is known.
	var owedByBuyers string
	for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance", admin, nil), 200).Body["items"].([]any) {
		if m := x.(map[string]any); m["code"] == "1100" {
			owedByBuyers = m["id"].(string)
		}
	}
	a.expect(record(accountant, map[string]any{"purpose_id": owedByBuyers}), 422)

	// Cash in is posted at once, and a repeat of the same id records nothing more.
	grantID := uuid.NewString()
	grant := a.expect(record(accountant, map[string]any{"id": grantID}), 201).Body
	if grant["status"] != "approved" || grant["purpose_name"] != "Grants and donations" || grant["reason"] != "Grant from the district" {
		t.Fatalf("cash in is posted at once: %v", grant)
	}
	a.expect(record(accountant, map[string]any{"id": grantID}), 200)
	if s := statement("bank", ""); s["closing"] != "1000000.00" || s["total_in"] != "1000000.00" || len(s["lines"].([]any)) != 1 {
		t.Fatalf("one grant in the bank: %v", s)
	}
	capital := str(a.expect(record(accountant, map[string]any{"money_account": "cash", "purpose_id": id("3000"), "amount": "300000", "reason": "Opening cash"}), 201), "id")

	// With no limit set, cash out waits for somebody else.
	out := func(extra map[string]any) resp {
		body := map[string]any{"direction": "out", "money_account": "cash", "purpose_id": id("6000"), "amount": "5000", "reason": "Electricity bill"}
		for k, v := range extra {
			body[k] = v
		}
		return record(accountant, body)
	}
	bill := out(nil)
	billID := str(a.expect(bill, 201), "id")
	if bill.Body["status"] != "pending" {
		t.Fatalf("no limit set, so cash out waits: %v", bill.Body)
	}
	if s := statement("cash", ""); s["closing"] != "300000.00" {
		t.Fatalf("a waiting entry has not moved any money: %v", s)
	}
	decide := func(tok, entry, decision, reason string) resp {
		return a.call("POST", "/api/v1/cashbook/entries/"+entry+"/decision", tok, map[string]any{"decision": decision, "reason": reason})
	}
	a.expect(decide(accountant, billID, "approve", ""), 409) // never one's own
	a.expect(decide(clerk, billID, "approve", ""), 403)
	a.expect(decide(admin, billID, "reject", ""), 422)
	a.expect(decide(admin, billID, "approve", ""), 200)
	a.expect(decide(admin, billID, "approve", ""), 409)
	if s := statement("cash", ""); s["closing"] != "295000.00" || s["total_out"] != "5000.00" {
		t.Fatalf("5,000 left the cash box: %v", s)
	}

	// The administrator sets the limit: smaller cash out is posted at once.
	a.expect(a.call("PUT", "/api/v1/expense-settings", admin, map[string]any{"approval_limit": "10000", "reason": "small float"}), 200)
	if small := out(map[string]any{"amount": "8000", "money_account": "mobile_money", "reason": "Airtime for agents"}); small.Code != 201 || small.Body["status"] != "approved" {
		t.Fatalf("within the limit it is posted at once: %v", small.Body)
	}
	// Moving money between accounts is one entry: out of the bank, into the cash box.
	a.expect(out(map[string]any{"money_account": "bank", "purpose_id": id("1000"), "amount": "9000", "reason": "Cash for the office"}), 201)
	if s := statement("cash", ""); s["closing"] != "304000.00" {
		t.Fatalf("9,000 came into the cash box from the bank: %v", s)
	}

	// Paying a supplier: an expense bought on credit is owed, and cash out to Owed to suppliers clears it.
	categories := a.expect(a.call("GET", "/api/v1/expense-categories", admin, nil), 200).Body["items"].([]any)
	categoryID := categories[0].(map[string]any)["id"].(string)
	supplier := str(a.expect(a.call("POST", "/api/v1/expenses", admin, map[string]any{"id": uuid.NewString(), "category_id": categoryID, "amount": "20000",
		"incurred_on": today, "paid_from": "on_credit", "supplier": "REG"}), 201), "id")
	a.expect(a.call("POST", "/api/v1/expenses/"+supplier+"/decision", accountant, map[string]any{"decision": "approve"}), 200)
	if b := account(a, admin, "2100"); b["balance"] != "20000.00" {
		t.Fatalf("20,000 is owed to the supplier: %v", b)
	}
	pay := out(map[string]any{"money_account": "bank", "purpose_id": id("2100"), "amount": "20000", "reason": "Paid REG, invoice 118"})
	payID := str(a.expect(pay, 201), "id")
	if pay.Body["status"] != "pending" {
		t.Fatalf("20,000 is over the limit, so it waits: %v", pay.Body)
	}
	a.expect(decide(admin, payID, "approve", ""), 200)
	if b := account(a, admin, "2100"); b["balance"] != "0.00" {
		t.Fatalf("the supplier is paid: %v", b)
	}

	// A mistake is cancelled with a reason: the statement shows the entry and its reversal.
	cancel := func(tok, entry, reason string) resp {
		return a.call("POST", "/api/v1/cashbook/entries/"+entry+"/cancel", tok, map[string]any{"reason": reason})
	}
	a.expect(cancel(clerk, capital, "typo"), 403)
	a.expect(cancel(accountant, capital, ""), 422)
	if c := a.expect(cancel(accountant, capital, "Counted twice"), 200).Body; c["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", c)
	}
	a.expect(cancel(accountant, capital, "again"), 409)
	cash := statement("cash", "")
	if cash["closing"] != "4000.00" {
		t.Fatalf("300,000 cancelled leaves 4,000 in the cash box: %v", cash)
	}
	reversals := 0
	for _, l := range cash["lines"].([]any) {
		if m := l.(map[string]any); len(m["memo"].(string)) > 8 && m["memo"].(string)[:8] == "Reversal" {
			reversals++
		}
	}
	if reversals != 1 {
		t.Fatalf("the reversal is on the statement: %v", cash["lines"])
	}

	// The running balance ends where the closing balance says, and the statement agrees with the books.
	lines := cash["lines"].([]any)
	if last := lines[len(lines)-1].(map[string]any); last["balance"] != cash["closing"] {
		t.Fatalf("the running balance ends at the closing balance: %v", last)
	}
	for _, b := range cash["balances"].([]any) {
		m := b.(map[string]any)
		code := map[string]string{"cash": "1000", "bank": "1010", "mobile_money": "1020"}[m["money_account"].(string)]
		if acct := account(a, admin, code); acct["balance"] != m["balance"] {
			t.Fatalf("%s in the cash book is %v but the books say %v", code, m["balance"], acct["balance"])
		}
	}
	// A later period opens where the earlier one closed.
	tomorrow := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	if s := statement("cash", "&from="+tomorrow+"&to="+tomorrow); s["opening"] != cash["closing"] || len(s["lines"].([]any)) != 0 {
		t.Fatalf("a later period opens at the closing balance: %v", s)
	}
	a.expect(a.call("GET", "/api/v1/cashbook?account=wallet", accountant, nil), 422)

	// Everything together: nothing recorded to one account can be missed by looking at another.
	every := statement("all", "")
	sum := cents(cash["closing"].(string)) + cents(statement("bank", "")["closing"].(string)) + cents(statement("mobile_money", "")["closing"].(string))
	if cents(every["closing"].(string)) != sum {
		t.Fatalf("all accounts together close at the sum of the three: %v vs %d", every["closing"], sum)
	}
	seen := map[string]int{}
	for _, l := range every["lines"].([]any) {
		m := l.(map[string]any)
		acct := m["money_account"].(string)
		if acct != "cash" && acct != "bank" && acct != "mobile_money" {
			t.Fatalf("every line says which account it moved through: %v", m)
		}
		if m["memo"] == "Cash for the office" {
			seen[acct]++
		}
	}
	if seen["bank"] != 1 || seen["cash"] != 1 {
		t.Fatalf("a transfer shows twice, out of the bank and into the cash box: %v", seen)
	}
	if every["total_in"] == "0.00" || every["opening"] != "0.00" {
		t.Fatalf("the combined statement opens at nothing and has money coming in: %v", every)
	}
	for _, l := range statement("cash", "")["lines"].([]any) {
		if l.(map[string]any)["money_account"] != "cash" {
			t.Fatalf("a single account's lines all say which it is: %v", l)
		}
	}

	// The list of what was recorded, with the waiting ones first.
	entries := a.expect(a.call("GET", "/api/v1/cashbook/entries", accountant, nil), 200).Body["items"].([]any)
	if len(entries) != 6 {
		t.Fatalf("six entries were recorded: %d", len(entries))
	}
	if pending := a.expect(a.call("GET", "/api/v1/cashbook/entries?status=pending", accountant, nil), 200).Body["items"].([]any); len(pending) != 0 {
		t.Fatalf("nothing is waiting any more: %v", pending)
	}
	// Every entry balances, so the books as a whole do.
	var debits, credits int64
	for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance", admin, nil), 200).Body["items"].([]any) {
		debits += cents(x.(map[string]any)["debit"].(string))
		credits += cents(x.(map[string]any)["credit"].(string))
	}
	if debits != credits {
		t.Fatalf("the trial balance must balance: debits %d, credits %d", debits, credits)
	}
}
