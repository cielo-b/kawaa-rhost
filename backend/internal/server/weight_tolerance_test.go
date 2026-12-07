package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// The cooperative sets how much weight may differ, and only who may does.
func TestWeightTolerance(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	buyAtSite(a, f, "5000")
	get := func() resp { return a.expect(a.call("GET", "/api/v1/weight-tolerance", f.adminTok, nil), 200) }
	if was := get(); str(was, "percent") != "1.00" || was.Body["min_kg"] != nil || was.Body["max_kg"] != nil {
		t.Fatalf("a new cooperative allows 1%% and no kg limits: %s", was.Raw)
	}

	change := map[string]any{"percent": "1", "min_kg": "0.5", "max_kg": "10", "reason": "scales differ by half a kilo"}
	// A field agent cannot, and neither can a cooperative role without the permission.
	a.expect(a.call("PUT", "/api/v1/weight-tolerance", f.agentTok, change), 403)
	a.expect(a.call("PUT", "/api/v1/weight-tolerance", f.finTok, change), 403)

	for field, bad := range map[string]map[string]any{
		"percent": {"percent": "51", "reason": "too high"},
		"min_kg":  {"percent": "1", "min_kg": "-1", "reason": "negative"},
		"max_kg":  {"percent": "1", "min_kg": "5", "max_kg": "2", "reason": "upside down"},
	} {
		r := a.expect(a.call("PUT", "/api/v1/weight-tolerance", f.adminTok, bad), 422)
		if got := r.Body["errors"]; got == nil && r.Body["fields"] == nil {
			t.Fatalf("%s should be named: %s", field, r.Raw)
		}
	}
	a.expect(a.call("PUT", "/api/v1/weight-tolerance", f.adminTok, map[string]any{"percent": "2"}), 422) // no reason

	// The Director can.
	set := a.expect(a.call("PUT", "/api/v1/weight-tolerance", f.adminTok, change), 200)
	if str(set, "percent") != "1.00" || str(set, "min_kg") != "0.500" || str(set, "max_kg") != "10.000" {
		t.Fatalf("unexpected: %s", set.Raw)
	}

	// So can somebody given the extra role, for the whole organization only.
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{
		"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")
	member := func(phone, name string, roles ...map[string]any) string {
		list := make([]any, len(roles))
		for i, r := range roles {
			list[i] = r
		}
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": name, "password": "member-pass-1", "roles": list}), 201)
		return a.token(phone, "member-pass-1")
	}
	keeper := member("0788900400", "Limit Keeper", map[string]any{"role_code": "weight_limit_manager"})
	a.expect(a.call("PUT", "/api/v1/weight-tolerance", keeper, change), 200)
	local := member("0788900500", "One Site Only", map[string]any{"role_code": "weight_limit_manager", "facility_id": station})
	a.expect(a.call("PUT", "/api/v1/weight-tolerance", local, change), 403)

	// It is what a weighing is then held to: on 20 kg, 1% is 0.2 kg but the
	// minimum allows 0.5 kg.
	staff := member("0788900600", "Station Staff", map[string]any{"role_code": "washing_station_staff", "facility_id": station})
	device := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staff, map[string]any{"device_id": device, "platform": "android"}), 200)
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "vehicle_type": "truck", "facility_ids": []string{f.site1}}), 201), "id")
	weigh := func(slip, received string) string {
		t.Helper()
		id := uuid.NewString()
		at := time.Now().UTC().Format(time.RFC3339Nano)
		if r := f.push(a, map[string]any{"client_transaction_id": id, "type": "dispatch", "device_recorded_at": at,
			"payload": map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station,
				"transporter_id": truck, "slip_number": slip, "dispatched_kg": "20"}}); r[0]["status"] != "accepted" {
			t.Fatalf("send: %v", r)
		}
		r := a.expect(a.call("POST", "/api/v1/sync/push", staff, map[string]any{"device_id": device, "transactions": []any{
			map[string]any{"client_transaction_id": uuid.NewString(), "type": "dispatch_receipt", "device_recorded_at": at,
				"payload": map[string]any{"dispatch_id": id, "received_kg": received}}}}), 200)
		if r.Body["results"].([]any)[0].(map[string]any)["status"] != "accepted" {
			t.Fatalf("weigh: %s", r.Raw)
		}
		return str(a.expect(a.call("GET", "/api/v1/dispatches/"+id, f.adminTok, nil), 200), "variance_status")
	}
	if got := weigh("S1-D001-T0001", "19.6"); got != "within_tolerance" {
		t.Fatalf("0.4 kg is inside the 0.5 kg minimum, got %s", got)
	}
	if got := weigh("S1-D001-T0002", "19.4"); got != "flagged" {
		t.Fatalf("0.6 kg is over it, got %s", got)
	}
}
