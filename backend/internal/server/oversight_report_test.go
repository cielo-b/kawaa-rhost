package server_test

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"kawaa/internal/platform/db"
)

// regulatorOver registers a regulator granted the scopes over the cooperative, and signs its
// administrator in.
func regulatorOver(a *api, coop string, scopes ...any) string {
	root := a.token("root@kawaa.test", "root-password-123")
	a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{
		"code": "REG", "name": "Regulator", "type": "regulator",
		"admin":            map[string]any{"email": "boss@reg.test", "full_name": "Boss", "password": "regulator-pass-123"},
		"regulator_access": []any{map[string]any{"cooperative_id": coop, "scopes": scopes}},
	}), 201)
	return a.token("boss@reg.test", "regulator-pass-123")
}

// A regulator's people are offered its own roles only, a cooperative never sees them, and what each
// regulator role may view differs.
func TestRegulatorRoles(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	boss := regulatorOver(a, coop, "statistics", "farmers_members", "prices_finance")

	codes := func(tok, path string) map[string]bool {
		out := map[string]bool{}
		for _, x := range items(a.expect(a.call("GET", path, tok, nil), 200)) {
			out[x.(map[string]any)["code"].(string)] = true
		}
		return out
	}
	roles := codes(boss, "/api/v1/roles")
	if len(roles) != 3 || !roles["regulator_admin"] || !roles["regulator_inspector"] || !roles["regulator_analyst"] {
		t.Fatalf("a regulator's roles = %v", roles)
	}
	if got := codes(f.adminTok, "/api/v1/roles"); got["regulator_admin"] || got["regulator_analyst"] || !got["organization_admin"] {
		t.Fatalf("a cooperative's roles = %v", got)
	}
	if got := codes(boss, "/api/v1/permissions"); got["farmer.read"] || !got["oversight.view"] || !got["member.manage"] {
		t.Fatalf("a regulator's permissions = %v", got)
	}
	if got := codes(f.adminTok, "/api/v1/permissions"); got["oversight.view"] || !got["farmer.read"] {
		t.Fatalf("a cooperative's permissions = %v", got)
	}

	add := func(tok, email, role string, want int) {
		a.expect(a.call("POST", "/api/v1/members", tok, map[string]any{
			"email": email, "full_name": email, "password": "member-pass-123",
			"roles": []any{map[string]any{"role_code": role}},
		}), want)
	}
	add(boss, "wrong@reg.test", "finance_officer", 422)
	add(f.adminTok, "wrong@coop.test", "regulator_analyst", 422)
	add(boss, "analyst@reg.test", "regulator_analyst", 201)
	add(boss, "inspector@reg.test", "regulator_inspector", 201)
	analyst := a.token("analyst@reg.test", "member-pass-123")
	inspector := a.token("inspector@reg.test", "member-pass-123")

	base := "/api/v1/oversight/cooperatives/" + coop
	a.expect(a.call("GET", base+"/farmers", inspector, nil), 200)
	a.expect(a.call("GET", base+"/farmers", analyst, nil), 403)
	a.expect(a.call("GET", base+"/report", analyst, nil), 200)

	// The administrator takes cards from one person and gives them back.
	var memberID string
	for _, x := range items(a.expect(a.call("GET", "/api/v1/members", boss, nil), 200)) {
		if m := x.(map[string]any); m["email"] == "analyst@reg.test" {
			memberID = m["id"].(string)
		}
	}
	card := func(effect string) map[string]any {
		a.expect(a.call("PUT", "/api/v1/members/"+memberID+"/permissions", boss, map[string]any{"overrides": []any{
			map[string]any{"permission_code": "oversight.finance.view", "effect": effect},
		}}), 200)
		return a.expect(a.call("GET", base+"/report", analyst, nil), 200).Body
	}
	if r := card("deny"); r["finance"] != nil || r["farmer_payments"] == nil {
		t.Fatalf("only the finance card is taken: %v", r)
	}
	// The detail behind a card goes with it.
	a.expect(a.call("GET", base+"/finance", analyst, nil), 403)
	a.expect(a.call("GET", base+"/prices", analyst, nil), 200)
	if r := card("allow"); r["finance"] == nil {
		t.Fatalf("the finance card is given back: %v", r)
	}
	// A role of the regulator's own gives only the cards put in it.
	a.expect(a.call("POST", "/api/v1/roles", boss, map[string]any{
		"code": "members_only", "name": "Members only", "permissions": []any{"oversight.view", "oversight.members.view"},
	}), 201)
	add(boss, "narrow@reg.test", "members_only", 201)
	narrow := a.expect(a.call("GET", base+"/report", a.token("narrow@reg.test", "member-pass-123"), nil), 200).Body
	if narrow["members"] == nil || narrow["finance"] != nil || narrow["farmer_payments"] != nil || narrow["buyers"] != nil {
		t.Fatalf("a members-only role sees only that card: %v", narrow)
	}
	narrowTok := a.token("narrow@reg.test", "member-pass-123")
	for _, path := range []string{"/stock", "/prices", "/finance", "/farmers"} {
		a.expect(a.call("GET", base+path, narrowTok, nil), 403) // farmers also needs the names permission
	}
}

