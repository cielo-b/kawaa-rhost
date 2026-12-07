package server_test

import (
	"testing"
	"time"
)

// The audit log is read back newest first, filtered, and only by whoever holds audit.read.
func TestAuditLogs(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)

	all := a.expect(a.call("GET", "/api/v1/audit-logs", f.adminTok, nil), 200)
	items, _ := all.Body["items"].([]any)
	if len(items) < 2 {
		t.Fatalf("setting up should have left entries: %s", all.Raw)
	}
	first := items[0].(map[string]any)
	second := items[1].(map[string]any)
	if first["id"].(string) < second["id"].(string) {
		t.Fatalf("newest should come first: %s", all.Raw)
	}
	if first["actor_name"] == nil || first["action"] == nil || first["data"] == nil {
		t.Fatalf("an entry names who did what: %v", first)
	}

	// A page, then the next.
	one := a.expect(a.call("GET", "/api/v1/audit-logs?limit=1", f.adminTok, nil), 200)
	next := str(one, "next_cursor")
	rest := a.expect(a.call("GET", "/api/v1/audit-logs?limit=1&cursor="+next, f.adminTok, nil), 200)
	if got := rest.Body["items"].([]any)[0].(map[string]any)["id"]; got != second["id"] {
		t.Fatalf("the cursor should lead to the next entry: %v vs %v", got, second["id"])
	}

	// An action filter, with a trailing dot meaning a prefix.
	action := first["action"].(string)
	only := a.expect(a.call("GET", "/api/v1/audit-logs?action="+action, f.adminTok, nil), 200)
	for _, v := range only.Body["items"].([]any) {
		if v.(map[string]any)["action"] != action {
			t.Fatalf("only %s expected: %s", action, only.Raw)
		}
	}
	a.expect(a.call("GET", "/api/v1/audit-logs?actor_user_id=nope", f.adminTok, nil), 400)

	// Not everybody may read it.
	a.expect(a.call("GET", "/api/v1/audit-logs", f.agentTok, nil), 403)
}
