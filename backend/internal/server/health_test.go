package server_test

import (
	"strings"
	"testing"
	"time"
)

func TestPlatformHealthIsTheSystemTiersAlone(t *testing.T) {
	a := newAPI(t, time.Minute)
	root := a.token("root@kawaa.test", "root-password-123")

	a.expect(a.call("GET", "/api/v1/platform/health", "", nil), 401)

	a.expect(a.call("POST", "/api/v1/admins", root, map[string]any{
		"level": "national",
		"user":  map[string]any{"email": "national@kawaa.test", "full_name": "National Admin", "password": "national-password-1"},
	}), 201)
	a.expect(a.call("GET", "/api/v1/platform/health", a.token("national@kawaa.test", "national-password-1"), nil), 403)

	r := a.expect(a.call("GET", "/api/v1/platform/health", root, nil), 200)
	if str(r, "status") != "ok" {
		t.Fatalf("status: %s", r.Raw)
	}
	want := map[string]string{"database": "ok", "redis": "off", "file_store": "off"}
	services, _ := r.Body["services"].([]any)
	if len(services) != len(want) {
		t.Fatalf("services: %s", r.Raw)
	}
	for _, v := range services {
		s := v.(map[string]any)
		if want[s["key"].(string)] != s["status"] {
			t.Fatalf("service %v: %s", s, r.Raw)
		}
	}
	database := r.Body["database"].(map[string]any)
	if database["version"] == "" || database["size_bytes"].(float64) <= 0 {
		t.Fatalf("database: %s", r.Raw)
	}
	storage := r.Body["storage"].(map[string]any)
	tables, _ := storage["largest_tables"].([]any)
	if storage["disk_total_bytes"].(float64) <= 0 || storage["disk_free_bytes"].(float64) > storage["disk_total_bytes"].(float64) ||
		storage["attached_files"] != float64(0) || len(tables) != 5 {
		t.Fatalf("storage: %s", r.Raw)
	}
	// Two sign-ins and the new admin: the health requests themselves are not counted.
	traffic := r.Body["traffic"].(map[string]any)
	if traffic["requests"].(float64) != 3 || traffic["server_errors"].(float64) != 0 {
		t.Fatalf("traffic: %s", r.Raw)
	}
	// The sign-ins ran statements; the health page's own are left out.
	queries, _ := r.Body["slow_queries"].([]any)
	if len(queries) == 0 || len(queries) > 10 {
		t.Fatalf("slow queries: %s", r.Raw)
	}
	for _, v := range queries {
		q := v.(map[string]any)
		if q["calls"].(float64) < 1 || q["max_ms"].(float64) < q["average_ms"].(float64) ||
			strings.Contains(q["sql"].(string), "pg_database_size") || strings.Contains(q["sql"].(string), "root@kawaa.test") {
			t.Fatalf("slow query %v: %s", q, r.Raw)
		}
	}

	r = a.expect(a.call("GET", "/api/v1/platform/health?query_sort=calls&query_search=REFRESH_tokens", root, nil), 200)
	found, _ := r.Body["slow_queries"].([]any)
	if len(found) == 0 {
		t.Fatalf("search: %s", r.Raw)
	}
	last := found[0].(map[string]any)["calls"].(float64)
	for _, v := range found {
		q := v.(map[string]any)
		if !strings.Contains(q["sql"].(string), "refresh_tokens") || q["calls"].(float64) > last {
			t.Fatalf("filtered %v: %s", q, r.Raw)
		}
		last = q["calls"].(float64)
	}
	a.expect(a.call("GET", "/api/v1/platform/health?query_sort=name", root, nil), 422)
}
