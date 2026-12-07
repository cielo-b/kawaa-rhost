package server_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// What the cooperative spends: anybody with the expense role records it, a limit set by the
// administrator decides which need approval, only an approved expense reaches the books, and a
// mistake is reversed rather than deleted.
func TestExpenses(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	member := func(phone, role string, site any) string {
		r := map[string]any{"role_code": role}
		if site != nil {
			r["facility_id"] = site
		}
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "expense-pass-1", "roles": []any{r},
		}), 201)
		return a.token(phone, "expense-pass-1")
	}
	clerk := member("0788950100", "expense_clerk", f.site1)
	otherClerk := member("0788950101", "expense_clerk", f.site2)
	accountant := member("0788950102", "finance_officer", nil)
	auditor := member("0788950103", "auditor", nil)
	staff := member("0788950104", "washing_station_staff", f.site1) // holds no expense permission

	category := func(tok, name, treatment string) resp {
		return a.call("POST", "/api/v1/expense-categories", tok, map[string]any{"name": name, "treatment": treatment})
	}
	a.expect(category(clerk, "Electricity", "overhead"), 403)
	a.expect(category(accountant, "Electricity", "overhead"), 403) // categories are the administrator's
	power := str(a.expect(category(f.adminTok, "Electricity", "overhead"), 201), "id")
	sacks := str(a.expect(category(f.adminTok, "Sacks", "cost_of_coffee"), 201), "id")
	a.expect(category(f.adminTok, "electricity", "overhead"), 409)
	a.expect(category(f.adminTok, "Odd", "gift"), 422)
	if cats := a.expect(a.call("GET", "/api/v1/expense-categories", clerk, nil), 200).Body["items"].([]any); len(cats) != 2 {
		t.Fatalf("the clerk may choose from two categories: %v", cats)
	}

	spend := func(tok string, extra map[string]any) resp {
		body := map[string]any{"id": uuid.NewString(), "facility_id": f.site1, "category_id": power, "amount": "5000",
			"incurred_on": time.Now().Format("2006-01-02"), "paid_from": "cash", "supplier": "REG", "receipt_no": "R-1"}
		for k, v := range extra {
			body[k] = v
		}
		return a.call("POST", "/api/v1/expenses", tok, body)
	}
	decide := func(tok, id, decision, reason string) resp {
		return a.call("POST", "/api/v1/expenses/"+id+"/decision", tok, map[string]any{"decision": decision, "reason": reason})
	}
	balance := func(code string) map[string]any {
		for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance", accountant, nil), 200).Body["items"].([]any) {
			if m := x.(map[string]any); m["code"] == code {
				return m
			}
		}
		t.Fatalf("no account %s", code)
		return nil
	}

	// With no limit set, every expense waits for somebody else.
	if s := a.expect(a.call("GET", "/api/v1/expense-settings", clerk, nil), 200).Body; s["approval_limit"] != nil {
		t.Fatalf("no limit until the administrator sets one: %v", s)
	}
	a.expect(spend(clerk, map[string]any{"amount": "0"}), 422)
	a.expect(spend(clerk, map[string]any{"paid_from": "barter"}), 422)
	a.expect(spend(clerk, map[string]any{"category_id": uuid.NewString()}), 422)
	a.expect(spend(clerk, map[string]any{"facility_id": f.site2}), 403) // not their site
	a.expect(spend(clerk, map[string]any{"facility_id": nil}), 403)     // the whole cooperative is not theirs to spend for
	a.expect(spend(auditor, nil), 403)                                  // seeing is not recording
	a.expect(spend(clerk, map[string]any{"incurred_on": "2999-01-01"}), 422)
	firstID := uuid.NewString()
	first := a.expect(spend(clerk, map[string]any{"id": firstID}), 201).Body
	if first["status"] != "pending" || first["category_name"] != "Electricity" || first["amount"] != "5000.00" {
		t.Fatalf("waits for approval: %v", first)
	}
	if again := a.expect(spend(clerk, map[string]any{"id": firstID}), 200).Body; again["id"] != firstID {
		t.Fatalf("a repeat is the same expense: %v", again)
	}
	if b := balance("1000"); b["credit"] != "0.00" {
		t.Fatalf("nothing is posted until it is approved: %v", b)
	}
	a.expect(decide(clerk, firstID, "approve", ""), 403)
	a.expect(decide(accountant, firstID, "reject", ""), 422) // a rejection says why
	a.expect(decide(accountant, firstID, "approve", ""), 200)
	a.expect(decide(accountant, firstID, "approve", ""), 409)
	if b := balance("1000"); b["credit"] != "5000.00" || b["balance"] != "-5000.00" {
		t.Fatalf("cash went down by 5000: %v", b)
	}
	if b := balance("6000"); b["name"] != "Electricity" || b["debit"] != "5000.00" || b["balance"] != "5000.00" {
		t.Fatalf("5000 of electricity: %v", b)
	}

	// The administrator sets the limit, and says why. Only they can.
	limit := func(tok string, v any) resp {
		return a.call("PUT", "/api/v1/expense-settings", tok, map[string]any{"approval_limit": v, "reason": "Station float is small"})
	}
	a.expect(limit(clerk, "10000"), 403)
	a.expect(limit(accountant, "10000"), 403)
	a.expect(limit(f.adminTok, "ten"), 422)
	a.expect(a.call("PUT", "/api/v1/expense-settings", f.adminTok, map[string]any{"approval_limit": "10000"}), 422) // a reason
	if s := a.expect(limit(f.adminTok, "10000"), 200).Body; s["approval_limit"] != "10000.00" {
		t.Fatalf("limit set: %v", s)
	}
	small := a.expect(spend(clerk, map[string]any{"amount": "8000", "paid_from": "bank", "category_id": sacks}), 201).Body
	if small["status"] != "approved" || small["decided_by"] != nil {
		t.Fatalf("within the limit: approved at once, by nobody: %v", small)
	}
	if b := balance("1010"); b["credit"] != "8000.00" {
		t.Fatalf("paid from the bank: %v", b)
	}
	if b := balance("5100"); b["kind"] != "cost" || b["debit"] != "8000.00" {
		t.Fatalf("sacks are a cost of the coffee: %v", b)
	}
	large := str(a.expect(spend(clerk, map[string]any{"amount": "10000.01", "paid_from": "on_credit"}), 201), "id")
	if got := a.expect(a.call("GET", "/api/v1/expenses?status=pending", accountant, nil), 200).Body["items"].([]any); len(got) != 1 {
		t.Fatalf("one waiting: %v", got)
	}

	// Nobody decides what they recorded themselves.
	own := str(a.expect(spend(accountant, map[string]any{"facility_id": nil, "amount": "20000"}), 201), "id")
	a.expect(decide(accountant, own, "approve", ""), 409)
	a.expect(decide(f.adminTok, own, "approve", ""), 200)
	a.expect(decide(accountant, large, "approve", ""), 200)
	if b := balance("2100"); b["credit"] != "10000.01" || b["balance"] != "10000.01" {
		t.Fatalf("bought on credit, so owed to the supplier: %v", b)
	}
	rejected := str(a.expect(spend(clerk, map[string]any{"amount": "99999"}), 201), "id")
	if r := a.expect(decide(accountant, rejected, "reject", "Not for the station"), 200).Body; r["status"] != "rejected" || r["decision_reason"] != "Not for the station" {
		t.Fatalf("rejected with a reason: %v", r)
	}

	// Who sees what: a station sees its own, the accountant sees all, nobody else's.
	count := func(tok, q string) int {
		return len(a.expect(a.call("GET", "/api/v1/expenses"+q, tok, nil), 200).Body["items"].([]any))
	}
	if count(clerk, "") != 4 || count(otherClerk, "") != 0 || count(accountant, "") != 5 || count(auditor, "") != 5 {
		t.Fatalf("visibility: clerk=%d other=%d accountant=%d auditor=%d", count(clerk, ""), count(otherClerk, ""), count(accountant, ""), count(auditor, ""))
	}
	a.expect(a.call("GET", "/api/v1/expenses?facility_id="+f.site1, otherClerk, nil), 403)
	a.expect(a.call("GET", "/api/v1/expenses", staff, nil), 403)

	// A mistake is cancelled with a reason: the books show the entry and its reversal.
	cancel := func(tok, id, reason string) resp {
		return a.call("POST", "/api/v1/expenses/"+id+"/cancel", tok, map[string]any{"reason": reason})
	}
	a.expect(cancel(clerk, firstID, "typo"), 403)
	a.expect(cancel(accountant, firstID, ""), 422)
	if c := a.expect(cancel(accountant, firstID, "Wrong station"), 200).Body; c["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", c)
	}
	a.expect(cancel(accountant, firstID, "again"), 409)
	if b := balance("6000"); b["debit"] != "35000.01" || b["credit"] != "5000.00" || b["balance"] != "30000.01" {
		t.Fatalf("the 5000 is reversed (both entries stay) and 30000.01 of electricity remains: %v", b)
	}
	// Books balance: debits equal credits across every account.
	var d, c int64
	for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance", accountant, nil), 200).Body["items"].([]any) {
		m := x.(map[string]any)
		d += cents(m["debit"].(string))
		c += cents(m["credit"].(string))
	}
	if d != c || d == 0 {
		t.Fatalf("the trial balance must balance: debits %d, credits %d", d, c)
	}
	a.expect(a.call("GET", "/api/v1/ledger/trial-balance", clerk, nil), 403)

	// The journal: every entry with the accounts it debited and credited, newest first, read-only.
	journal := func(tok, query string) map[string]any {
		return a.expect(a.call("GET", "/api/v1/ledger/journal"+query, tok, nil), 200).Body
	}
	a.expect(a.call("GET", "/api/v1/ledger/journal", clerk, nil), 403)
	a.expect(a.call("GET", "/api/v1/ledger/journal", auditor, nil), 200) // the auditor may read the books
	all := journal(accountant, "")["items"].([]any)
	if len(all) == 0 {
		t.Fatal("the journal holds the entries that were posted")
	}
	var reversal, original map[string]any
	for i, x := range all {
		e := x.(map[string]any)
		var debit, credit int64
		for _, l := range e["lines"].([]any) {
			debit += cents(l.(map[string]any)["debit"].(string))
			credit += cents(l.(map[string]any)["credit"].(string))
		}
		if debit != credit || debit != cents(e["amount"].(string)) || len(e["lines"].([]any)) < 2 {
			t.Fatalf("every entry balances and says how much it was for: %v", e)
		}
		if i > 0 && e["date"].(string) > all[i-1].(map[string]any)["date"].(string) {
			t.Fatalf("newest first: %v after %v", e["date"], all[i-1].(map[string]any)["date"])
		}
		if e["reversal_of"] != nil {
			reversal = e
		}
		if e["reversed"] == true {
			original = e
		}
	}
	if reversal == nil || original == nil || reversal["reversal_of"] != original["id"] {
		t.Fatalf("the cancelled expense and its reversal are both there, each pointing at the other: %v / %v", original, reversal)
	}
	var electricity string
	for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance", accountant, nil), 200).Body["items"].([]any) {
		if m := x.(map[string]any); m["code"] == "6000" {
			electricity = m["id"].(string)
		}
	}
	for _, x := range journal(accountant, "?account_id="+electricity)["items"].([]any) {
		touches := false
		for _, l := range x.(map[string]any)["lines"].([]any) {
			if l.(map[string]any)["account_id"] == electricity {
				touches = true
			}
		}
		if !touches {
			t.Fatalf("filtering by an account leaves only the entries that touch it: %v", x)
		}
	}
	if only := journal(accountant, "?source=expense")["items"].([]any); len(only) != len(all) {
		t.Fatalf("every entry here came from an expense: %d of %d", len(only), len(all))
	}
	if none := journal(accountant, "?source=labour_payment")["items"].([]any); len(none) != 0 {
		t.Fatalf("no labour was paid: %v", none)
	}
	if found := journal(accountant, "?search=reversal")["items"].([]any); len(found) != 1 {
		t.Fatalf("searching the wording finds the reversal: %v", found)
	}
	a.expect(a.call("GET", "/api/v1/ledger/journal?account_id=not-an-id", accountant, nil), 422)

	// A retired category cannot be chosen again.
	a.expect(a.call("PATCH", "/api/v1/expense-categories/"+sacks, f.adminTok, map[string]any{"active": false}), 200)
	a.expect(spend(clerk, map[string]any{"category_id": sacks}), 422)
}

