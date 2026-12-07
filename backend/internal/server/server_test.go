package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/modules/identity"
	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/ids"
	"kawaa/internal/platform/objectstore"
	"kawaa/internal/platform/testdb"
	"kawaa/internal/server"
)

// testAppDir is where the API looks for the Android app; a test that needs one sets it.
var testAppDir string

type api struct {
	t    *testing.T
	h    http.Handler
	pool *pgxpool.Pool
}

func newAPI(t *testing.T, reuseGrace time.Duration) *api {
	t.Helper()
	return newAPIWithStore(t, reuseGrace, nil)
}

// newAPIWithStore is newAPI with somewhere to keep attached files.
func newAPIWithStore(t *testing.T, reuseGrace time.Duration, store objectstore.Store) *api {
	t.Helper()
	pool := testdb.New(t)
	cfg := config.Config{
		Env:               "test",
		JWTSecret:         []byte(strings.Repeat("k", 32)),
		AccessTokenTTL:    15 * time.Minute,
		RefreshTokenTTL:   30 * 24 * time.Hour,
		RefreshReuseGrace: reuseGrace,
		PhoneIdleTimeout:  7 * 24 * time.Hour,
		DataKey:           []byte(strings.Repeat("d", 32)),
		AppDir:            testAppDir,
	}
	h, err := server.New(server.Deps{Cfg: cfg, Pool: pool, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := identity.CreatePlatformAdmin(context.Background(), pool, "root@kawaa.test", "", "Platform Root", "root-password-123"); err != nil {
		t.Fatal(err)
	}
	return &api{t: t, h: h, pool: pool}
}

type resp struct {
	Code int
	Body map[string]any
	Raw  string
}

// call sends a request. A cooperative made here gets a Director as its first member: most tests need
// somebody who runs all of it, and in real use the Org Admin the platform makes appoints one.
// TestOrgAdmin uses send, and sees what the platform really makes.
func (a *api) call(method, path, token string, body any) resp {
	a.t.Helper()
	r := a.send(method, path, token, body)
	if method == "POST" && path == "/api/v1/organizations" && r.Code == 201 {
		a.makeDirector(str(r, "id"))
	}
	return r
}

func (a *api) makeDirector(orgID string) {
	a.t.Helper()
	ctx := context.Background()
	if err := db.InTx(ctx, a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		// Replaced rather than updated: the application may only add and remove role grants.
		_, err := tx.Exec(ctx,
			`WITH was AS (
			   DELETE FROM member_roles WHERE organization_id = $1
			      AND role_id = (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'user_admin')
			   RETURNING id, organization_id, member_id
			 )
			 INSERT INTO member_roles (id, organization_id, member_id, role_id)
			 SELECT gen_random_uuid(), organization_id, member_id,
			        (SELECT id FROM roles WHERE organization_id IS NULL AND code = 'organization_admin')
			   FROM was`, orgID)
		return err
	}); err != nil {
		a.t.Fatal(err)
	}
}

func (a *api) send(method, path, token string, body any) resp {
	a.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	out := resp{Code: rec.Code, Raw: rec.Body.String()}
	_ = json.Unmarshal(rec.Body.Bytes(), &out.Body)
	return out
}

func (a *api) expect(r resp, code int) resp {
	a.t.Helper()
	if r.Code != code {
		a.t.Fatalf("expected HTTP %d, got %d: %s", code, r.Code, r.Raw)
	}
	return r
}

func (a *api) login(identifier, password string) resp {
	a.t.Helper()
	return a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{"identifier": identifier, "password": password}), 200)
}

func (a *api) token(identifier, password string) string {
	a.t.Helper()
	return a.login(identifier, password).Body["access_token"].(string)
}

