package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func paymentTx(id string, at time.Time, payload map[string]any) map[string]any {
	return map[string]any{"client_transaction_id": id, "type": "farmer_payment", "device_recorded_at": at.UTC().Format(time.RFC3339Nano), "payload": payload}
}

// Collected today, paid tomorrow: the agent pays a farmer in cash for earlier
// unpaid deliveries, offline, and the server settles each delivery only once.
func TestFarmerCashPaymentAfterDelivery(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	issueFloat(a, f, "500000")
	now := time.Now()

	farmerID, otherFarmerID := uuid.NewString(), uuid.NewString()
	reg := func(id, name string) map[string]any {
		return map[string]any{"client_transaction_id": id, "type": "farmer_registration", "device_recorded_at": now.UTC().Format(time.RFC3339),
			"payload": map[string]any{"full_name": name, "home_facility_id": f.site1}}
	}
	d1, d2, cash, deferred, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	del := func(id, farmer, receipt string, extra map[string]any) map[string]any {
		p := map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmer, "receipt_number": receipt,
			"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}}}
		for k, v := range extra {
			p[k] = v
		}
		return deliveryTx(id, now, p)
	}
	res := f.push(a,
		reg(farmerID, "Alice Mukamana"), reg(otherFarmerID, "Jean Habimana"),
		del(d1, farmerID, "S1-D001-000001", nil), // 6,000 unpaid
		del(d2, farmerID, "S1-D001-000002", nil), // 6,000 unpaid
		del(cash, farmerID, "S1-D001-000003", map[string]any{"cash_paid_at_delivery": true, "cash_source": "cooperative_float"}),
		del(deferred, farmerID, "S1-D001-000004", map[string]any{"payment_terms": "deferred"}),
		del(other, otherFarmerID, "S1-D001-000005", nil),
	)
	for i, r := range res {
		if r["status"] != "accepted" {
			t.Fatalf("setup transaction %d not accepted: %v", i, r)
		}
	}

	// Next day the agent pays Alice for both unpaid deliveries.
	payID := uuid.NewString()
	pay := paymentTx(payID, now.Add(24*time.Hour), map[string]any{"facility_id": f.site1, "delivery_ids": []string{d1, d2},
		"cash_source": "cooperative_float", "device_amount": "12000"})
	res = f.push(a, pay)
	p := record(res[0])
	if res[0]["status"] != "accepted" || p["amount"] != "12000.00" || p["farmer_id"] != farmerID || len(p["items"].([]any)) != 2 {
		t.Fatalf("payment should settle both deliveries: %v", res[0])
	}
	// The books: four deliveries wait to be paid (three at 6,000 and the deferred one at 6,300, which
	// carries the deferred premium), 12,000 of it was paid in cash out of the float, and the delivery
	// paid at the scale came straight out of the float.
	if b := account(a, f.adminTok, "2000"); b["name"] != "Owed to farmers" || b["credit"] != "24300.00" || b["debit"] != "12000.00" || b["balance"] != "12300.00" {
		t.Fatalf("12,300 is still owed to farmers: %v", b)
	}
	if b := account(a, f.adminTok, "1300"); b["credit"] != "18000.00" {
		t.Fatalf("18,000 of float went to farmers: %v", b)
	}
	if again := f.push(a, pay); again[0]["status"] != "duplicate" {
		t.Fatalf("a retried payment must be idempotent: %v", again[0])
	}

	// What cannot be paid comes back with a reason the phone can show.
	newPay := func(ids ...string) map[string]any {
		return paymentTx(uuid.NewString(), now, map[string]any{"facility_id": f.site1, "delivery_ids": ids, "cash_source": "cooperative_float"})
	}
	res = f.push(a,
		newPay(d1),               // paid above (e.g. from another phone)
		newPay(cash),             // paid in cash at the scale
		newPay(deferred),         // the cooperative pays deferred deliveries
		newPay(uuid.NewString()), // never synced / rejected
		newPay(other, d2),        // two farmers in one payment
		newPay(other, other),     // the same delivery twice
	)
	want := []string{"already_paid", "already_paid", "deferred_delivery", "delivery_not_found", "mixed_farmers", "validation_failed"}
	for i, w := range want {
		if res[i]["status"] != "rejected" || res[i]["code"] != w {
			t.Fatalf("payment %d: want rejected %s, got %v", i, w, res[i])
		}
	}
	res = f.push(a, newPay(d2, other))
	if res[0]["code"] != "already_paid" {
		t.Fatalf("expected already_paid before mixed farmers is checked: %v", res[0])
	}

	// A delivery and its later payment can arrive in the same batch.
	d6 := uuid.NewString()
	res = f.push(a, del(d6, otherFarmerID, "S1-D001-000006", nil), newPay(other, d6))
	if res[0]["status"] != "accepted" || res[1]["status"] != "accepted" || record(res[1])["amount"] != "12000.00" {
		t.Fatalf("delivery then payment in one batch: %v", res)
	}

	// Mixing farmers is refused.
	d7, d8 := uuid.NewString(), uuid.NewString()
	f.push(a, del(d7, farmerID, "S1-D001-000007", nil), del(d8, otherFarmerID, "S1-D001-000008", nil))
	if res = f.push(a, newPay(d7, d8)); res[0]["code"] != "mixed_farmers" {
		t.Fatalf("expected mixed_farmers: %v", res[0])
	}

	// A cancelled delivery is not paid.
	a.expect(a.call("POST", "/api/v1/deliveries/"+d7+"/verify", f.adminTok, nil), 200)
	a.expect(a.call("POST", "/api/v1/deliveries/"+d7+"/reverse", f.adminTok, map[string]any{"reason": "weighed on wrong scale"}), 200)
	if res = f.push(a, newPay(d7)); res[0]["code"] != "delivery_cancelled" {
		t.Fatalf("expected delivery_cancelled: %v", res[0])
	}
	// The reversed delivery is taken back out of the books, so only the deferred delivery and the
	// last unpaid one are still owed.
	if b := account(a, f.adminTok, "2000"); b["credit"] != "42300.00" || b["debit"] != "30000.00" || b["balance"] != "12300.00" {
		t.Fatalf("a reversed delivery is no longer owed: %v", b)
	}
	if b := account(a, f.adminTok, "1200"); b["balance"] != "42300.00" {
		t.Fatalf("a reversed delivery is no longer stock: %v", b)
	}
}

