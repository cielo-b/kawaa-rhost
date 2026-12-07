package server_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
)

// A washing station's phone hears that a load is on its way, and the sending
// site's phone that it has been weighed. Nobody else hears either.
func TestLiveTellsTheStationALoadIsComing(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	buyAtSite(a, f, "5000")
	srv := httptest.NewServer(a.h)
	t.Cleanup(srv.Close)

	station := func(code, phone string) (id, token string) {
		id = str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{
			"code": code, "name": "Station " + code, "type": "washing_station"}), 201), "id")
		a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": phone, "full_name": "Staff " + code, "password": "station-pass-1",
			"roles": []any{map[string]any{"role_code": "washing_station_staff", "facility_id": id}}}), 201)
		return id, a.token(phone, "station-pass-1")
	}
	ws1, staff1 := station("WS1", "0788900100")
	_, staff2 := station("WS2", "0788900200")
	truck := str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
		"name": "Truck Eric", "vehicle_type": "truck", "facility_ids": []string{f.site1}}), 201), "id")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	connect := func(token string) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/live", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		if err := wsjson.Write(ctx, c, map[string]any{"token": token}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	next := func(c *websocket.Conn, wait time.Duration) (map[string]any, error) {
		rctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		var m map[string]any
		err := wsjson.Read(rctx, c, &m)
		return m, err
	}
	ready := func(c *websocket.Conn) *websocket.Conn {
		t.Helper()
		if m, err := next(c, 5*time.Second); err != nil || m["type"] != "ready" {
			t.Fatalf("expected ready: %v %v", m, err)
		}
		return c
	}
	refused := func(who, token string, code websocket.StatusCode) {
		t.Helper()
		_, err := next(connect(token), 5*time.Second)
		if websocket.CloseStatus(err) != code {
			t.Fatalf("%s should be closed with %d, got %v", who, code, err)
		}
	}
	refused("a bad token", "nonsense", 4401)
	refused("somebody who neither sends nor receives", f.finTok, 4403)

	here, elsewhere := ready(connect(staff1)), ready(connect(staff2))
	site := ready(connect(f.agentTok))
	// The administrator may both send and receive anywhere.
	admin := ready(connect(f.adminTok))

	loadID := uuid.NewString()
	load := map[string]any{"client_transaction_id": loadID, "type": "dispatch", "device_recorded_at": time.Now().UTC().Format(time.RFC3339Nano),
		"payload": map[string]any{"session_id": f.session, "from_facility_id": f.site1, "to_facility_id": ws1,
			"transporter_id": truck, "slip_number": "S1-D001-T0001", "dispatched_kg": "640"}}
	if r := f.push(a, load); r[0]["status"] != "accepted" {
		t.Fatalf("load: %v", r)
	}
	m, err := next(here, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if m["type"] != "dispatch.sent" || m["dispatch_id"] != loadID || m["slip_number"] != "S1-D001-T0001" ||
		m["from_facility_name"] != "Site 1" || m["transporter_name"] != "Truck Eric" {
		t.Fatalf("unexpected message: %v", m)
	}
	// The station weighs blind: the message says nothing about the weight.
	for key, v := range m {
		if strings.Contains(key, "kg") || v == "640" || v == "640.000" {
			t.Fatalf("the message must carry no weight: %v", m)
		}
	}
	// A resend is not news.
	if r := f.push(a, load); r[0]["status"] != "duplicate" {
		t.Fatalf("resend: %v", r)
	}
	if m, err := next(admin, 5*time.Second); err != nil || m["type"] != "dispatch.sent" {
		t.Fatalf("whoever may receive there hears it: %v %v", m, err)
	}
	// Not the agent who sent it: they know. (Checked by what they hear next.)
	// The station weighs it.
	device := uuid.NewString()
	a.expect(a.call("POST", "/api/v1/devices/register", staff1, map[string]any{"device_id": device, "platform": "android"}), 200)
	weighing := map[string]any{"client_transaction_id": uuid.NewString(), "type": "dispatch_receipt",
		"device_recorded_at": time.Now().UTC().Format(time.RFC3339Nano),
		"payload":            map[string]any{"dispatch_id": loadID, "received_kg": "620"}}
	push := func() string {
		t.Helper()
		r := a.expect(a.call("POST", "/api/v1/sync/push", staff1, map[string]any{"device_id": device, "transactions": []any{weighing}}), 200)
		return r.Body["results"].([]any)[0].(map[string]any)["status"].(string)
	}
	if got := push(); got != "accepted" {
		t.Fatalf("receipt: %s", got)
	}
	for who, c := range map[string]*websocket.Conn{"the sending agent": site, "the administrator": admin} {
		m, err := next(c, 5*time.Second)
		if err != nil || m["type"] != "dispatch.received" || m["dispatch_id"] != loadID || m["to_facility_name"] != "Station WS1" {
			t.Fatalf("%s should hear the load was weighed: %v %v", who, m, err)
		}
		for key := range m {
			if strings.Contains(key, "kg") || strings.Contains(key, "variance") {
				t.Fatalf("the message carries no weight: %v", m)
			}
		}
	}
	if got := push(); got != "duplicate" {
		t.Fatalf("resent receipt: %s", got)
	}
	if m, err := next(admin, 300*time.Millisecond); err == nil {
		t.Fatalf("a resent receipt must not be announced again: %v", m)
	}
	// The weigher is not told of their own weighing, and the other station
	// heard nothing at all. (A read that times out closes a socket, so these
	// come last.)
	if m, err := next(here, 300*time.Millisecond); err == nil {
		t.Fatalf("the weigher needs no telling: %v", m)
	}
	if m, err := next(elsewhere, 300*time.Millisecond); err == nil {
		t.Fatalf("another station must not hear of this load: %v", m)
	}
}