func str(r resp, key string) string {
	s, _ := r.Body[key].(string)
	return s
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func items(r resp) []any {
	v, _ := r.Body["items"].([]any)
	return v
}

func TestTenantIsolationAndSiteScoping(t *testing.T) {
	a := newAPI(t, time.Minute)

	// Platform admin creates two cooperatives, each with its own administrator.
	root := a.login("root@kawaa.test", "root-password-123")
	if root.Body["active_organization_id"] != nil {
		t.Fatal("platform admin should start in platform mode")
	}
	rootTok := str(root, "access_token")
	orgA := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "coop-a", "name": "Cooperative A", "type": "cooperative",
		"district": "Musanze", "sector": "Kinigi", "cell": "Nyabigoma",
		"contact_name": "Jeanne Mukamana", "contact_phone": "0788123456", "contact_email": "Office@Coop-A.test",
		"admin": map[string]any{"email": "Admin-A@kawaa.test", "full_name": "Admin A", "password": "password-a-123"},
	}), 201)
	if str(orgA, "code") != "COOP-A" {
		t.Fatalf("code should be normalized, got %q", str(orgA, "code"))
	}
	// Where it is and who to call come back on the organization, with the phone
	// in E.164 and the email lower-cased so one office is never two contacts.
	if str(orgA, "district") != "Musanze" || str(orgA, "sector") != "Kinigi" || str(orgA, "cell") != "Nyabigoma" ||
		str(orgA, "contact_name") != "Jeanne Mukamana" || str(orgA, "contact_phone") != "+250788123456" ||
		str(orgA, "contact_email") != "office@coop-a.test" {
		t.Fatalf("location and contact should be stored: %s", orgA.Raw)
	}
	// A number that is not a phone number is refused rather than stored.
	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "COOP-BAD", "name": "Bad contact", "type": "cooperative", "contact_phone": "12",
	}), 422)
	// An organization with nowhere recorded is still allowed: the fields are optional.
	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "COOP-BARE", "name": "No location", "type": "cooperative",
	}), 201)
	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "COOP-B", "name": "Cooperative B", "type": "cooperative",
		"admin": map[string]any{"email": "admin-b@kawaa.test", "full_name": "Admin B", "password": "password-b-123"},
	}), 201)
	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{"code": "COOP-A", "name": "Dup", "type": "cooperative"}), 409)

	// Admin A is auto-switched into Cooperative A (their only organization).
	loginA := a.login("admin-a@kawaa.test", "password-a-123")
	if loginA.Body["active_organization_id"] != str(orgA, "id") {
		t.Fatalf("admin A should be in org A: %s", loginA.Raw)
	}
	tokA := str(loginA, "access_token")
	a.expect(a.call("POST", "/api/v1/organizations", tokA, map[string]any{"code": "X1", "name": "X", "type": "other"}), 403)

	site1 := a.expect(a.call("POST", "/api/v1/facilities", tokA, map[string]any{
		"code": "msz-1", "name": "Musanze Site 1", "type": "collection_site",
		"location": map[string]any{"lat": -1.4996, "lng": 29.6344},
	}), 201)
	site2 := a.expect(a.call("POST", "/api/v1/facilities", tokA, map[string]any{"code": "MSZ-2", "name": "Musanze Site 2", "type": "collection_site"}), 201)
	a.expect(a.call("POST", "/api/v1/facilities", tokA, map[string]any{"code": "MSZ-1", "name": "Duplicate", "type": "collection_site"}), 409)
	a.expect(a.call("POST", "/api/v1/facilities", tokA, map[string]any{"code": "MSZ-3", "name": "Bad", "type": "spaceport"}), 422)
	site1ID, site2ID := str(site1, "id"), str(site2, "id")
	if loc, _ := site1.Body["location"].(map[string]any); loc == nil || loc["lat"].(float64) != -1.4996 {
		t.Fatalf("location not stored: %s", site1.Raw)
	}

	// Admin B cannot see, read or modify Cooperative A's facilities.
	tokB := a.token("admin-b@kawaa.test", "password-b-123")
	if n := len(items(a.expect(a.call("GET", "/api/v1/facilities", tokB, nil), 200))); n != 0 {
		t.Fatalf("org B should see no facilities, saw %d", n)
	}
	a.expect(a.call("GET", "/api/v1/facilities/"+site1ID, tokB, nil), 404)
	a.expect(a.call("PATCH", "/api/v1/facilities/"+site1ID, tokB, map[string]any{"name": "hijacked"}), 404)

	// A site manager limited to Site 1 only sees Site 1.
	a.expect(a.call("POST", "/api/v1/members", tokA, map[string]any{
		"phone": "0788 000 001", "full_name": "Site Manager", "password": "manager-pass-1",
		"roles": []any{map[string]any{"role_code": "collection_site_manager", "facility_id": site1ID}},
	}), 201)
	tokMgr := a.token("+250788000001", "manager-pass-1")
	list := items(a.expect(a.call("GET", "/api/v1/facilities", tokMgr, nil), 200))
	if len(list) != 1 || list[0].(map[string]any)["id"] != site1ID {
		t.Fatalf("manager should only see site 1: %v", list)
	}
	a.expect(a.call("GET", "/api/v1/facilities/"+site2ID, tokMgr, nil), 404)
	a.expect(a.call("POST", "/api/v1/facilities", tokMgr, map[string]any{"code": "S9", "name": "S9", "type": "collection_site"}), 403)
	a.expect(a.call("POST", "/api/v1/members", tokMgr, map[string]any{"email": "x@kawaa.test", "full_name": "X", "password": "password-x-1",
		"roles": []any{map[string]any{"role_code": "field_agent"}}}), 403)

	me := a.expect(a.call("GET", "/api/v1/me", tokMgr, nil), 200)
	foundScoped := false
	for _, p := range me.Body["permissions"].([]any) {
		pm := p.(map[string]any)
		if pm["code"] == "facility.read" {
			ids := pm["facility_ids"].([]any)
			foundScoped = pm["all_facilities"] == false && len(ids) == 1 && ids[0] == site1ID
		}
	}
	if !foundScoped {
		t.Fatalf("me should show facility.read limited to site 1: %s", me.Raw)
	}

	// Assigning a facility from another organization is rejected.
	a.expect(a.call("POST", "/api/v1/members", tokB, map[string]any{
		"email": "agent-b@kawaa.test", "full_name": "Agent B", "password": "agent-pass-1",
		"roles": []any{map[string]any{"role_code": "field_agent", "facility_id": site1ID}},
	}), 422)

	// Validation errors use JSON field names.
	bad := a.expect(a.call("POST", "/api/v1/facilities", tokA, map[string]any{"name": "No code", "type": "collection_site"}), 422)
	if !strings.Contains(bad.Raw, `"field":"code"`) {
		t.Fatalf("expected field error for code: %s", bad.Raw)
	}
}

