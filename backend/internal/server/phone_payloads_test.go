package server_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// Every payload kawaa-mobile puts in its outbox, pushed as the phone sends it.
//
// This exists because a payload the server refuses is almost invisible: the
// push answers 200, the refusal reaches the agent's phone and nobody else, and
// the record sits in the queue being retried. The shapes below are copied from
// the field app (src/core/field.ts, pickup.ts, dispatch.ts) — when one of them
// changes there and not here, this test is what says so.
func TestPhonePayloadsAreAccepted(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	issueFloat(a, f, "500000")
	now := time.Now()
	at := now.UTC().Format("2006-01-02T15:04:05.000Z") // the phone's Date.toISOString()

	tx := func(id, kind string, payload map[string]any) map[string]any {
		return map[string]any{"client_transaction_id": id, "type": kind, "device_recorded_at": at, "payload": payload}
	}
	// A washing station to send a load to, and a transporter to carry it.
	station := str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{
		"code": "WS1", "name": "Station One", "type": "washing_station"}), 201), "id")

	farmerID := uuid.NewString()
	transporterID := uuid.NewString()
	tripID := uuid.NewString()
	pickupID := uuid.NewString()
	deliveryID := uuid.NewString()
	handoverID := uuid.NewString()
	paymentID := uuid.NewString()
	dispatchID := uuid.NewString()

	results := f.push(a,
		// registerFarmer
		tx(farmerID, "farmer_registration", map[string]any{
			"full_name": "Jean Habimana", "home_facility_id": f.site1, "gender": "unspecified",
			"phone": "0788123456", "village": "Kinigi",
			"consents": []any{map[string]any{"consent_type": "data_processing", "granted": true, "method": "app"}},
		}),
		// registerTransporter
		tx(transporterID, "transporter_registration", map[string]any{
			"kind": "individual", "name": "Bicycle Alice", "vehicle_type": "bicycle",
			"facility_ids": []string{f.site1}, "phone": "0788111222", "plate_number": "RAD123A",
		}),
		// recordPickup
		tx(pickupID, "transport_pickup", map[string]any{
			"trip_id": tripID, "session_id": f.session, "facility_id": f.site1, "transporter_id": transporterID,
			"coffee_form": "cherry", "vehicle_type": "bicycle", "zone": "Nyange", "farmer_id": farmerID,
			"slip_number": "S1-D001-P00001", "sacks": 2, "pickup_weight_kg": "40.000",
		}),
		// recordDelivery, paid at the scale out of the agent's own pocket
		tx(deliveryID, "coffee_delivery", map[string]any{
			"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000001", "payment_terms": "paid_now",
			"cash_paid_at_delivery": true, "cash_source": "agent_own",
			"lines":               []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "62.500", "tare_kg": "2.500", "sacks": 2, "price_id": f.priceA}},
			"device_total_amount": "36000.00",
		}),
		// recordDelivery as a transporter handover, with a location
		tx(handoverID, "coffee_delivery", map[string]any{
			"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
			"receipt_number": "S1-D001-000002", "payment_terms": "paid_now",
			"cash_paid_at_delivery": false,
			"pickup_id":             pickupID, "transporter_id": transporterID,
			"lines":               []any{map[string]any{"grade_id": f.gradeB, "gross_kg": "40.000", "tare_kg": "0.000", "price_id": f.priceB}},
			"device_total_amount": "18000.00",
			"location":            map[string]any{"lat": -1.43, "lng": 29.59},
		}),
		// payFarmer, for the handover that was not paid at the scale
		tx(paymentID, "farmer_payment", map[string]any{
			"facility_id": f.site1, "delivery_ids": []string{handoverID}, "cash_source": "cooperative_float",
			"amount": "18000.00", "device_amount": "18000.00",
		}),
		// sendDispatch (the phone-only _view key is stripped before sending)
		tx(dispatchID, "dispatch", map[string]any{
			"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": station,
			"transporter_id": transporterID, "slip_number": "S1-D001-L00001", "dispatched_kg": "100.000", "sacks": 4,
		}),
	)
	for _, r := range results {
		if r["status"] != "accepted" {
			t.Errorf("the phone's %v payload was not accepted: status=%v code=%v message=%v fields=%v",
				r["type"], r["status"], r["code"], r["message"], r["fields"])
		}
	}

	// updateFarmer: the agent corrects what they collected, offline.
	fix := f.push(a, tx(uuid.NewString(), "farmer_update", map[string]any{
		"farmer_id": farmerID, "full_name": "Jean Habimana", "phone": "0788456789", "village": "Nyange",
	}))
	if fix[0]["status"] != "accepted" {
		t.Fatalf("the phone's farmer_update payload was not accepted: %v", fix[0])
	}
	if rec := record(fix[0]); rec["phone"] != "+250788456789" || rec["village"] != "Nyange" {
		t.Fatalf("the correction should be stored: %v", rec)
	}
	// Sent twice (the phone never saw the answer): the same farmer, same details.
	if again := f.push(a, tx(uuid.NewString(), "farmer_update", map[string]any{
		"farmer_id": farmerID, "village": "Nyange",
	})); again[0]["status"] != "accepted" {
		t.Fatalf("a repeated correction should be harmless: %v", again[0])
	}

	// A phone that was cleared gets the agent's deliveries back, with what has
	// been paid on them, so nothing owed to a farmer is forgotten.
	history := items(a.expect(a.call("GET", "/api/v1/me/deliveries?limit=200", f.agentTok, nil), 200))
	if len(history) != 2 {
		t.Fatalf("the agent should get both deliveries back: %v", history)
	}
	byReceipt := map[string]map[string]any{}
	for _, h := range history {
		m := h.(map[string]any)
		byReceipt[m["receipt_number"].(string)] = m
	}
	handedOver := byReceipt["S1-D001-000002"]
	pays, _ := handedOver["payments"].([]any)
	if len(pays) != 1 || pays[0].(map[string]any)["id"] != paymentID || pays[0].(map[string]any)["amount"] != "18000.00" ||
		len(handedOver["lines"].([]any)) != 1 || handedOver["total_amount"] != "18000.00" {
		t.Fatalf("a delivery should come back with its lines and payments: %v", handedOver)
	}
	if none, _ := byReceipt["S1-D001-000001"]["payments"].([]any); none == nil || len(none) != 0 {
		t.Fatalf("a delivery paid at the scale has no later payments: %v", byReceipt["S1-D001-000001"])
	}
	// Only their own: the station's staff recorded none of it, and may not ask.
	a.expect(a.call("GET", "/api/v1/me/deliveries", f.adminTok, nil), 200)
	if n := len(items(a.expect(a.call("GET", "/api/v1/me/deliveries", f.adminTok, nil), 200))); n != 0 {
		t.Fatalf("somebody else's history should be empty, got %d", n)
	}

	// The coffee bought at the site, from every phone: 60 kg and 40 kg net here.
	stock := a.expect(a.call("GET", "/api/v1/facilities/"+f.site1+"/coffee-stock?session_id="+f.session, f.agentTok, nil), 200)
	if str(stock, "bought_kg") != "100.000" || stock.Body["deliveries"] != float64(2) {
		t.Fatalf("the site should have bought 100 kg: %s", stock.Raw)
	}
	a.expect(a.call("GET", "/api/v1/facilities/"+f.site2+"/coffee-stock", f.agentTok, nil), 403)

	// A phone that lost its count sends a number again. The refusal says how far
	// its numbers have got, and registering again says the same.
	clash := f.push(a, tx(uuid.NewString(), "coffee_delivery", map[string]any{
		"session_id": f.session, "facility_id": f.site1, "farmer_id": farmerID,
		"receipt_number": "S1-D001-000001", "cash_paid_at_delivery": false,
		"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10", "price_id": f.priceA}},
	}))[0]
	if clash["code"] != "receipt_number_taken" {
		t.Fatalf("a reused receipt number should be refused: %v", clash)
	}
	last := func(v any) map[string]any {
		n, _ := v.(map[string]any)["last_numbers"].(map[string]any)
		return n
	}
	if n := last(clash["details"]); n["receipt"] != float64(2) || n["pickup"] != float64(1) || n["dispatch"] != float64(0) {
		// The load above is numbered S1-D001-L00001, which is not a T number.
		t.Fatalf("the refusal should say how far the numbers have got: %v", clash)
	}
	again := a.expect(a.call("POST", "/api/v1/devices/register", f.agentTok, map[string]any{"device_id": f.deviceID, "platform": "android"}), 200)
	if n := last(again.Body); n["receipt"] != float64(2) {
		t.Fatalf("registering should say how far the numbers have got: %s", again.Raw)
	}

	// receiveDispatch, which the station's own phone sends when the load arrives.
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788900100", "full_name": "Station Staff", "password": "station-pass-1",
		"roles": []any{map[string]any{"role_code": "washing_station_staff", "facility_id": station}},
	}), 201)
	staffTok := a.token("0788900100", "station-pass-1")
	staffDevice := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staffTok, map[string]any{"device_id": staffDevice, "platform": "android"}), 200)
	res := a.expect(a.call("POST", "/api/v1/sync/push", staffTok, map[string]any{
		"device_id": staffDevice,
		"transactions": []any{tx(uuid.NewString(), "dispatch_receipt", map[string]any{
			"dispatch_id": dispatchID, "received_kg": "99.000", "received_sacks": 4,
			"lines": []any{map[string]any{"grade_id": f.gradeA, "kg": "70.000"}, map[string]any{"grade_id": f.gradeB, "kg": "29.000"}},
		})},
	}), 200)
	receipt := res.Body["results"].([]any)[0].(map[string]any)
	if receipt["status"] != "accepted" {
		t.Errorf("the phone's dispatch_receipt payload was not accepted: %v", receipt)
	}
}
