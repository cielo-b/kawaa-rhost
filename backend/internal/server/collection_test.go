package server_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type field struct {
	adminTok, finTok, agentTok string
	site1, site2               string
	session                    string
	gradeA, gradeB             string
	priceA, priceB             string // approved paid_now prices at Site 1
	deviceID                   string
}

// fieldSetup: a cooperative with two open sites, approved prices at Site 1 and
// a field agent at Site 1 with a registered phone.
func fieldSetup(a *api) field {
	a.t.Helper()
	var f field
	f.adminTok, f.site1, f.site2 = coop(a, "COOP-A", "admin-a@kawaa.test")
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"email": "finance@kawaa.test", "full_name": "Finance", "password": "finance-pass-1",
		"roles": []any{map[string]any{"role_code": "finance_manager"}},
	}), 201)
	f.finTok = a.token("finance@kawaa.test", "finance-pass-1")
	arabica := str(a.expect(a.call("POST", "/api/v1/coffee-types", f.adminTok, map[string]any{"code": "ARABICA", "name": "Arabica"}), 201), "id")
	f.gradeA = str(a.expect(a.call("POST", "/api/v1/grades", f.adminTok, map[string]any{"coffee_type_id": arabica, "coffee_form": "cherry", "code": "A", "name": "A"}), 201), "id")
	f.gradeB = str(a.expect(a.call("POST", "/api/v1/grades", f.adminTok, map[string]any{"coffee_type_id": arabica, "coffee_form": "cherry", "code": "B", "name": "B"}), 201), "id")
	f.session = str(a.expect(a.call("POST", "/api/v1/sessions", f.adminTok, map[string]any{
		"code": "2026-A", "name": "Season A", "starts_on": "2026-03-01", "ends_on": "2026-07-31", "facility_ids": []string{f.site1, f.site2},
	}), 201), "id")
	a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/open", f.adminTok, nil), 200)
	proposed := a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/prices", f.adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeA, "price_per_kg": "600"},
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeB, "price_per_kg": "450"},
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeA, "payment_terms": "deferred", "price_per_kg": "630", "deferred_due_days": 60},
	}}), 201)
	a.expect(a.call("POST", "/api/v1/prices/approve", f.finTok, map[string]any{"ids": idsOf(proposed)}), 200)
	for _, it := range items(proposed) {
		p := it.(map[string]any)
		if p["payment_terms"] != "paid_now" {
			continue
		}
		switch p["grade_id"] {
		case f.gradeA:
			f.priceA = p["id"].(string)
		case f.gradeB:
			f.priceB = p["id"].(string)
		}
	}
	a.expect(a.call("POST", "/api/v1/agents", f.adminTok, map[string]any{
		"user": map[string]any{"phone": "0788300400", "full_name": "Agent One", "password": "agent-pass-1"}, "facility_ids": []string{f.site1},
	}), 201)
	f.agentTok = a.token("0788300400", "agent-pass-1")
	f.deviceID = uuid.NewString()
	dev := a.expect(a.call("POST", "/api/v1/devices/register", f.agentTok, map[string]any{"device_id": f.deviceID, "platform": "android", "app_version": "0.1.0"}), 200)
	if str(dev, "device_code") != "D001" {
		a.t.Fatalf("unexpected device: %s", dev.Raw)
	}
	return f
}

