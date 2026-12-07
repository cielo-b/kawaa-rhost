package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A station's daily workers: a clerk takes attendance and pays, a manager holds
// the rate and the lock, and nobody is paid twice.
func TestStationLabour(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	member := func(phone, role string) string {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "station-pass-1",
			"roles": []any{map[string]any{"role_code": role, "facility_id": station}},
		}), 201)
		return a.token(phone, "station-pass-1")
	}
	clerk := member("0788910100", "station_labour_clerk")
	manager := member("0788910101", "washing_station_manager")
	receptionist := member("0788910102", "washing_station_staff")
	day := time.Now().UTC().Format("2006-01-02")

	// The clerk signs in on the phone, which registers it, though they send no coffee.
	a.expect(a.call("POST", "/api/v1/devices/register", clerk, map[string]any{"device_id": uuid.NewString(), "platform": "android"}), 200)

	// A collection site has no daily workers, and a receptionist cannot add any.
	a.expect(a.call("POST", "/api/v1/labour/workers", clerk, map[string]any{"facility_id": f.site1, "full_name": "Nope", "daily_rate": "3000"}), 403)
	a.expect(a.call("POST", "/api/v1/labour/workers", receptionist, map[string]any{"facility_id": station, "full_name": "Nope", "daily_rate": "3000"}), 403)

	// The clerk adds two workers; adding again with the same id changes nothing.
	id := uuid.NewString()
	add := map[string]any{"id": id, "facility_id": station, "full_name": "Alice Uwase", "task": "sorting", "daily_rate": "3000"}
	a.expect(a.call("POST", "/api/v1/labour/workers", clerk, add), 201)
	a.expect(a.call("POST", "/api/v1/labour/workers", clerk, add), 201)
	bob := str(a.expect(a.call("POST", "/api/v1/labour/workers", clerk, map[string]any{"facility_id": station, "full_name": "Bob Habimana", "daily_rate": "2501"}), 201), "id")
	list := a.expect(a.call("GET", "/api/v1/labour/workers?facility_id="+station, clerk, nil), 200)
	if n := len(list.Body["items"].([]any)); n != 2 {
		t.Fatalf("two workers expected, got %d: %s", n, list.Raw)
	}

	// Only the manager changes a rate.
	a.expect(a.call("PATCH", "/api/v1/labour/workers/"+id, clerk, map[string]any{"daily_rate": "9000"}), 403)
	a.expect(a.call("PATCH", "/api/v1/labour/workers/"+id, clerk, map[string]any{"phone": "0788000111"}), 200)

	// Attendance is a set: ticking twice leaves one row, a half day is half the rate.
	tick := func(tok, worker, part string, extra map[string]any) resp {
		body := map[string]any{"worker_id": worker, "work_date": day, "day_part": part}
		for k, v := range extra {
			body[k] = v
		}
		return a.call("PUT", "/api/v1/labour/attendance", tok, body)
	}
	a.expect(tick(clerk, id, "full", nil), 200)
	a.expect(tick(clerk, id, "full", nil), 200)
	half := a.expect(tick(clerk, bob, "half", nil), 200)
	if got := half.Body["attendance"].(map[string]any)["amount"]; got != "1250.50" && got != "1251.00" {
		t.Fatalf("half of 2501 should be about 1250.50 (rounded for the currency): %v", got)
	}
	a.expect(tick(clerk, id, "full", map[string]any{"rate": "9000"}), 403) // a clerk cannot override the rate
	a.expect(tick(receptionist, id, "full", nil), 403)

	sheet := a.expect(a.call("GET", "/api/v1/labour/days?facility_id="+station+"&date="+day, clerk, nil), 200)
	if sheet.Body["present"].(float64) != 2 {
		t.Fatalf("two present: %s", sheet.Raw)
	}

	// A mistaken tick is taken back while it is unpaid.
	a.expect(tick(clerk, bob, "none", nil), 200)
	if s := a.expect(a.call("GET", "/api/v1/labour/days?facility_id="+station+"&date="+day, clerk, nil), 200); s.Body["present"].(float64) != 1 {
		t.Fatalf("one present after taking one back: %s", s.Raw)
	}

	// The manager locks the day; then nobody edits it, until it is reopened with a reason.
	closeBody := map[string]any{"facility_id": station, "work_date": day}
	a.expect(a.call("POST", "/api/v1/labour/days/close", clerk, closeBody), 403)
	a.expect(a.call("POST", "/api/v1/labour/days/close", manager, closeBody), 204)
	a.expect(tick(clerk, bob, "full", nil), 409)
	a.expect(a.call("POST", "/api/v1/labour/days/reopen", manager, closeBody), 422)
	a.expect(a.call("POST", "/api/v1/labour/days/reopen", manager, map[string]any{"facility_id": station, "work_date": day, "reason": "forgot Bob"}), 204)
	a.expect(tick(clerk, bob, "full", nil), 200)

	// Owed, then paid in one go. Sending the payment again returns the same one.
	owed := a.expect(a.call("GET", "/api/v1/labour/owed?facility_id="+station, clerk, nil), 200)
	if n := len(owed.Body["items"].([]any)); n != 2 {
		t.Fatalf("two workers are owed: %s", owed.Raw)
	}
	payID := uuid.NewString()
	pay := map[string]any{"id": payID, "worker_id": id, "method": "mobile_money", "reference": "MP260001"}
	paid := a.expect(a.call("POST", "/api/v1/labour/payments", clerk, pay), 201)
	if str(paid, "amount") != "3000.00" || paid.Body["days"].(float64) != 1 {
		t.Fatalf("Alice earned 3000 for one day: %s", paid.Raw)
	}
	again := a.expect(a.call("POST", "/api/v1/labour/payments", clerk, pay), 201)
	if str(again, "id") != payID {
		t.Fatalf("a retry should return the same payment: %s", again.Raw)
	}
	a.expect(a.call("POST", "/api/v1/labour/payments", clerk, map[string]any{"worker_id": id, "method": "cash"}), 409) // nothing left to pay
	a.expect(a.call("POST", "/api/v1/labour/payments", clerk, map[string]any{"worker_id": bob, "method": "cheque"}), 422)
	a.expect(a.call("POST", "/api/v1/labour/payments", receptionist, map[string]any{"worker_id": bob, "method": "cash"}), 403)

	// The books: the 3000 was a labour cost, paid from mobile money, and the retry posted nothing more.
	if b := account(a, f.adminTok, "5000"); b["name"] != "Daily labour" || b["debit"] != "3000.00" {
		t.Fatalf("3000 of daily labour, once: %v", b)
	}
	if b := account(a, f.adminTok, "1020"); b["credit"] != "3000.00" || b["debit"] != "0.00" {
		t.Fatalf("paid from mobile money: %v", b)
	}

	// A paid day is final.
	a.expect(tick(clerk, id, "none", nil), 409)

	// What labour cost over the period, and what is still owed.
	rep := a.expect(a.call("GET", "/api/v1/labour/report?facility_id="+station+"&from="+day+"&to="+day, manager, nil), 200)
	if str(rep, "paid") != "3000.00" || rep.Body["cost_per_kg"] != nil {
		t.Fatalf("3000 paid, and no coffee weighed so no cost per kg: %s", rep.Raw)
	}
	pays := a.expect(a.call("GET", "/api/v1/labour/payments?facility_id="+station, manager, nil), 200)
	if n := len(pays.Body["items"].([]any)); n != 1 {
		t.Fatalf("one payment made: %s", pays.Raw)
	}

	// Another station's clerk sees none of this.
	other := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS2", "name": "Station Two", "type": "washing_station"}), 201), "id")
	a.expect(a.call("GET", "/api/v1/labour/workers?facility_id="+other, clerk, nil), 403)
}

