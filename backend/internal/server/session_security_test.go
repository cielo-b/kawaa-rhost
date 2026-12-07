package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A system administrator sets the lockout. After that many wrong passwords in a row the account is
// locked and refuses even the right one.
func TestSessionSecurityLockout(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	// Readable by the system tier, and by anybody for the idle minutes alone.
	got := a.expect(a.call("GET", "/api/v1/platform/security-settings", rootTok, nil), 200)
	if got.Body["max_failed_logins"] == nil {
		t.Fatalf("the rules are readable: %v", got)
	}
	a.expect(a.call("GET", "/api/v1/app/security", "", nil), 200)

	// Out-of-range values are refused.
	bad := map[string]any{"idle_timeout_minutes": 2, "max_failed_logins": 3, "lockout_minutes": 10}
	a.expect(a.call("PUT", "/api/v1/platform/security-settings", rootTok, bad), 422)

	a.expect(a.call("PUT", "/api/v1/platform/security-settings", rootTok,
		map[string]any{"idle_timeout_minutes": 30, "max_failed_logins": 3, "lockout_minutes": 10}), 200)

	if r := a.call("GET", "/api/v1/platform/security-settings", rootTok, nil); r.Body["max_failed_logins"] != float64(3) {
		t.Fatalf("what was saved is what is read back: %v", r)
	}

	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "ukuri", "name": "UKURI", "type": "cooperative",
		"admin": map[string]any{"email": "director@ukuri.test", "full_name": "Director", "password": "director-pass-123"},
	}), 201)

	login := func(password string) resp {
		return a.call("POST", "/api/v1/auth/login", "", map[string]any{"identifier": "director@ukuri.test", "password": password})
	}
	a.expect(login("wrong-1"), 401)
	a.expect(login("wrong-2"), 401)
	a.expect(login("wrong-3"), 401) // the third wrong one locks it
	if r := login("director-pass-123"); r.Code != 423 || r.Body["code"] != "account_locked" {
		t.Fatalf("a locked account refuses even the right password: %v", r)
	}

	// Both can be turned off with 0.
	a.expect(a.call("PUT", "/api/v1/platform/security-settings", rootTok,
		map[string]any{"idle_timeout_minutes": 0, "max_failed_logins": 0, "lockout_minutes": 10}), 200)
	if r := a.call("GET", "/api/v1/app/security", "", nil); r.Body["idle_timeout_minutes"] != float64(0) {
		t.Fatalf("idle sign-out can be turned off: %v", r)
	}
}

// The phone app's sign-in screen offers a server address only once a system administrator has
// switched it on. The app asks before anybody has signed in.
func TestAppServerChoice(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	if r := a.call("GET", "/api/v1/app/security", "", nil); r.Body["app_server_choice"] != false {
		t.Fatalf("off until switched on: %v", r)
	}
	a.expect(a.call("PUT", "/api/v1/platform/security-settings", rootTok, map[string]any{
		"idle_timeout_minutes": 30, "max_failed_logins": 5, "lockout_minutes": 15, "app_server_choice": true,
	}), 200)
	if r := a.call("GET", "/api/v1/app/security", "", nil); r.Body["app_server_choice"] != true {
		t.Fatalf("on once switched on: %v", r)
	}
}

// A registered phone stays signed in for days without reaching the server; a browser is signed out
// after the idle timeout, and so is a phone that has been away longer than its own limit.
func TestPhoneStaysSignedInLonger(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	rootTok := a.token("root@kawaa.test", "root-password-123")
	a.expect(a.call("PUT", "/api/v1/platform/security-settings", rootTok,
		map[string]any{"idle_timeout_minutes": 30, "max_failed_logins": 5, "lockout_minutes": 15}), 200)
	a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"phone": "0788940100", "full_name": "Keeper", "password": "station-pass-1",
		"roles": []any{map[string]any{"role_code": "station_storekeeper", "facility_id": f.site1}},
	}), 201)

	signIn := func(platform string) string {
		device := uuid.NewString()
		l := a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{
			"identifier": "0788940100", "password": "station-pass-1", "device_id": device}), 200)
		if platform != "" {
			a.expect(a.call("POST", "/api/v1/devices/register", str(l, "access_token"),
				map[string]any{"device_id": device, "platform": platform}), 200)
		}
		return str(l, "refresh_token")
	}
	// Makes every session look as if it was last renewed this long ago.
	age := func(d time.Duration) {
		if _, err := a.pool.Exec(context.Background(),
			`UPDATE refresh_tokens SET created_at = now() - make_interval(secs => $1) WHERE used_at IS NULL`, d.Seconds()); err != nil {
			t.Fatal(err)
		}
	}
	refresh := func(token string) resp {
		return a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": token})
	}
	signedOut := func(r resp) {
		t.Helper()
		if r.Code != 401 || r.Body["code"] != "session_idle" {
			t.Fatalf("expected an idle sign-out: %v", r)
		}
	}

	phone, iphone, web, unregistered := signIn("android"), signIn("ios"), signIn("web"), signIn("")
	age(6 * 24 * time.Hour)
	phone = str(a.expect(refresh(phone), 200), "refresh_token")
	a.expect(refresh(iphone), 200)
	signedOut(refresh(web))
	signedOut(refresh(unregistered))

	age(8 * 24 * time.Hour)
	signedOut(refresh(phone))
}
