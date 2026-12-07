package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// farmer_duplicate_ids runs as the schema owner, past row-level security, so it
// has to keep organizations apart by itself.
func TestFarmerDuplicateSearchKeepsOrganizationsApart(t *testing.T) {
	a := newAPI(t, time.Minute)
	root := a.token("root@kawaa.test", "root-password-123")

	type coop struct {
		org    uuid.UUID
		farmer uuid.UUID
		token  string
		body   map[string]any
	}
	register := func(code, email string) coop {
		t.Helper()
		org := a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": code, "name": code, "type": "cooperative",
			"admin": map[string]any{"email": email, "full_name": "Director", "password": "password-a-123"},
		}), 201)
		tok := a.token(email, "password-a-123")
		site := a.expect(a.call("POST", "/api/v1/facilities", tok, map[string]any{"code": "S1", "name": "Site", "type": "collection_site"}), 201)
		body := map[string]any{"full_name": "Mukamana Jeanne", "phone": "0788123123", "home_facility_id": str(site, "id")}
		f := a.expect(a.call("POST", "/api/v1/farmers", tok, body), 201)
		return coop{org: mustUUID(t, str(org, "id")), farmer: mustUUID(t, str(f, "id")), token: tok, body: body}
	}
	// The second registers the same person: the first's farmer must not stand in its way.
	one := register("coop-one", "one@coop.test")
	two := register("coop-two", "two@coop.test")

	// Within a cooperative it is still found, whichever order the names come in.
	one.body["full_name"], one.body["phone"] = "Jeanne Mukamana", ""
	dup := a.expect(a.call("POST", "/api/v1/farmers", one.token, one.body), 409)
	if str(dup, "code") != "possible_duplicate" {
		t.Fatalf("duplicate: %s", dup.Raw)
	}

	find := func(scope db.Scope, org uuid.UUID) []uuid.UUID {
		t.Helper()
		var found []uuid.UUID
		err := db.InTx(context.Background(), a.pool, scope, func(tx pgx.Tx) error {
			rows, err := tx.Query(context.Background(),
				`SELECT * FROM farmer_duplicate_ids($1, 'jeanne mukamana', '+250788123123', '', $2)`, org, uuid.Nil)
			if err != nil {
				return err
			}
			found, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if got := find(db.Scope{OrgID: one.org}, one.org); len(got) != 1 || got[0] != one.farmer {
		t.Fatalf("own organization: %v, want %v", got, one.farmer)
	}
	if got := find(db.Scope{OrgID: one.org}, two.org); len(got) != 0 {
		t.Fatalf("another organization's farmers were answered: %v", got)
	}
	if got := find(db.Scope{}, two.org); len(got) != 0 {
		t.Fatalf("with no organization in scope: %v", got)
	}
	if got := find(db.Scope{PlatformAdmin: true}, two.org); len(got) != 1 || got[0] != two.farmer {
		t.Fatalf("a platform administrator: %v, want %v", got, two.farmer)
	}

	// The name search does the same.
	search := func(scope db.Scope, org uuid.UUID, patterns ...string) []uuid.UUID {
		t.Helper()
		var found []uuid.UUID
		err := db.InTx(context.Background(), a.pool, scope, func(tx pgx.Tx) error {
			rows, err := tx.Query(context.Background(), `SELECT * FROM farmer_name_ids($1, $2)`, org, patterns)
			if err != nil {
				return err
			}
			found, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if got := search(db.Scope{OrgID: one.org}, one.org, "%jean%", "%mukam%"); len(got) != 1 || got[0] != one.farmer {
		t.Fatalf("searching own organization: %v, want %v", got, one.farmer)
	}
	if got := search(db.Scope{OrgID: one.org}, one.org, "%jean%", "%nobody%"); len(got) != 0 {
		t.Fatalf("every word has to match: %v", got)
	}
	if got := search(db.Scope{OrgID: one.org}, two.org, "%jean%"); len(got) != 0 {
		t.Fatalf("another organization's farmers were searched: %v", got)
	}
	if got := search(db.Scope{}, two.org, "%jean%"); len(got) != 0 {
		t.Fatalf("searched with no organization in scope: %v", got)
	}
	if got := search(db.Scope{PlatformAdmin: true}, two.org, "%jean%"); len(got) != 1 {
		t.Fatalf("a platform administrator searching: %v", got)
	}
	// And through the API, words in either order, only the caller's own.
	res := items(a.expect(a.call("GET", "/api/v1/farmers?search=jean+muka", one.token, nil), 200))
	if len(res) != 1 || res[0].(map[string]any)["id"] != one.farmer.String() {
		t.Fatalf("search through the API: %v", res)
	}
	// Too short for the index, and still only the caller's own.
	res = items(a.expect(a.call("GET", "/api/v1/farmers?search=mu", one.token, nil), 200))
	if len(res) != 1 || res[0].(map[string]any)["id"] != one.farmer.String() {
		t.Fatalf("a two-letter search: %v", res)
	}
}
