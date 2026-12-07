package server_test

import (
	"fmt"
	"testing"
	"time"
)

// Lists of things that are added over time come newest first, and paging through them by cursor
// visits every one exactly once. Ids are time-ordered, so "newest" is the highest id, and the cursor
// asks for what comes before the last one seen.
func TestListsAreNewestFirst(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)

	// walk reads a whole list a page of two at a time and returns the ids in the order met.
	walk := func(path string) []string {
		var out []string
		cursor := ""
		for i := 0; i < 20; i++ {
			sep := "?"
			if len(path) > 0 && containsQuery(path) {
				sep = "&"
			}
			url := path + sep + "limit=2"
			if cursor != "" {
				url += "&cursor=" + cursor
			}
			r := a.expect(a.call("GET", url, f.adminTok, nil), 200)
			for _, it := range items(r) {
				out = append(out, it.(map[string]any)["id"].(string))
			}
			next, _ := r.Body["next_cursor"].(string)
			if next == "" {
				return out
			}
			cursor = next
		}
		t.Fatalf("%s: the pages never ended", path)
		return nil
	}
	// newestFirst checks the walk met the ids oldest-created-last, each exactly once.
	newestFirst := func(name string, path string, created []string) {
		t.Helper()
		got := walk(path)
		// Whatever existed before the test's own records (the admin, the field agent) comes last.
		if len(got) < len(created) {
			t.Fatalf("%s: %d came back, %d were created", name, len(got), len(created))
		}
		for i, id := range created {
			if want := got[i]; want != id {
				t.Fatalf("%s: position %d should be the newest of what was added (%s), got %s\n all: %v", name, i, id, want, got)
			}
		}
		seen := map[string]bool{}
		for _, id := range got {
			if seen[id] {
				t.Fatalf("%s: %s appeared twice while paging", name, id)
			}
			seen[id] = true
		}
		// Reading it in one page gives the same order as paging through it.
		whole := a.expect(a.call("GET", path+queryJoin(path)+"limit=200", f.adminTok, nil), 200)
		for i, it := range items(whole) {
			if i < len(got) && it.(map[string]any)["id"] != got[i] {
				t.Fatalf("%s: paging and one big page disagree at %d", name, i)
			}
		}
	}
	// reverse turns the order things were created in into the order they should be listed.
	reverse := func(ids []string) []string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[len(ids)-1-i] = id
		}
		return out
	}

	var farmers, agents, transporters, members, sites []string
	for i := 0; i < 5; i++ {
		farmers = append(farmers, str(a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{
			"full_name": fmt.Sprintf("Farmer %d", i), "home_facility_id": f.site1, "phone": fmt.Sprintf("07884000%02d", i)}), 201), "id"))
	}
	for i := 0; i < 4; i++ {
		agents = append(agents, str(a.expect(a.call("POST", "/api/v1/agents", f.adminTok, map[string]any{
			"user":         map[string]any{"phone": fmt.Sprintf("07885000%02d", i), "full_name": fmt.Sprintf("Agent %d", i), "password": "agent-pass-1"},
			"facility_ids": []string{f.site1}}), 201), "id"))
		transporters = append(transporters, str(a.expect(a.call("POST", "/api/v1/transporters", f.adminTok, map[string]any{
			"name": fmt.Sprintf("Carrier %d", i), "phone": fmt.Sprintf("07886000%02d", i), "vehicle_type": "truck", "facility_ids": []string{f.site1}}), 201), "id"))
		sites = append(sites, str(a.expect(a.call("POST", "/api/v1/facilities", f.adminTok, map[string]any{
			"code": fmt.Sprintf("N%d", i), "name": fmt.Sprintf("New site %d", i), "type": "collection_site"}), 201), "id"))
	}
	for i := 0; i < 4; i++ {
		members = append(members, str(a.expect(a.call("POST", "/api/v1/members", f.adminTok, map[string]any{
			"phone": fmt.Sprintf("07887000%02d", i), "full_name": fmt.Sprintf("Member %d", i), "password": "member-pass-1",
			"roles": []any{map[string]any{"role_code": "auditor"}}}), 201), "id"))
	}

	newestFirst("farmers", "/api/v1/farmers", reverse(farmers))
	newestFirst("agents", "/api/v1/agents", reverse(agents))
	newestFirst("transporters", "/api/v1/transporters", reverse(transporters))
	newestFirst("sites", "/api/v1/facilities", reverse(sites))
	newestFirst("members", "/api/v1/members", reverse(members))

	// Searching a farmer by name still puts the best match first, not the newest.
	a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Esperance Mukamana", "home_facility_id": f.site1}), 201)
	a.expect(a.call("POST", "/api/v1/farmers", f.adminTok, map[string]any{"full_name": "Esperance", "home_facility_id": f.site1}), 201)
	best := items(a.expect(a.call("GET", "/api/v1/farmers?search=Esperance", f.adminTok, nil), 200))
	if len(best) != 2 || best[0].(map[string]any)["full_name"] != "Esperance" {
		t.Fatalf("a name search keeps the closest match first: %v", best)
	}
}

func containsQuery(path string) bool {
	for _, c := range path {
		if c == '?' {
			return true
		}
	}
	return false
}

func queryJoin(path string) string {
	if containsQuery(path) {
		return "&"
	}
	return "?"
}