// The report adds up what is bought, paid and owed, and leaves out what was not granted.
func TestRegulatorReport(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	now, old := time.Now(), time.Now().AddDate(0, 0, -40)
	farmer := uuid.NewString()
	del := func(receipt string, at time.Time, extra map[string]any) map[string]any {
		p := map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmer, "receipt_number": receipt,
			"lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}}} // 6,000
		for k, v := range extra {
			p[k] = v
		}
		return deliveryTx(uuid.NewString(), at, p)
	}
	issueFloat(a, f, "500000")
	// A delivery recorded 40 days ago needs a price that was already in force then.
	if err := db.InTx(context.Background(), a.pool, db.Scope{PlatformAdmin: true}, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE coffee_prices SET effective_from = now() - interval '60 days'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for i, r := range f.push(a,
		map[string]any{"client_transaction_id": farmer, "type": "farmer_registration", "device_recorded_at": now.UTC().Format(time.RFC3339),
			"payload": map[string]any{"full_name": "Alice Mukamana", "home_facility_id": f.site1, "gender": "female"}},
		del("S1-D001-000001", old, nil),
		del("S1-D001-000002", now, map[string]any{"cash_paid_at_delivery": true, "cash_source": "cooperative_float"}),
	) {
		if r["status"] != "accepted" {
			t.Fatalf("setup %d: %v", i, r)
		}
	}
	reg := regulatorOver(a, coop, "statistics", "prices_finance", "purchases_stock")
	base := "/api/v1/oversight/cooperatives/" + coop + "/report"

	for _, q := range []string{"", "?season_id=" + f.session} {
		res := a.expect(a.call("GET", base+q, reg, nil), 200)
		pay := res.Body["farmer_payments"].(map[string]any)
		if pay["bought"] != "12000.00" || pay["paid"] != "6000.00" || pay["owed"] != "6000.00" || pay["farmers_owed"] != float64(1) {
			t.Fatalf("farmer payments%s = %v", q, pay)
		}
		warned := false
		for _, w := range res.Body["warnings"].([]any) {
			m := w.(map[string]any)
			warned = warned || m["kind"] == "farmers_waiting" && m["amount"] == "6000.00"
		}
		if !warned {
			t.Fatalf("no warning for a farmer waiting 40 days: %s", res.Raw)
		}
		books := res.Body["finance"].(map[string]any)
		if books["coffee_bought"] == nil || books["loans"] != "0.00" {
			t.Fatalf("finance = %v", books)
		}
		coffee := res.Body["coffee"].([]any)
		if len(coffee) != 1 || coffee[0].(map[string]any)["bought_kg"] != "20.000" ||
			coffee[0].(map[string]any)["bought_amount"] != "12000.00" || res.Body["deliveries"] != float64(2) {
			t.Fatalf("coffee = %v", coffee)
		}
		if m := res.Body["members"].(map[string]any); m["total"] != float64(1) || m["women"] != float64(1) || m["delivering"] != float64(1) {
			t.Fatalf("members = %v", m)
		}
		if st := res.Body["structure"].(map[string]any); len(st["sites"].([]any)) != 5 {
			t.Fatalf("structure = %v", st)
		}
	}
	a.expect(a.call("GET", base+"?season_id="+uuid.NewString(), reg, nil), 404)

	root := a.token("root@kawaa.test", "root-password-123")
	var regID string
	for _, o := range items(a.expect(a.call("GET", "/api/v1/organizations", root, nil), 200)) {
		if m := o.(map[string]any); m["code"] == "REG" {
			regID = m["id"].(string)
		}
	}
	a.expect(a.call("PUT", "/api/v1/organizations/"+regID+"/regulator-access", root, map[string]any{
		"items": []any{map[string]any{"cooperative_id": coop, "scopes": []any{"farmers_members"}}},
	}), 200)
	res := a.expect(a.call("GET", base, reg, nil), 200)
	for _, k := range []string{"farmer_payments", "workers", "finance", "buyers", "coffee", "structure"} {
		if res.Body[k] != nil {
			t.Fatalf("%s shown without a grant: %v", k, res.Body[k])
		}
	}
	if res.Body["members"] == nil {
		t.Fatal("members are granted")
	}
}

// A regulator allowed to set a minimum price is warned of buying under it. The cooperative is not
// held to it and cannot see it.
func TestRegulatorMinimumPrice(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	farmer := uuid.NewString()
	now := time.Now()
	for i, r := range f.push(a,
		map[string]any{"client_transaction_id": farmer, "type": "farmer_registration", "device_recorded_at": now.UTC().Format(time.RFC3339),
			"payload": map[string]any{"full_name": "Alice", "home_facility_id": f.site1}},
		deliveryTx(uuid.NewString(), now, map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmer,
			"receipt_number": "S1-D001-000001", "lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}}}), // at 600
	) {
		if r["status"] != "accepted" {
			t.Fatalf("setup %d: %v", i, r)
		}
	}
	reg := regulatorOver(a, coop, "prices_finance")
	root := a.token("root@kawaa.test", "root-password-123")
	var regID string
	for _, o := range items(a.expect(a.call("GET", "/api/v1/organizations", root, nil), 200)) {
		if m := o.(map[string]any); m["code"] == "REG" {
			regID = m["id"].(string)
		}
	}
	minimum := map[string]any{"coffee_form": "cherry", "price_per_kg": "700", "effective_from": now.Add(-time.Hour).UTC().Format(time.RFC3339)}
	a.expect(a.call("POST", "/api/v1/oversight/minimum-prices", reg, minimum), 403) // not allowed yet
	allow := func(on bool) {
		a.expect(a.call("PUT", "/api/v1/organizations/"+regID+"/regulator-access", root, map[string]any{
			"items": []any{map[string]any{"cooperative_id": coop, "scopes": []any{"prices_finance"}}}, "can_set_prices": on,
		}), 200)
	}
	allow(true)
	a.expect(a.call("POST", "/api/v1/oversight/minimum-prices", reg, minimum), 201)
	a.expect(a.call("POST", "/api/v1/oversight/minimum-prices", f.adminTok, minimum), 403)
	a.expect(a.call("GET", "/api/v1/oversight/minimum-prices", f.adminTok, nil), 403)

	base := "/api/v1/oversight/cooperatives/" + coop
	warnings := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, w := range a.expect(a.call("GET", base+"/report", reg, nil), 200).Body["warnings"].([]any) {
			m := w.(map[string]any)
			out[m["kind"].(string)] = m
		}
		return out
	}
	got := warnings()
	if w := got["paid_below_minimum"]; w == nil || w["count"] != float64(1) || w["kg"] != "10.000" || w["amount"] != "1000.00" {
		t.Fatalf("10 kg bought 100 under the minimum: %v", got)
	}
	// Both cherry grades are bought now below 700: A at 600 and 630 deferred, B at 450.
	if w := got["price_below_minimum"]; w == nil || w["count"] != float64(3) {
		t.Fatalf("three prices in use are under it: %v", got)
	}
	for _, p := range items(a.expect(a.call("GET", base+"/prices", reg, nil), 200)) {
		if p.(map[string]any)["below_minimum"] != true {
			t.Fatalf("every price is under the minimum: %v", p)
		}
	}
	// The cooperative still sets prices under it with nothing in the way.
	proposed := a.expect(a.call("POST", "/api/v1/sessions/"+f.session+"/prices", f.adminTok, map[string]any{"entries": []any{
		map[string]any{"facility_id": f.site1, "grade_id": f.gradeA, "price_per_kg": "500"},
	}}), 201)
	a.expect(a.call("POST", "/api/v1/prices/approve", f.finTok, map[string]any{"ids": idsOf(proposed)}), 200)

	allow(false)
	if got := warnings(); got["paid_below_minimum"] != nil || got["price_below_minimum"] != nil {
		t.Fatalf("switched off, nothing is checked against it: %v", got)
	}
	a.expect(a.call("POST", "/api/v1/oversight/minimum-prices", reg, minimum), 403)
}

// The summary has one line per cooperative granted, with only the figures the reader may see.
func TestRegulatorSummary(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	coop := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	boss := regulatorOver(a, coop, "statistics")

	rows := items(a.expect(a.call("GET", "/api/v1/oversight/summary", boss, nil), 200))
	if len(rows) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	row := rows[0].(map[string]any)
	if row["cooperative_id"] != coop || row["season_id"] != f.session || row["bought_kg"] != "0.000" || row["farmers"] != float64(0) {
		t.Fatalf("row = %v", row)
	}
	for _, k := range []string{"farmers_owed", "workers_owed", "buyers_overdue", "loans"} {
		if row[k] != nil {
			t.Fatalf("%s shown without the finance grant: %v", k, row[k])
		}
	}
	a.expect(a.call("GET", "/api/v1/oversight/summary", f.adminTok, nil), 403)
}

// The overview works out each line a shorter way; it must say what the full report says.
func TestRegulatorSummaryAgreesWithReports(t *testing.T) {
	a := newAPI(t, time.Minute)
	f := fieldSetup(a)
	first := str(a.expect(a.call("GET", "/api/v1/me", f.adminTok, nil), 200), "active_organization_id")
	farmer, old := uuid.NewString(), time.Now()
	for i, r := range f.push(a,
		map[string]any{"client_transaction_id": farmer, "type": "farmer_registration", "device_recorded_at": old.UTC().Format(time.RFC3339),
			"payload": map[string]any{"full_name": "Alice", "home_facility_id": f.site1}},
		deliveryTx(uuid.NewString(), old, map[string]any{"session_id": f.session, "facility_id": f.site1, "farmer_id": farmer,
			"receipt_number": "S1-D001-000001", "lines": []any{map[string]any{"grade_id": f.gradeA, "gross_kg": "10"}}}),
	) {
		if r["status"] != "accepted" {
			t.Fatalf("setup %d: %v", i, r)
		}
	}
	root := a.token("root@kawaa.test", "root-password-123")
	all := []any{"statistics", "prices_finance", "purchases_stock", "farmers_members"}
	grants := []any{map[string]any{"cooperative_id": first, "scopes": all}}
	// More cooperatives than are read at once.
	for i := range 20 {
		o := a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{"code": fmt.Sprintf("C%02d", i), "name": fmt.Sprintf("Coop %02d", i), "type": "cooperative"}), 201)
		grants = append(grants, map[string]any{"cooperative_id": str(o, "id"), "scopes": all})
	}
	a.expect(a.call("POST", "/api/v1/organizations", root, map[string]any{"code": "REG", "name": "R", "type": "regulator",
		"admin": map[string]any{"email": "boss@reg.test", "full_name": "B", "password": "regulator-pass-123"}, "regulator_access": grants}), 201)
	reg := a.token("boss@reg.test", "regulator-pass-123")

	rows := items(a.expect(a.call("GET", "/api/v1/oversight/summary", reg, nil), 200))
	if len(rows) != 21 {
		t.Fatalf("%d rows", len(rows))
	}
	for _, x := range rows {
		row := x.(map[string]any)
		path := "/api/v1/oversight/cooperatives/" + row["cooperative_id"].(string) + "/report"
		if row["season_id"] != nil {
			path += "?season_id=" + row["season_id"].(string)
		}
		r := a.expect(a.call("GET", path, reg, nil), 200).Body
		var kg float64
		for _, c := range r["coffee"].([]any) {
			n, _ := strconv.ParseFloat(c.(map[string]any)["bought_kg"].(string), 64)
			kg += n
		}
		got, _ := strconv.ParseFloat(row["bought_kg"].(string), 64)
		want := []any{r["warnings"], r["farmer_payments"].(map[string]any)["owed"], r["workers"].(map[string]any)["owed"],
			r["buyers"].(map[string]any)["total"].(map[string]any)["overdue"], r["finance"].(map[string]any)["loans"], r["members"].(map[string]any)["total"], kg}
		have := []any{row["warnings"], row["farmers_owed"], row["workers_owed"], row["buyers_overdue"], row["loans"], row["farmers"], got}
		if !reflect.DeepEqual(have, want) {
			t.Fatalf("%v: overview %v, report %v", row["name"], have, want)
		}
	}
}