// Partial payments: 10,000 today, the rest later. Money goes to the oldest
// delivery first and never beyond what is still owed.
func TestPartialFarmerCashPayments(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	issueFloat(a, f, "500000")
	now := time.Now()

	farmerID, d1, d2 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	reg := map[string]any{"client_transaction_id": farmerID, "type": "farmer_registration", "device_recorded_at": now.UTC().Format(time.RFC3339),
		"payload": map[string]any{"full_name": "Alice Mukamana", "home_facility_id": f.site1}}
	del := func(id, receipt string, at time.Time) map[string]any {
		return deliveryTx(id, at, map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID, "receipt_number": receipt,
			"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}}}) // 6,000 each
	}
	for i, r := range f.push(a, reg, del(d2, "S1-D001-000002", now.Add(time.Second)), del(d1, "S1-D001-000001", now)) {
		if r["status"] != "accepted" {
			t.Fatalf("setup transaction %d not accepted: %v", i, r)
		}
	}
	pay := func(amount string, ids ...string) map[string]any {
		p := map[string]any{"facility_id": f.site1, "delivery_ids": ids, "cash_source": "cooperative_float"}
		if amount != "" {
			p["amount"] = amount
		}
		return f.push(a, paymentTx(uuid.NewString(), now, p))[0]
	}
	parts := func(r map[string]any) map[string]string {
		out := map[string]string{}
		for _, it := range record(r)["items"].([]any) {
			m := it.(map[string]any)
			out[m["delivery_id"].(string)] = m["amount"].(string)
		}
		return out
	}

	// 4,000 for both: all of it goes to the older delivery.
	r := pay("4000", d2, d1)
	if r["status"] != "accepted" || record(r)["amount"] != "4000.00" || len(parts(r)) != 1 || parts(r)[d1] != "4000.00" {
		t.Fatalf("4,000 should go to the oldest delivery: %v", r)
	}
	// 5,000 more: 2,000 finishes the older one, 3,000 goes to the newer.
	r = pay("5000", d1, d2)
	if p := parts(r); r["status"] != "accepted" || p[d1] != "2000.00" || p[d2] != "3000.00" {
		t.Fatalf("5,000 should be split 2,000 / 3,000: %v", r)
	}
	// Only 3,000 is still owed.
	if r = pay("4000", d2); r["code"] != "amount_too_high" || r["details"].(map[string]any)["still_owed"] != "3000.00" {
		t.Fatalf("expected amount_too_high with 3,000 still owed: %v", r)
	}
	if r = pay("2.50", d2); r["code"] != "validation_failed" {
		t.Fatalf("RWF has no cents: %v", r)
	}
	if r = pay("0", d2); r["code"] != "validation_failed" {
		t.Fatalf("a zero payment is refused: %v", r)
	}
	if r = pay("1000", d1); r["code"] != "already_paid" {
		t.Fatalf("the older delivery is fully paid: %v", r)
	}
	// No amount: pays the rest.
	if r = pay("", d2); r["status"] != "accepted" || record(r)["amount"] != "3000.00" {
		t.Fatalf("an empty amount pays what is left: %v", r)
	}
	if r = pay("", d2); r["code"] != "already_paid" {
		t.Fatalf("nothing is left to pay: %v", r)
	}
	// 12,000 bought and 12,000 paid in cash, so the farmer is owed nothing.
	if b := account(a, f.adminTok, "2000"); b["credit"] != "12000.00" || b["debit"] != "12000.00" || b["balance"] != "0.00" {
		t.Fatalf("the farmer is paid in full: %v", b)
	}
}
