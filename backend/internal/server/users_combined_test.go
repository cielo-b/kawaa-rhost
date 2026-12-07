package server_test

import (
	"testing"
	"time"
)

// The dashboard's combined Users screen deactivates a person by patching each
// profile they hold. This checks the three endpoints it calls agree about what
// "deactivated" means, and that a person who is both a member and an agent can
// be turned off through both.
func TestDeactivateAcrossProfiles(t *testing.T) {
	a := newAPI(t, time.Minute)
	rootTok := a.token("root@kawaa.test", "root-password-123")

	a.expect(a.call("POST", "/api/v1/organizations", rootTok, map[string]any{
		"code": "kopakama", "name": "KOPAKAMA", "type": "cooperative",
		"admin": map[string]any{
			"email": "director@kopakama.test", "full_name": "Director", "password": "director-pass-123",
		},
	}), 201)
	tok := a.token("director@kopakama.test", "director-pass-123")

	site := a.expect(a.call("POST", "/api/v1/facilities", tok, map[string]any{
		"code": "S1", "name": "Kinigi", "type": "collection_site",
	}), 201)
	siteID := str(site, "id")

	// A field agent, who is therefore also a member.
	agent := a.expect(a.call("POST", "/api/v1/agents", tok, map[string]any{
		"user": map[string]any{
			"full_name": "Eric Nsengimana", "phone": "0788111222", "password": "eric-pass-123",
		},
		"facility_ids": []any{siteID},
	}), 201)
	agentID := str(agent, "id")
	memberID, _ := agent.Body["member_id"].(string)
	if memberID == "" {
		t.Fatal("an agent should carry the member it was created for")
	}

	t.Run("the agent appears in both lists, as one person", func(t *testing.T) {
		// This is why the screen merges by member_id rather than concatenating.
		var found bool
		for _, m := range items(a.expect(a.call("GET", "/api/v1/members", tok, nil), 200)) {
			if m.(map[string]any)["id"] == memberID {
				found = true
			}
		}
		if !found {
			t.Fatal("the agent's membership should be in /members")
		}
	})

	t.Run("deactivating the agent profile ends their assignments", func(t *testing.T) {
		res := a.expect(a.call("PATCH", "/api/v1/agents/"+agentID, tok,
			map[string]any{"status": "inactive"}), 200)
		if res.Body["status"] != "inactive" {
			t.Fatalf("status = %v, want inactive", res.Body["status"])
		}
		assignments, _ := res.Body["assignments"].([]any)
		for _, as := range assignments {
			if as.(map[string]any)["ended_at"] == nil {
				t.Fatalf("every assignment should have ended: %s", res.Raw)
			}
		}
	})

	t.Run("the membership is still active, which is the mixed state", func(t *testing.T) {
		// The screen shows this as "Partly active" rather than rounding it.
		for _, m := range items(a.expect(a.call("GET", "/api/v1/members", tok, nil), 200)) {
			row := m.(map[string]any)
			if row["id"] == memberID && row["status"] != "active" {
				t.Fatalf("membership status = %v, want active", row["status"])
			}
		}
	})

	t.Run("suspending the membership too closes the dashboard", func(t *testing.T) {
		a.expect(a.call("PATCH", "/api/v1/members/"+memberID, tok,
			map[string]any{"status": "suspended", "reason": "left"}), 200)
		ericTok := a.token("0788111222", "eric-pass-123")
		a.expect(a.call("GET", "/api/v1/farmers", ericTok, nil), 403)
	})

	t.Run("activating does NOT restore the sites, so it is not symmetric", func(t *testing.T) {
		// endAssignment calls siteaccess.RevokeSiteRole, so deactivating an
		// agent takes away their site role grants, and setting the status back
		// to active does not put them back. Anything that offers an Activate
		// button has to say so, or it promises a restore it cannot do.
		a.expect(a.call("PATCH", "/api/v1/members/"+memberID, tok,
			map[string]any{"status": "active"}), 200)
		res := a.expect(a.call("PATCH", "/api/v1/agents/"+agentID, tok,
			map[string]any{"status": "active"}), 200)
		if res.Body["status"] != "active" {
			t.Fatalf("status = %v, want active", res.Body["status"])
		}
		assignments, _ := res.Body["assignments"].([]any)
		for _, as := range assignments {
			if as.(map[string]any)["ended_at"] == nil {
				t.Fatal("an ended assignment should stay ended after reactivating")
			}
		}

		// The membership works again, but with no site they still cannot read
		// that site's farmers: they must be assigned a site afresh.
		ericTok := a.token("0788111222", "eric-pass-123")
		a.expect(a.call("GET", "/api/v1/farmers", ericTok, nil), 403)

		// Assigning a site again is what truly restores them.
		// Assigning a site is idempotent-ish and answers 200, not 201.
		a.expect(a.call("POST", "/api/v1/agents/"+agentID+"/assignments", tok,
			map[string]any{"facility_id": siteID}), 200)
		restored := a.token("0788111222", "eric-pass-123")
		a.expect(a.call("GET", "/api/v1/farmers", restored, nil), 200)
	})

	t.Run("a transporter with no login is still deactivatable", func(t *testing.T) {
		tr := a.expect(a.call("POST", "/api/v1/transporters", tok, map[string]any{
			"name": "Jean Bosco", "kind": "individual", "vehicle_type": "motorcycle",
			"facility_ids": []any{siteID},
		}), 201)
		if tr.Body["has_login"] != false {
			t.Fatalf("has_login = %v, want false with no password", tr.Body["has_login"])
		}
		if tr.Body["member_id"] != nil {
			t.Fatalf("member_id = %v, want null: they are their own row", tr.Body["member_id"])
		}
		a.expect(a.call("PATCH", "/api/v1/transporters/"+str(tr, "id"), tok,
			map[string]any{"status": "inactive"}), 200)
	})
}