// A worker not paid for days is simply owed more: a week later one handing over
// pays all of it, and a manager's "through" date pays only the earlier days.
func TestStationLabourPaidAfterAWeek(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788920100", "full_name": "Clerk", "password": "station-pass-1",
		"roles": []any{map[string]any{"role_code": "station_labour_clerk", "facility_id": station}},
	}), 201)
	clerk := a.token("0788920100", "station-pass-1")

	paul := str(a.expect(a.call("POST", "/api/v1/labour/workers", clerk, map[string]any{"facility_id": station, "full_name": "Paul Ake", "daily_rate": "1500"}), 201), "id")
	james := str(a.expect(a.call("POST", "/api/v1/labour/workers", clerk, map[string]any{"facility_id": station, "full_name": "James Mugabo", "daily_rate": "2000"}), 201), "id")

	// Seven days, today and the six before. Paul works them all; James only the last two.
	now := time.Now().UTC()
	for i := 0; i < 7; i++ {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		a.expect(a.call("PUT", "/api/v1/labour/attendance", clerk, map[string]any{"worker_id": paul, "work_date": day, "day_part": "full"}), 200)
		if i < 2 {
			a.expect(a.call("PUT", "/api/v1/labour/attendance", clerk, map[string]any{"worker_id": james, "work_date": day, "day_part": "full"}), 200)
		}
	}

	// The week sheet and a phone's offline copy read attendance over a range: the days asked
	// for, and with include_unpaid every older day still unpaid as well.
	rangeURL := "/api/v1/labour/attendance-range?facility_id=" + station + "&from=" + now.AddDate(0, 0, -2).Format("2006-01-02") + "&to=" + now.Format("2006-01-02")
	just := a.expect(a.call("GET", rangeURL, clerk, nil), 200)
	if n := len(just.Body["items"].([]any)); n != 5 { // Paul 3 days + James 2
		t.Fatalf("three days asked for: want 5 rows, got %d: %s", n, just.Raw)
	}
	all := a.expect(a.call("GET", rangeURL+"&include_unpaid=true", clerk, nil), 200)
	if n := len(all.Body["items"].([]any)); n != 9 { // Paul 7 + James 2, all unpaid
		t.Fatalf("with older unpaid days: want 9 rows, got %d: %s", n, all.Raw)
	}
	first0 := all.Body["items"].([]any)[0].(map[string]any)
	if first0["work_date"] != now.AddDate(0, 0, -6).Format("2006-01-02") || first0["payment_id"] != nil {
		t.Fatalf("oldest day first, unpaid: %v", first0)
	}
	a.expect(a.call("GET", "/api/v1/labour/attendance-range?facility_id="+station+"&from=2026-01-01&to="+now.Format("2006-01-02"), clerk, nil), 422)

	// Nobody was paid in between, so the week has simply added up, each at their own rate.
	owed := a.expect(a.call("GET", "/api/v1/labour/owed?facility_id="+station, clerk, nil), 200).Body["items"].([]any)
	if len(owed) != 2 {
		t.Fatalf("two workers are owed: %v", owed)
	}
	first := owed[0].(map[string]any) // the longest-waiting first
	if first["full_name"] != "Paul Ake" || first["days"].(float64) != 7 || first["amount"] != "10500.00" ||
		first["oldest_date"] != now.AddDate(0, 0, -6).Format("2006-01-02") {
		t.Fatalf("Paul is owed 7 days at 1500: %v", first)
	}

	// A manager-style partial payment of the oldest days only (the clerk may also send it).
	partial := a.expect(a.call("POST", "/api/v1/labour/payments", clerk, map[string]any{
		"worker_id": paul, "method": "cash", "through": now.AddDate(0, 0, -4).Format("2006-01-02")}), 201)
	if partial.Body["days"].(float64) != 3 || str(partial, "amount") != "4500.00" {
		t.Fatalf("three days through 4 days ago: %s", partial.Raw)
	}

	// Then the rest in one go, with a mobile money reference.
	rest := a.expect(a.call("POST", "/api/v1/labour/payments", clerk, map[string]any{
		"worker_id": paul, "method": "mobile_money", "reference": "MP260777"}), 201)
	if rest.Body["days"].(float64) != 4 || str(rest, "amount") != "6000.00" || str(rest, "reference") != "MP260777" {
		t.Fatalf("the other four days: %s", rest.Raw)
	}
	james7 := a.expect(a.call("POST", "/api/v1/labour/payments", clerk, map[string]any{"worker_id": james, "method": "cash"}), 201)
	if james7.Body["days"].(float64) != 2 || str(james7, "amount") != "4000.00" {
		t.Fatalf("James: two days at 2000: %s", james7.Raw)
	}
	left := a.expect(a.call("GET", "/api/v1/labour/owed?facility_id="+station, clerk, nil), 200).Body["items"].([]any)
	if len(left) != 0 {
		t.Fatalf("everyone is paid: %v", left)
	}
}
