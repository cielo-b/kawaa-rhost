package server_test

import (
	"testing"
	"time"
)

// A regulator sees only the cooperatives it was granted, and only the kinds of
// data granted for each. Everything else looks like it does not exist.
func TestRegulatorOversight(t *testing.T) {
	a := newAPI(t, time.Minute)
	root := a.token("root@kawaa.test", "root-password-123")

	coop := func(code, email string) string {
		res := a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": code, "name": code, "type": "cooperative",
			"admin": map[string]any{"email": email, "full_name": "Director", "password": "director-pass-123"},
		}), 201)
		return str(res, "id")
	}
	idA := coop("COOP-A", "a@coop.test")
	idB := coop("COOP-B", "b@coop.test")
	coopTok := a.token("a@coop.test", "director-pass-123")

	t.Run("access can only be given to a regulator, over cooperatives", func(t *testing.T) {
		a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": "NOT-REG", "name": "x", "type": "exporter",
			"regulator_access": []any{map[string]any{"cooperative_id": idA, "scopes": []any{"statistics"}}},
		}), 422)
		a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": "BAD-TARGET", "name": "x", "type": "regulator",
			"regulator_access": []any{map[string]any{"cooperative_id": "00000000-0000-0000-0000-000000000001", "scopes": []any{"statistics"}}},
		}), 422)
	})

	a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
		"code": "NCBA", "name": "NCBA", "type": "regulator",
		"admin": map[string]any{"email": "reg@ncba.test", "full_name": "Regulator", "password": "regulator-pass-123"},
		"regulator_access": []any{
			map[string]any{"cooperative_id": idA, "scopes": []any{"statistics", "farmers_members"}},
		},
	}), 201)
	reg := a.token("reg@ncba.test", "regulator-pass-123")

	t.Run("its administrator holds the regulator role, not the Director's", func(t *testing.T) {
		me := a.expect(a.call("GET", "/api/v1/members", reg, nil), 200)
		roles := items(me)[0].(map[string]any)["roles"].([]any)
		if len(roles) != 1 || roles[0].(map[string]any)["code"] != "regulator_admin" {
			t.Fatalf("roles = %v, want regulator_admin", roles)
		}
	})

	t.Run("an address that is taken is refused unless the person is meant", func(t *testing.T) {
		body := func(link bool) map[string]any {
			return map[string]any{
				"code": "NEAB", "name": "NEAB", "type": "regulator",
				"admin": map[string]any{"email": "a@coop.test", "full_name": "x", "password": "regulator-pass-123", "link_existing": link},
			}
		}
		a.expect(a.call("POST", "/api/v1/organizations", root, body(false)), 409)
		body2 := body(true)
		body2["code"] = "NEAB2"
		a.expect(a.call("POST", "/api/v1/organizations", root, body2), 201)
	})

	t.Run("it lists only the cooperatives it was granted", func(t *testing.T) {
		res := a.expect(a.call("GET", "/api/v1/oversight/cooperatives", reg, nil), 200)
		got := items(res)
		if len(got) != 1 || got[0].(map[string]any)["id"] != idA {
			t.Fatalf("cooperatives = %v, want only COOP-A", got)
		}
	})

	t.Run("it reads what was granted", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/report", reg, nil), 200)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/farmers", reg, nil), 200)
	})

	t.Run("farmers are paged and searchable", func(t *testing.T) {
		res := a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/farmers?limit=1&q=zzz", reg, nil), 200)
		if len(items(res)) != 0 {
			t.Fatalf("a search for nothing returned %v", items(res))
		}
		// A page, not a list inside a list: the dashboard reads items as an array.
		if _, ok := res.Body["next_cursor"]; !ok {
			t.Fatalf("farmers is not a page (no next_cursor): %s", res.Raw)
		}
	})

	t.Run("its access can be read and replaced", func(t *testing.T) {
		list := a.expect(a.call("GET", "/api/v1/organizations", root, nil), 200)
		var regID string
		for _, o := range items(list) {
			if m := o.(map[string]any); m["code"] == "NCBA" {
				regID = m["id"].(string)
				if m["level"] != "private" {
					t.Fatalf("level = %v, want the default, private", m["level"])
				}
			}
		}
		a.expect(a.call("PUT", "/api/v1/organizations/"+regID+"/regulator-access", root, map[string]any{
			"items": []any{map[string]any{"cooperative_id": idA, "scopes": []any{"prices_finance"}}},
		}), 200)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/finance", reg, nil), 200)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/farmers", reg, nil), 404)
		// Put it back for the cases below.
		a.expect(a.call("PUT", "/api/v1/organizations/"+regID+"/regulator-access", root, map[string]any{
			"items": []any{map[string]any{"cooperative_id": idA, "scopes": []any{"statistics", "farmers_members"}}},
		}), 200)
	})

	t.Run("details can be corrected, but not the code or type", func(t *testing.T) {
		res := a.expect(a.call("PUT", "/api/v1/organizations/"+idA+"/details", root, map[string]any{
			"type": "cooperative", "name": "Renamed", "level": "semi_private", "district": "Musanze", "contact_phone": "0788123456",
			"timezone": "Africa/Kigali", "default_currency": "rwf",
		}), 200)
		if res.Body["name"] != "Renamed" || res.Body["level"] != "semi_private" || res.Body["code"] != "COOP-A" ||
			res.Body["type"] != "cooperative" || res.Body["contact_phone"] != "+250788123456" || res.Body["default_currency"] != "RWF" {
			t.Fatalf("details = %v", res.Body)
		}
		a.expect(a.call("PUT", "/api/v1/organizations/"+idA+"/details", root, map[string]any{
			"type": "cooperative", "name": "x", "level": "public", "timezone": "Mars/Base", "default_currency": "RWF",
		}), 422)
	})

	t.Run("changing type clears the access that depended on it", func(t *testing.T) {
		other := a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": "TO-EXP", "name": "Later", "type": "cooperative",
		}), 201)
		otherID := str(other, "id")
		a.expect(a.call("PUT", "/api/v1/organizations/"+otherID+"/details", root, map[string]any{
			"type": "exporter", "name": "Later", "level": "private", "timezone": "Africa/Kigali", "default_currency": "RWF",
		}), 200)
		// An exporter is not a cooperative, so nothing can be granted over it any more.
		a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": "REG2", "name": "r", "type": "regulator",
			"regulator_access": []any{map[string]any{"cooperative_id": otherID, "scopes": []any{"statistics"}}},
		}), 422)
	})

	t.Run("a level can be chosen when registering", func(t *testing.T) {
		res := a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": "STATE-EXP", "name": "State exporter", "type": "exporter", "level": "public",
		}), 201)
		if res.Body["level"] != "public" {
			t.Fatalf("level = %v", res.Body["level"])
		}
		a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
			"code": "BAD-LVL", "name": "x", "type": "exporter", "level": "secret",
		}), 422)
	})

	t.Run("seasons can be listed and chosen", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/seasons", reg, nil), 200)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/report?season_id=00000000-0000-0000-0000-000000000001", reg, nil), 404)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/report?season_id=nope", reg, nil), 422)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idB+"/seasons", reg, nil), 404)
	})

	t.Run("it cannot read what was not granted", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/stock", reg, nil), 404)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/prices", reg, nil), 404)
	})

	t.Run("it cannot read a cooperative it was not granted", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idB+"/report", reg, nil), 404)
	})

	t.Run("a cooperative cannot use oversight", func(t *testing.T) {
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives", coopTok, nil), 403)
		a.expect(a.call("GET", "/api/v1/oversight/cooperatives/"+idA+"/report", coopTok, nil), 403)
	})
}