// cents reads "5000.00" as 500000.
func cents(s string) int64 {
	n, _ := strconv.ParseInt(strings.ReplaceAll(s, ".", ""), 10, 64)
	return n
}

// account reads one account of the trial balance, as somebody who may see the books.
func account(a *api, tok, code string) map[string]any {
	a.t.Helper()
	// A few days ahead, because tests date some things tomorrow.
	to := time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02")
	for _, x := range a.expect(a.call("GET", "/api/v1/ledger/trial-balance?to="+to, tok, nil), 200).Body["items"].([]any) {
		if m := x.(map[string]any); m["code"] == code {
			return m
		}
	}
	a.t.Fatalf("no account %s", code)
	return nil
}

// A cooperative does not have to start with an empty list of kinds of expense: the Director can add
// the usual ones in one go. It adds only what is missing, leaves a kind the Director already made as
// it was, and is safe to ask twice.
func TestStarterKindsOfExpense(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	member := func(phone, role string, site any) string {
		r := map[string]any{"role_code": role}
		if site != nil {
			r["facility_id"] = site
		}
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "expense-pass-1", "roles": []any{r},
		}), 201)
		return a.token(phone, "expense-pass-1")
	}
	clerk := member("0788970100", "expense_clerk", f.site1)
	accountant := member("0788970101", "finance_officer", nil)
	starter := func(tok string) resp { return a.call("POST", "/api/v1/expense-categories/starter", tok, nil) }
	kinds := func(tok string) []any {
		return a.expect(a.call("GET", "/api/v1/expense-categories", tok, nil), 200).Body["items"].([]any)
	}

	// A new cooperative has none, and only a Director adds the usual ones.
	if n := len(kinds(clerk)); n != 0 {
		t.Fatalf("a new cooperative starts with no kinds of expense: %d", n)
	}
	a.expect(starter(clerk), 403)
	a.expect(starter(accountant), 403)

	// The Director already made one of their own, in different capitals and a different kind.
	a.expect(a.call("POST", "/api/v1/expense-categories", f.adminTok, map[string]any{"name": "ELECTRICITY AND WATER", "treatment": "cost_of_coffee"}), 201)
	added := a.expect(starter(f.adminTok), 200).Body["items"].([]any)
	want := 17 - 1 // the starter set, less the one the Director already has
	if len(added) != want {
		t.Fatalf("every usual kind but the one already there is added: %d, want %d", len(added), want)
	}
	byName := map[string]map[string]any{}
	for _, x := range added {
		m := x.(map[string]any)
		byName[m["name"].(string)] = m
	}
	if byName["Electricity and water"] != nil {
		t.Fatal("a kind the Director already made is left alone, whatever its capitals")
	}
	fuel, sacks := byName["Fuel: delivering coffee to buyers"], byName["Sacks and packaging"]
	if fuel == nil || fuel["treatment"] != "overhead" || fuel["active"] != true || !strings.HasPrefix(fuel["account_code"].(string), "6") {
		t.Fatalf("fuel for delivering coffee is an overhead with its own expense account: %v", fuel)
	}
	if sacks == nil || sacks["treatment"] != "cost_of_coffee" || !strings.HasPrefix(sacks["account_code"].(string), "51") {
		t.Fatalf("sacks go into the cost of the coffee, on a cost account: %v", sacks)
	}
	// The Director's own is still what they made it.
	own := map[string]any{}
	for _, x := range kinds(f.adminTok) {
		if m := x.(map[string]any); strings.EqualFold(m["name"].(string), "Electricity and water") {
			own = m
		}
	}
	if own["name"] != "ELECTRICITY AND WATER" || own["treatment"] != "cost_of_coffee" {
		t.Fatalf("the Director's own kind is unchanged: %v", own)
	}

	// Asking again adds nothing, and nobody ends up with two of a kind or two on one account.
	if again := a.expect(starter(f.adminTok), 200).Body["items"].([]any); len(again) != 0 {
		t.Fatalf("asking twice adds nothing: %v", again)
	}
	all := kinds(clerk)
	names, codes := map[string]bool{}, map[string]bool{}
	for _, x := range all {
		m := x.(map[string]any)
		n, c := strings.ToLower(m["name"].(string)), m["account_code"].(string)
		if names[n] || codes[c] {
			t.Fatalf("a name or an account is used twice: %v", m)
		}
		names[n], codes[c] = true, true
	}
	if len(all) != 17 {
		t.Fatalf("the usual seventeen: %d", len(all))
	}

	// They work: the clerk records fuel for a delivery and the books show it on its own account.
	today := time.Now().Format("2006-01-02")
	a.expect(a.call("PUT", "/api/v1/expense-settings", f.adminTok, map[string]any{"approval_limit": "50000", "reason": "test"}), 200)
	spent := a.expect(a.call("POST", "/api/v1/expenses", clerk, map[string]any{"id": uuid.NewString(), "facility_id": f.site1,
		"category_id": fuel["id"], "amount": "28000", "incurred_on": today, "paid_from": "cash", "supplier": "Total"}), 201).Body
	if spent["status"] != "approved" || spent["category_name"] != "Fuel: delivering coffee to buyers" {
		t.Fatalf("recorded against the starter kind: %v", spent)
	}
	if b := account(a, f.adminTok, fuel["account_code"].(string)); b["name"] != "Fuel: delivering coffee to buyers" || b["debit"] != "28000.00" {
		t.Fatalf("fuel is on its own account: %v", b)
	}
}