func (f field) push(a *api, txs ...map[string]any) []map[string]any {
	a.t.Helper()
	r := a.expect(a.call("POST", "/api/v1/sync/push", f.agentTok, map[string]any{"device_id": f.deviceID, "transactions": txs}), 200)
	var out []map[string]any
	for _, x := range r.Body["results"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func deliveryTx(id string, at time.Time, payload map[string]any) map[string]any {
	return map[string]any{"client_transaction_id": id, "type": "coffee_delivery", "device_recorded_at": at.UTC().Format(time.RFC3339Nano), "payload": payload}
}

func record(r map[string]any) map[string]any { m, _ := r["record"].(map[string]any); return m }

// pullAll pulls until has_more is false and merges the pages.
func pullAll(a *api, tok, deviceID, cursor string, limit int) (changes map[string][]map[string]any, next string, reset bool, pages int) {
	a.t.Helper()
	changes = map[string][]map[string]any{}
	for {
		q := url.Values{"device_id": {deviceID}, "limit": {itoa(limit)}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		r := a.expect(a.call("GET", "/api/v1/sync/pull?"+q.Encode(), tok, nil), 200)
		pages++
		if pages == 1 {
			reset = r.Body["reset"] == true
		}
		for name, rows := range r.Body["changes"].(map[string]any) {
			for _, row := range rows.([]any) {
				changes[name] = append(changes[name], row.(map[string]any))
			}
		}
		cursor = str(r, "next_cursor")
		if r.Body["has_more"] != true {
			return changes, cursor, reset, pages
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestOfflineCollectionPushAndReview(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	issueFloat(a, f, "500000")
	now := time.Now()

	// A farmer registered offline and their delivery, pushed together.
	farmerID, deliveryID := uuid.NewString(), uuid.NewString()
	reg := map[string]any{"client_transaction_id": farmerID, "type": "farmer_registration", "device_recorded_at": now.UTC().Format(time.RFC3339),
		"payload": map[string]any{"full_name": "Alice Mukamana", "home_facility_id": f.site1, "phone": "0788555666"}}
	del := deliveryTx(deliveryID, now, map[string]any{
		"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID, "receipt_number": "S1-D001-000001",
		"cash_paid_at_delivery": true, "cash_source": "cooperative_float", "device_total_amount": "40500",
		"location": map[string]any{"lat": -1.43, "lng": 29.59},
		"lines": []any{
			map[string]any{"grade_id": f.gradeA, "gross_kg": "62.5", "tare_kg": "2.5", "sacks": 2, "price_id": f.priceA},
			map[string]any{"grade_id": f.gradeB, "gross_kg": "10", "price_id": f.priceB},
		},
	})
	res := f.push(a, reg, del)
	if res[0]["status"] != "accepted" || res[1]["status"] != "accepted" {
		t.Fatalf("both should be accepted: %v", res)
	}
	d := record(res[1])
	if d["total_amount"] != "40500.00" || d["total_net_kg"] != "70.000" || d["status"] != "recorded" || len(d["review_reasons"].([]any)) != 0 {
		t.Fatalf("unexpected delivery: %v", d)
	}
	if lines := d["lines"].([]any); lines[0].(map[string]any)["net_kg"] != "60.000" || lines[0].(map[string]any)["subtotal"] != "36000.00" {
		t.Fatalf("unexpected line: %v", lines[0])
	}

	// The same batch again (the response was lost): nothing is duplicated.
	again := f.push(a, reg, del)
	if again[0]["status"] != "duplicate" || again[1]["status"] != "duplicate" {
		t.Fatalf("a retried batch must be idempotent: %v", again)
	}

	// The price changes while the phone is offline.
	beforeChange := time.Now()
	time.Sleep(20 * time.Millisecond)
	v2 := idsOf(a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/prices", f.adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeA, "price_per_kg": "650"}}}), 201))
	a.expect(a.call("POST", "/api/v1/prices/approve", f.finTok, map[string]any{"ids": v2}), 200)

	line := func(price string) []any {
		l := map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}
		if price != "" {
			l["price_id"] = price
		}
		return []any{l}
	}
	res = f.push(a,
		// Recorded before the change: the old price is right, nothing to review.
		deliveryTx(uuid.NewString(), beforeChange, map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000002", "device_total_amount": "6000", "lines": line(f.priceA)}),
		// Recorded after the change with the stale price: accepted at the new price, flagged.
		deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000003", "device_total_amount": "6000", "lines": line(f.priceA)}),
	)
	if r := record(res[0]); res[0]["status"] != "accepted" || r["total_amount"] != "6000.00" || len(r["review_reasons"].([]any)) != 0 {
		t.Fatalf("pre-change delivery keeps the old price: %v", res[0])
	}
	flagged := record(res[1])
	reasons, _ := json.Marshal(flagged["review_reasons"])
	if flagged["total_amount"] != "6500.00" || !strings.Contains(string(reasons), "price_mismatch") || !strings.Contains(string(reasons), "amount_mismatch") {
		t.Fatalf("stale price should be flagged: %v", flagged)
	}

	// Rejections come back per transaction; the rest of the batch still succeeds.
	ok := uuid.NewString()
	res = f.push(a,
		deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site2, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000004", "lines": line(f.priceA)}),
		deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000005", "payment_terms": "deferred", "lines": []any{map[string]any{"grade_id": f.gradeB, "gross_kg": "5"}}}),
		deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000001", "lines": line(f.priceA)}),
		deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": uuid.NewString(),
			"receipt_number": "S1-D001-000006", "lines": line(f.priceA)}),
		deliveryTx(uuid.NewString(), time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000007", "lines": line(f.priceA), "unexpected": true}),
		deliveryTx(ok, time.Now(), map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000008", "lines": line("")}),
	)
	want := []string{"not_assigned_to_site", "no_approved_price", "receipt_number_taken", "farmer_not_found", "invalid_body", ""}
	for i, w := range want {
		if w == "" {
			if res[i]["status"] != "accepted" {
				t.Fatalf("transaction %d should be accepted: %v", i, res[i])
			}
			continue
		}
		if res[i]["status"] != "rejected" || res[i]["code"] != w {
			t.Fatalf("transaction %d: want rejected %s, got %v", i, w, res[i])
		}
	}

	// Site 1 closes. A delivery recorded before closing, synced after, waits for a decision.
	recordedBeforeClose := time.Now()
	time.Sleep(20 * time.Millisecond)
	a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/sites/"+f.site1+"/close", f.adminTok, nil), 200)
	late := f.push(a, deliveryTx(uuid.NewString(), recordedBeforeClose, map[string]any{"session_id": f.session, "facility_id": f.site1,
		"farmer_id": farmerID, "receipt_number": "S1-D001-000009", "lines": line("")}))
	lateRec := record(late[0])
	if late[0]["status"] != "accepted" || lateRec["status"] != "late_pending" || !strings.Contains(late[0]["record"].(map[string]any)["review_reasons"].([]any)[0].(string), "synced_after_closing") {
		t.Fatalf("expected late_pending synced_after_closing: %v", late[0])
	}
	lateID := lateRec["id"].(string)
	// A late delivery is not bought coffee until somebody accepts it, so the books leave it out.
	stockBefore := cents(account(a, f.adminTok, "1200")["balance"].(string))

	// Review queue, decisions, verification and reversal.
	queue := items(a.expect(a.call("GET", "/api/v1/deliveries?needs_review=true", f.adminTok, nil), 200))
	if len(queue) != 2 {
		t.Fatalf("review queue should hold the flagged and the late delivery, has %d", len(queue))
	}
	a.expect(a.call("POST", "/api/v1/deliveries/"+lateID+"/late-decision", f.agentTok, map[string]any{"decision": "accept", "reason": "ok"}), 403)
	a.expect(a.call("POST", "/api/v1/deliveries/"+lateID+"/late-decision", f.adminTok, map[string]any{"decision": "accept", "reason": "phone was out of network"}), 200)
	if got := cents(account(a, f.adminTok, "1200")["balance"].(string)); got-stockBefore != cents(lateRec["total_amount"].(string)) || stockBefore == got {
		t.Fatalf("accepting the late delivery brings it into the books: %d -> %d, delivery %v", stockBefore, got, lateRec["total_amount"])
	}
	flaggedID := flagged["id"].(string)
	if r := a.expect(a.call("POST", "/api/v1/deliveries/"+flaggedID+"/verify", f.adminTok, map[string]any{}), 409); str(r, "code") != "review_acknowledgement_required" {
		t.Fatalf("expected review_acknowledgement_required: %s", r.Raw)
	}
	a.expect(a.call("POST", "/api/v1/deliveries/"+flaggedID+"/verify", f.adminTok, map[string]any{"acknowledge_review": true}), 200)
	a.expect(a.call("POST", "/api/v1/deliveries/"+deliveryID+"/verify", f.adminTok, nil), 200)
	a.expect(a.call("POST", "/api/v1/deliveries/"+deliveryID+"/reverse", f.adminTok, map[string]any{"reason": "x"}), 422)
	rev := a.expect(a.call("POST", "/api/v1/deliveries/"+deliveryID+"/reverse", f.adminTok, map[string]any{"reason": "weighed on wrong scale"}), 200)
	if str(rev, "status") != "reversed" {
		t.Fatalf("expected reversed: %s", rev.Raw)
	}

	// A web delivery gets a server receipt number; its recorder cannot verify it.
	a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/sites/"+f.site1+"/reopen", f.adminTok, map[string]any{"reason": "more deliveries"}), 200)
	web := a.expect(a.call("POST", "/api/v1/deliveries", f.adminTok, map[string]any{"session_id": f.session, "facility_id": f.site1,
		"farmer_id": farmerID, "lines": line("")}), 201)
	if str(web, "receipt_number") != "S1-W000001" {
		t.Fatalf("unexpected web receipt: %s", web.Raw)
	}
	a.expect(a.call("POST", "/api/v1/deliveries/"+str(web, "id")+"/verify", f.adminTok, nil), 403)

	// The agent sees Site 1 deliveries but not another cooperative's.
	if n := len(items(a.expect(a.call("GET", "/api/v1/deliveries?facility_id="+f.site1, f.agentTok, nil), 200))); n < 5 {
		t.Fatalf("agent should see Site 1 deliveries, saw %d", n)
	}
	otherTok, _, _ := coop(a, "COOP-B", "admin-b@kawaa.test")
	a.expect(a.call("GET", "/api/v1/deliveries/"+deliveryID, otherTok, nil), 404)

	// A revoked phone can no longer sync.
	devices := items(a.expect(a.call("GET", "/api/v1/devices", f.adminTok, nil), 200))
	a.expect(a.call("POST", "/api/v1/devices/"+devices[0].(map[string]any)["id"].(string)+"/revoke", f.adminTok, nil), 200)
	if r := a.expect(a.call("POST", "/api/v1/sync/push", f.agentTok, map[string]any{"device_id": f.deviceID, "transactions": []any{reg}}), 403); str(r, "code") != "device_revoked" {
		t.Fatalf("expected device_revoked: %s", r.Raw)
	}
}

func TestSyncPull(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Jean Site One", "home_facility_id": f.site1, "national_id": "1199080012345678"}), 201)
	a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Paul Site Two", "home_facility_id": f.site2}), 201)

	// First sync: a full snapshot of the agent's site only.
	snap, cursor, reset, _ := pullAll(a, f.agentTok, f.deviceID, "", 1000)
	if !reset {
		t.Fatal("first pull must be a reset")
	}
	if len(snap["facilities"]) != 1 || snap["facilities"][0]["id"] != f.site1 {
		t.Fatalf("only Site 1 should be sent: %v", snap["facilities"])
	}
	if len(snap["farmers"]) != 1 || snap["farmers"][0]["full_name"] != "Jean Site One" || snap["farmers"][0]["national_id_masked"] != "****5678" {
		t.Fatalf("only Site 1 farmers, without the full national ID: %v", snap["farmers"])
	}
	if len(snap["prices"]) != 3 || len(snap["grades"]) != 2 || len(snap["sessions"]) != 1 {
		t.Fatalf("unexpected snapshot: prices %d grades %d sessions %d", len(snap["prices"]), len(snap["grades"]), len(snap["sessions"]))
	}
	raw, _ := json.Marshal(snap)
	if strings.Contains(string(raw), "1199080012345678") || strings.Contains(string(raw), "Paul Site Two") {
		t.Fatal("snapshot leaks data it must not")
	}

	// Paging through the same snapshot with tiny pages gives the same rows.
	paged, _, _, pages := pullAll(a, f.agentTok, f.deviceID, "", 2)
	total := func(m map[string][]map[string]any) (n int) {
		for _, v := range m {
			n += len(v)
		}
		return
	}
	if pages < 3 || total(paged) != total(snap) {
		t.Fatalf("paging should cover the snapshot: %d pages, %d vs %d rows", pages, total(paged), total(snap))
	}

	// Nothing changed: an incremental pull is empty.
	if empty, _, reset, _ := pullAll(a, f.agentTok, f.deviceID, cursor, 1000); total(empty) != 0 || reset {
		t.Fatalf("expected no changes, got %v", empty)
	}

	// Changes since the cursor: a new farmer and a new price at Site 1 only.
	a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Marie New", "home_facility_id": f.site1}), 201)
	moved := a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Eric Mover", "home_facility_id": f.site1}), 201)
	v2 := idsOf(a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/prices", f.adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeA, "price_per_kg": "650"}}}), 201))
	pend, cursor, _, _ := pullAll(a, f.agentTok, f.deviceID, cursor, 1000)
	if len(pend["farmers"]) != 2 || len(pend["prices"]) != 0 {
		t.Fatalf("pending prices are not sent: %v", pend)
	}
	a.expect(a.call("POST", "/api/v1/prices/approve", f.finTok, map[string]any{"ids": v2}), 200)
	a.expect(a.call("PATCH", "/api/v1/farmers/"+str(moved, "id"), f.adminTok, map[string]any{"home_facility_id": f.site2}), 200)
	delta, cursor, _, _ := pullAll(a, f.agentTok, f.deviceID, cursor, 1000)
	if len(delta["prices"]) != 1 || delta["prices"][0]["price_per_kg"] != "650.00" {
		t.Fatalf("approved price should arrive: %v", delta["prices"])
	}
	if len(delta["farmers"]) != 1 || delta["farmers"][0]["removed"] != true || len(delta["farmers"][0]) != 2 {
		t.Fatalf("a farmer who moved away is sent as a removal only: %v", delta["farmers"])
	}

	// The agent is assigned a second site: the old cursor no longer matches, so a fresh snapshot is sent.
	agents := items(a.expect(a.call("GET", "/api/v1/agents", f.adminTok, nil), 200))
	a.expect(a.call("POST", "/api/v1/agents/"+agents[0].(map[string]any)["id"].(string)+"/assignments", f.adminTok, map[string]any{"facility_id": f.site2}), 200)
	resnap, _, reset, _ := pullAll(a, f.agentTok, f.deviceID, cursor, 1000)
	if !reset || len(resnap["facilities"]) != 2 || len(resnap["farmers"]) != 4 {
		t.Fatalf("new site should trigger a full snapshot with both sites: reset=%v facilities=%d farmers=%d",
			reset, len(resnap["facilities"]), len(resnap["farmers"]))
	}

	a.expect(a.call("GET", "/api/v1/sync/pull?cursor=garbage", f.agentTok, nil), 400)
}
