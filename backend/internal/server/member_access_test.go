package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// A locked member is let back in, and a forgotten password is replaced, by somebody who manages
// people; never one's own, and never an account another organization also uses.
func TestMemberUnlockAndPasswordReset(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	member := a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
		"email": "clerk@kawaa.test", "full_name": "Clerk", "password": "first-pass-1",
		"roles": []any{map[string]any{"role_code": "finance_officer"}},
	}), 201)
	id := str(member, "id")
	if err := db.InTx(context.Background(), a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE users SET locked_until = now() + interval '1 hour' WHERE email = 'clerk@kawaa.test'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	locked := func() any {
		for _, x := range items(a.expect(a.call("GET", "/api/v1/members?limit=200", f.adminTok, nil), 200)) {
			if m := x.(map[string]any); m["id"] == id {
				return m["locked_until"]
			}
		}
		t.Fatal("member missing")
		return nil
	}
	login := func(password string) resp {
		return a.call("POST", "/api/v1/auth/login", "", map[string]any{"identifier": "clerk@kawaa.test", "password": password})
	}
	if locked() == nil {
		t.Fatal("the list says who is locked")
	}
	a.expect(a.call("POST", "/api/v1/members/"+id+"/unlock", f.finTok, nil), 403)
	a.expect(a.call("POST", "/api/v1/members/"+id+"/unlock", f.adminTok, nil), 204)
	if locked() != nil {
		t.Fatal("unlocked")
	}
	a.expect(login("first-pass-1"), 200)

	reset := func(tok, member, password string) resp {
		return a.call("POST", "/api/v1/members/"+member+"/password", tok, map[string]any{"password": password})
	}
	a.expect(reset(f.adminTok, id, "short"), 422)
	a.expect(reset(f.adminTok, id, "second-pass-2"), 204)
	a.expect(login("first-pass-1"), 401)
	a.expect(login("second-pass-2"), 200)

	me := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "member_id")
	a.expect(reset(f.adminTok, me, "another-pass-3"), 422)

	// Once the person also works for another cooperative, the password is no longer this one's to set.
	other, _, _ := coop(a, "COOP-Z", "admin-z@kawaa.test")
	a.expect(a.call("POST", "/api/v1/members", other, map[string]any{
		"email": "clerk@kawaa.test", "full_name": "Clerk", "roles": []any{map[string]any{"role_code": "finance_officer"}},
	}), 201)
	a.expect(reset(f.adminTok, id, "third-pass-3"), 403)
	a.expect(a.call("POST", "/api/v1/members/"+id+"/2fa/reset", f.adminTok, nil), 403)
}
