package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// A field agent registers the transporters who bring coffee to their own site,
// online or from a phone that was offline, and nowhere else.
func TestAgentRegistersTransporter(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a) // the agent is assigned to Site 1 only

	// Online, at their own site.
	moto := a.expect(a.call("POST", "/api/v1/transporters", f.agentTok, map[string]any{
		"name": "Moto Jean", "phone": "0788700800", "vehicle_type": "motorcycle", "facility_ids": []string{f.site1},
	}), 201)
	if str(moto, "transporter_code") == "" {
		t.Fatalf("the server assigns the code: %s", moto.Raw)
	}
	if moto.Body["has_login"] != false {
		t.Fatalf("an agent's transporter has no login: %s", moto.Raw)
	}

	// Not at a site they do not work at.
	a.expect(a.call("POST", "/api/v1/transporters", f.agentTok, map[string]any{
		"name": "Other Site Truck", "facility_ids": []string{f.site2},
	}), 403)

	// A login makes the transporter a member with a site role: administrators only.
	denied := a.expect(a.call("POST", "/api/v1/transporters", f.agentTok, map[string]any{
		"name": "Moto Claude", "phone": "0788700900", "facility_ids": []string{f.site1},
		"login": map[string]any{"password": "moto-pass-12"},
	}), 403)
	if denied.Body["code"] != "login_not_allowed" {
		t.Fatalf("expected login_not_allowed, got: %s", denied.Raw)
	}

	// Registered on a phone with no network: the phone picks the id, queues the
	// registration, and records pickups for that transporter straight away. The
	// whole queue is sent in one push, in the order the agent worked.
	transporterID := uuid.NewString()
	farmer := str(a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{
		"full_name": "Marie Uwimana", "home_facility_id": f.site1, "phone": "0788111222"}), 201), "id")
	now := time.Now().UTC()
	results := f.push(a,
		map[string]any{"client_transaction_id": transporterID, "type": "transporter_registration",
			"device_recorded_at": now.Format(time.RFC3339Nano),
			"payload":            map[string]any{"name": "Bicycle Alice", "vehicle_type": "bicycle", "facility_ids": []string{f.site1}}},
		map[string]any{"client_transaction_id": uuid.NewString(), "type": "transport_pickup",
			"device_recorded_at": now.Format(time.RFC3339Nano),
			"payload": map[string]any{"trip_id": uuid.NewString(), "session_id": f.session, "facility_id": f.site1,
				"transporter_id": transporterID, "farmer_id": farmer, "slip_number": "S1-D001-P00001", "pickup_weight_kg": "40"}},
	)
	for _, r := range results {
		if r["status"] != "accepted" {
			t.Fatalf("the queue should go through in one push: %v", results)
		}
	}
	if record(results[0])["id"] != transporterID {
		t.Fatalf("the server keeps the phone's id: %v", record(results[0]))
	}
	if record(results[0])["transporter_code"] == "" {
		t.Fatalf("the phone learns the code from the push result: %v", record(results[0]))
	}

	// Sent twice (the phone never saw the first answer): the same transporter, not a second one.
	again := f.push(a, map[string]any{"client_transaction_id": transporterID, "type": "transporter_registration",
		"device_recorded_at": now.Format(time.RFC3339Nano),
		"payload":            map[string]any{"name": "Bicycle Alice", "vehicle_type": "bicycle", "facility_ids": []string{f.site1}}})
	if again[0]["status"] != "duplicate" {
		t.Fatalf("a replayed registration is a duplicate, not a new transporter: %v", again)
	}

	// The agent's phone pulls both transporters, so the pickup screen lists them.
	snap, _, _, _ := pullAll(a, f.agentTok, f.deviceID, "", 1000)
	names := map[string]bool{}
	for _, row := range snap["transporters"] {
		names[row["name"].(string)] = true
	}
	if !names["Moto Jean"] || !names["Bicycle Alice"] {
		t.Fatalf("the agent should pull the transporters at their site: %v", snap["transporters"])
	}

	// The agent corrects the details they collected: the number they misheard,
	// the plate they could not read, the vehicle they got wrong.
	fixed := a.expect(a.call("PATCH", "/api/v1/transporters/"+str(moto, "id"), f.agentTok, map[string]any{
		"phone": "0788700801", "plate_number": "RAD 456 B", "vehicle_type": "car", "contact_person": "Jean"}), 200)
	switch {
	case str(fixed, "phone") != "+250788700801":
		t.Fatalf("the number should be corrected: %s", fixed.Raw)
	case str(fixed, "plate_number") != "RAD456B" || str(fixed, "vehicle_type") != "car":
		t.Fatalf("plate and vehicle should be corrected: %s", fixed.Raw)
	}

	// Not what belongs to the office: deactivating one, or where its money goes.
	for _, beyond := range []map[string]any{
		{"status": "inactive"},
		{"payout_method": "mtn_momo"},
		{"payout_account": "0788000000"},
	} {
		r := a.expect(a.call("PATCH", "/api/v1/transporters/"+str(moto, "id"), f.agentTok, beyond), 403)
		if r.Body["code"] != "not_your_change" {
			t.Fatalf("expected not_your_change for %v: %s", beyond, r.Raw)
		}
	}
	// Nor somebody else's entry: this one was registered by the administrator.
	byOffice := a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Office Truck", "facility_ids": []string{f.site1}}), 201)
	notMine := a.expect(a.call("PATCH", "/api/v1/transporters/"+str(byOffice, "id"), f.agentTok, map[string]any{"name": "Mine now"}), 403)
	if notMine.Body["code"] != "not_your_transporter" {
		t.Fatalf("expected not_your_transporter: %s", notMine.Raw)
	}
	// Reassigning a transporter to another site stays with the administrators.
	a.expect(a.call("POST", "/api/v1/transporters/"+str(moto, "id")+"/assignments", f.agentTok, map[string]any{"facility_id": f.site2}), 403)

	// The same correction, recorded offline and pushed.
	offline := f.push(a, map[string]any{"client_transaction_id": uuid.NewString(), "type": "transporter_update",
		"device_recorded_at": now.Format(time.RFC3339Nano),
		"payload":            map[string]any{"transporter_id": transporterID, "name": "Bicycle Alice Uwase", "phone": "0788222333"}})
	if offline[0]["status"] != "accepted" {
		t.Fatalf("an offline correction should be accepted: %v", offline[0])
	}
	if rec := record(offline[0]); rec["name"] != "Bicycle Alice Uwase" || rec["phone"] != "+250788222333" {
		t.Fatalf("the correction should be stored: %v", rec)
	}
}
