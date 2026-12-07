package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// A wrong weighing is corrected by somebody else, with a reason, and the old one is kept.
func TestCorrectDispatchReceipt(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	buyAtSite(a, f, "5000")
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	member := func(phone, role string) string {
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Person " + phone, "password": "station-pass-1",
			"roles": []any{map[string]any{"role_code": role, "facility_id": station}},
		}), 201)
		return a.token(phone, "station-pass-1")
	}
	staffTok := member("0788900100", "washing_station_staff")
	managerTok := member("0788900101", "washing_station_manager")
	staffDevice := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staffTok, map[string]any{"device_id": staffDevice, "platform": "android"}), 200)
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "phone": "0788700900", "vehicle_type": "truck", "facility_ids": []string{f.site1},
	}), 201), "id")

	loadID := uuid.NewString()
	f.push(a, dispatchTx("dispatch", loadID, time.Now(), map[string]any{
		"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station,
		"transporter_id": truck, "slip_number": "S1-D001-T0001", "dispatched_kg": "100"}))
	body := func(extra map[string]any) map[string]any {
		m := map[string]any{"reason": "typed 632 instead of 623"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	url := "/api/v1/dispatches/" + loadID + "/receipt-correction"

	// Nothing to correct before it is weighed.
	a.expect(a.call("POST", url, managerTok, body(map[string]any{"received_kg": "90"})), 409)

	// The receptionist weighs 40 kg too few by mistake.
	if r := pushAs(a, staffTok, staffDevice, dispatchTx("dispatch_receipt", uuid.NewString(), time.Now(),
		map[string]any{"dispatch_id": loadID, "received_kg": "50"}))[0]; r["status"] != "accepted" {
		t.Fatalf("the receipt should be accepted: %v", r)
	}
	if got := a.expect(a.call("GET", "/api/v1/dispatches/"+loadID, f.adminTok, nil), 200); str(got, "variance_status") != "flagged" {
		t.Fatalf("50 of 100 kg should be flagged: %s", got.Raw)
	}

	// The weigher cannot correct their own weighing, and a reason is needed.
	a.expect(a.call("POST", url, staffTok, body(map[string]any{"received_kg": "99.5"})), 403)
	a.expect(a.call("POST", url, managerTok, map[string]any{"received_kg": "99.5"}), 422)
	a.expect(a.call("POST", url, managerTok, body(map[string]any{"received_kg": "0"})), 422)

	// Production corrects it: the difference is judged again.
	fixed := a.expect(a.call("POST", url, managerTok, body(map[string]any{"received_kg": "99.5"})), 200)
	if str(fixed, "received_kg") != "99.500" || str(fixed, "variance_status") != "within_tolerance" {
		t.Fatalf("the corrected weight should be within tolerance: %s", fixed.Raw)
	}
	var kept int
	if err := db.InTx(context.Background(), a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(),
			`SELECT count(*) FROM dispatch_corrections WHERE dispatch_id = $1 AND before->>'received_kg' = '50.000'`,
			loadID).Scan(&kept)
	}); err != nil || kept != 1 {
		t.Fatalf("the earlier weighing should be kept: %d %v", kept, err)
	}
}
