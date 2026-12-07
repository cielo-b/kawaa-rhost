package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A loan comes into the books, is paid back in parts, shows to the regulator when overdue, and can be
// corrected.
func TestLoanRegister(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	id := uuid.NewString()
	loan := map[string]any{"id": id, "lender": "BK", "principal": "1000000", "interest_percent": "12.5",
		"received_on": "2026-01-10", "due_on": "2026-06-30", "money_account": "bank"}
	a.expect(a.call("POST", "/api/v1/loans", f.agentTok, loan), 403)
	a.expect(a.call("POST", "/api/v1/loans", f.adminTok, loan), 201)
	got := a.expect(a.call("POST", "/api/v1/loans", f.adminTok, loan), 201).Body // a retry adds nothing
	if got["status"] != "overdue" || got["outstanding"] != "1000000.00" {
		t.Fatalf("loan = %v", got)
	}
	if b := account(a, f.adminTok, "2300"); b["balance"] != "1000000.00" {
		t.Fatalf("owed in the books: %v", b)
	}
	pay := uuid.NewString()
	repay := func(id, principal, interest string) resp {
		return a.call("POST", "/api/v1/loans/"+got["id"].(string)+"/repayments", f.adminTok,
			map[string]any{"id": id, "principal": principal, "interest": interest, "method": "bank", "paid_on": "2026-07-01"})
	}
	a.expect(repay(uuid.NewString(), "2000000", ""), 422)
	after := a.expect(repay(pay, "400000", "25000"), 201).Body
	if after["outstanding"] != "600000.00" || after["interest_paid"] != "25000.00" {
		t.Fatalf("after = %v", after)
	}
	if b := account(a, f.adminTok, "5040"); b["balance"] != "25000.00" {
		t.Fatalf("interest is a cost: %v", b)
	}

	reg := regulatorOver(a, coop, "prices_finance")
	report := a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+coop+"/report", reg, nil), 200).Body
	list := report["finance"].(map[string]any)["loan_list"].([]any)
	warned := false
	for _, w := range report["warnings"].([]any) {
		m := w.(map[string]any)
		warned = warned || m["kind"] == "loans_overdue" && m["amount"] == "600000.00"
	}
	if len(list) != 1 || !warned {
		t.Fatalf("regulator: %v %v", list, report["warnings"])
	}

	reason := map[string]any{"reason": "typed wrongly"}
	a.expect(a.call("POST", "/api/v1/loans/"+id+"/cancel", f.adminTok, reason), 409) // repayments first
	a.expect(a.call("POST", "/api/v1/loan-repayments/"+pay+"/void", f.adminTok, reason), 200)
	a.expect(a.call("POST", "/api/v1/loans/"+id+"/cancel", f.adminTok, reason), 200)
	if b := account(a, f.adminTok, "2300"); b["balance"] != "0.00" {
		t.Fatalf("a cancelled loan leaves the books: %v", b)
	}
}