// Suspending an organization must lock its people out at once, not merely set
// a flag: RequireOrg reloads the status on every request.
func TestSuspendingAnOrganizationLocksItsMembersOut(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")
	org := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "COOP-S", "name": "Cooperative S", "type": "cooperative",
		"admin": map[string]any{"email": "admin-s@kawaa.test", "full_name": "Admin S", "password": "password-s-123"},
	}), 201)
	orgID := str(org, "id")

	adminTok := a.token("admin-s@kawaa.test", "password-s-123")
	a.expect(a.call("GET", "/api/v1/facilities", adminTok, nil), 200)

	// Only a platform administrator may change it.
	a.expect(a.call("PATCH", "/api/v1/organizations/"+orgID, adminTok, map[string]any{"status": "suspended"}), 403)

	suspended := a.expect(a.call("PATCH", "/api/v1/organizations/"+orgID, rootTok,
		map[string]any{"status": "suspended", "reason": "unpaid subscription"}), 200)
	if str(suspended, "status") != "suspended" {
		t.Fatalf("expected suspended: %s", suspended.Raw)
	}

	// The token the admin already holds stops working, without waiting for it
	// to expire, and they cannot sign in again either.
	a.expect(a.call("GET", "/api/v1/facilities", adminTok, nil), 403)
	if r := a.call("POST", "/api/v1/auth/login", "",
		map[string]any{"identifier": "admin-s@kawaa.test", "password": "password-s-123"}); r.Code == 200 {
		me := a.expect(a.call("GET", "/api/v1/me", str(r, "access_token"), nil), 200)
		if len(me.Body["permissions"].([]any)) != 0 {
			t.Fatalf("a suspended organization must grant nothing: %s", me.Raw)
		}
	}

	// Saying it twice is a conflict rather than a silent no-op.
	a.expect(a.call("PATCH", "/api/v1/organizations/"+orgID, rootTok, map[string]any{"status": "suspended"}), 409)
	// `closed` is not offered through the API.
	a.expect(a.call("PATCH", "/api/v1/organizations/"+orgID, rootTok, map[string]any{"status": "closed"}), 422)

	// Putting it back restores access exactly as it was; nothing was deleted.
	a.expect(a.call("PATCH", "/api/v1/organizations/"+orgID, rootTok, map[string]any{"status": "active"}), 200)
	a.expect(a.call("GET", "/api/v1/facilities", a.token("admin-s@kawaa.test", "password-s-123"), nil), 200)
}

func TestMemberManagersCannotEscalatePrivileges(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")
	org := a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "COOP-A", "name": "Cooperative A", "type": "cooperative",
		"admin": map[string]any{"email": "admin@kawaa.test", "full_name": "Admin", "password": "password-123"},
	}), 201)

	// A custom organization role that can only manage members.
	orgID := str(org, "id")
	err := db.InTx(context.Background(), a.pool, db.Scope{OrgID: mustUUID(t, orgID)}, func(tx pgx.Tx) error {
		roleID := ids.New()
		if _, err := tx.Exec(context.Background(), `INSERT INTO roles (id, organization_id, code, name) VALUES ($1, $2, 'hr', 'HR')`, roleID, orgID); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `INSERT INTO role_permissions (role_id, permission_code) VALUES ($1, 'member.read'), ($1, 'member.manage')`, roleID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	adminTok := a.token("admin@kawaa.test", "password-123")
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "hr@kawaa.test", "full_name": "HR", "password": "hr-password-1",
		"roles": []any{map[string]any{"role_code": "hr"}},
	}), 201)
	a.expect(a.call("POST", "/api/v1/members", adminTok, map[string]any{
		"email": "hr@kawaa.test", "roles": []any{map[string]any{"role_code": "hr"}},
	}), 409)

	hrTok := a.token("hr@kawaa.test", "hr-password-1")
	esc := a.expect(a.call("POST", "/api/v1/members", hrTok, map[string]any{
		"email": "friend@kawaa.test", "full_name": "Friend", "password": "friend-pass-1",
		"roles": []any{map[string]any{"role_code": "organization_admin"}},
	}), 403)
	if str(esc, "code") != "privilege_escalation" {
		t.Fatalf("expected privilege_escalation: %s", esc.Raw)
	}
	// Granting a role within their own permissions is allowed.
	a.expect(a.call("POST", "/api/v1/members", hrTok, map[string]any{
		"email": "friend@kawaa.test", "full_name": "Friend", "password": "friend-pass-1",
		"roles": []any{map[string]any{"role_code": "hr"}},
	}), 201)

	members := items(a.expect(a.call("GET", "/api/v1/members?limit=2", adminTok, nil), 200))
	if len(members) != 2 {
		t.Fatalf("expected a page of 2 members, got %d", len(members))
	}
}

func TestRefreshTokenRotationAndReuseDetection(t *testing.T) {
	a := newAPI(t, 0) // no grace window: any reuse is theft
	first := a.login("root@kawaa.test", "root-password-123")
	r1 := str(first, "refresh_token")

	second := a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r1}), 200)
	r2 := str(second, "refresh_token")
	if r2 == "" || r2 == r1 {
		t.Fatal("refresh must rotate the token")
	}

	reuse := a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r1}), 401)
	if str(reuse, "code") != "refresh_token_reused" {
		t.Fatalf("expected reuse detection: %s", reuse.Raw)
	}
	// Reuse revoked the whole family, including the legitimate newest token.
	a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r2}), 401)
	a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": "garbage"}), 401)
}

func TestRefreshRetryWithinGraceWindow(t *testing.T) {
	a := newAPI(t, time.Minute)
	r1 := str(a.login("root@kawaa.test", "root-password-123"), "refresh_token")

	lost := str(a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r1}), 200), "refresh_token")
	// The response carrying `lost` never reached the phone; it retries with r1.
	retry := str(a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": r1}), 200), "refresh_token")

	a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": lost}), 401)
	a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": retry}), 200)
}

func TestLoginFailuresAndLogout(t *testing.T) {
	a := newAPI(t, time.Minute)
	bad := a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{"identifier": "root@kawaa.test", "password": "nope"}), 401)
	unknown := a.expect(a.call("POST", "/api/v1/auth/login", "", map[string]any{"identifier": "ghost@kawaa.test", "password": "nope"}), 401)
	if str(bad, "code") != str(unknown, "code") {
		t.Fatal("wrong password and unknown user must look identical")
	}
	a.expect(a.call("GET", "/api/v1/me", "", nil), 401)
	a.expect(a.call("GET", "/api/v1/me", "not-a-token", nil), 401)

	l := a.login("ROOT@kawaa.test", "root-password-123") // email is case-insensitive
	tok, refresh := str(l, "access_token"), str(l, "refresh_token")
	a.expect(a.call("GET", "/api/v1/facilities", tok, nil), 403) // no active organization
	a.expect(a.call("POST", "/api/v1/auth/logout", tok, nil), 204)
	a.expect(a.call("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh}), 401)
}
