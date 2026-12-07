// Command seed fills a SEPARATE demo database with a believable cooperative, so every screen has
// something to show: sites, people in every role, a season with prices, farmers and deliveries,
// agents' float and statements, a washing station with stock and sales, daily workers, expenses,
// the cash book, farmer payment runs and the books that result.
//
// It never touches the configured database. It creates its own (default kawaa_demo, and the name
// must contain "demo"), applies every migration, and then drives the application's own HTTP
// handlers in-process, so approvals, four-eyes rules and ledger postings are exactly what a real
// day would produce. Nothing is written by raw SQL except the one thing the API refuses by
// design: moving a price's effective date back, so that deliveries can be dated over past weeks.
//
// Run it from backend/:
//
//	go run ./cmd/seed            # creates kawaa_demo and seeds it (does nothing if already seeded)
//	go run ./cmd/seed -drop      # drops kawaa_demo first, then seeds it again
//
// Then point the API at it without editing .env (the environment wins over .env):
//
//	KAWAA_DB_NAME=kawaa_demo go run ./cmd/api
//
// Every demo account uses the password printed at the end.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/modules/identity"
	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
	"kawaa/internal/server"
)

const (
	password   = "demo-pass-123"
	adminEmail = "admin@demo.kawaa.rw"
)

type seeder struct {
	h     http.Handler
	owner *pgxpool.Pool
	rng   *rand.Rand
	now   time.Time
	warns []string
}

type body = map[string]any

// call runs one request through the real router.
func (s *seeder) call(method, path, token string, in any) (int, body) {
	var r io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.h.ServeHTTP(rec, req)
	var out body
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out == nil {
		out = body{"raw": rec.Body.String()}
	}
	return rec.Code, out
}

// must is for the steps everything else stands on: if one fails there is nothing sensible to continue with.
func (s *seeder) must(want int, method, path, token string, in any) body {
	code, out := s.call(method, path, token, in)
	if code != want {
		b, _ := json.Marshal(out)
		log.Fatalf("seed: %s %s: wanted %d, got %d: %s", method, path, want, code, b)
	}
	return out
}

// try is for the steps that add colour: a failure is reported at the end but does not stop the rest.
func (s *seeder) try(what string, want int, method, path, token string, in any) body {
	code, out := s.call(method, path, token, in)
	if code != want {
		b, _ := json.Marshal(out)
		s.warns = append(s.warns, fmt.Sprintf("%s: %s %s gave %d: %s", what, method, path, code, truncate(string(b), 160)))
		return nil
	}
	return out
}

func truncate(v string, n int) string {
	if len(v) > n {
		return v[:n] + "…"
	}
	return v
}

func str(b body, key string) string { v, _ := b[key].(string); return v }

func list(b body, key string) []body {
	var out []body
	rows, _ := b[key].([]any)
	for _, r := range rows {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func (s *seeder) login(id string) string {
	return str(s.must(200, "POST", "/api/v1/auth/login", "", body{"identifier": id, "password": password}), "access_token")
}

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

func main() {
	time.Local = time.UTC
	gin.SetMode(gin.ReleaseMode)
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	dbName := flag.String("db", "kawaa_demo", "demo database to create and fill; the name must contain \"demo\"")
	drop := flag.Bool("drop", false, "drop the demo database first")
	flag.Parse()
	if !strings.Contains(*dbName, "demo") {
		log.Fatalf("seed: refusing to touch %q: the database name must contain \"demo\"", *dbName)
	}
	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if *dbName == cfg.DB.Name {
		log.Fatalf("seed: %q is the configured database; seeding never writes to it", *dbName)
	}
	ctx := context.Background()

	// 1. The demo database: created, migrated, and opened as the restricted application role.
	admin, err := pgx.Connect(ctx, cfg.DB.URL(cfg.DB.MigrateUser, cfg.DB.MigratePassword, "postgres"))
	if err != nil {
		log.Fatalf("seed: cannot reach PostgreSQL: %v", err)
	}
	defer admin.Close(ctx)
	if *drop {
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{*dbName}.Sanitize()+" WITH (FORCE)"); err != nil {
			log.Fatal(err)
		}
	}
	var exists bool
	_ = admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", *dbName).Scan(&exists)
	if !exists {
		if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{*dbName}.Sanitize()); err != nil {
			log.Fatal(err)
		}
	}
	demo := cfg.DB
	demo.Name = *dbName
	m, err := db.NewMigrator(demo.MigrateURL())
	if err != nil {
		log.Fatal(err)
	}
	if err := m.Up(); err != nil && err.Error() != "no change" {
		log.Fatalf("seed: migrate: %v", err)
	}
	_, _ = m.Close()
	owner, err := pgxpool.New(ctx, demo.MigrateURL())
	if err != nil {
		log.Fatal(err)
	}
	defer owner.Close()
	pool, err := db.Connect(ctx, demo.AppURL())
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	cfg.DB = demo
	// The seeder signs everybody in from one address, far faster than a person would.
	cfg.SignInPerMinute = 0
	h, err := server.New(server.Deps{Cfg: cfg, Pool: pool, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		log.Fatal(err)
	}
	s := &seeder{h: h, owner: owner, rng: rand.New(rand.NewSource(42)), now: time.Now().UTC()}

	// Already seeded? Then there is nothing to do, and nothing is added twice.
	var orgs int
	_ = owner.QueryRow(ctx, "SELECT count(*) FROM organizations").Scan(&orgs)
	if orgs > 0 {
		fmt.Printf("%s already holds data; nothing was added. Use -drop to start again.\n", *dbName)
		printAccounts(*dbName)
		return
	}
	if _, err := identity.CreatePlatformAdmin(ctx, pool, adminEmail, "", "Demo Platform Administrator", password); err != nil {
		log.Fatal(err)
	}
	s.seed(ctx)

	for _, w := range s.warns {
		fmt.Println("note:", w)
	}
	fmt.Println()
	printAccounts(*dbName)
}

func printAccounts(dbName string) {
	fmt.Printf(`Demo data is in the %q database. To use it:

    KAWAA_DB_NAME=%s go run ./cmd/api        (from backend/, in place of your usual API)

Every account below signs in with the password %s

  Platform administrator   %s
  Org Admin                orgadmin@demo.kawaa.rw
  Director                 director@demo.kawaa.rw
  Cooperative administrator coopadmin@demo.kawaa.rw
  Accountant               accountant@demo.kawaa.rw
  Finance manager          finance@demo.kawaa.rw
  Expense recorder         expenses@demo.kawaa.rw
  Auditor                  auditor@demo.kawaa.rw
  Station manager          production@demo.kawaa.rw
  Storekeeper              storekeeper@demo.kawaa.rw
  Stock approver           approver@demo.kawaa.rw
  Sales manager            sales@demo.kawaa.rw
  Receptionist             reception@demo.kawaa.rw
  Daily workers clerk      labour@demo.kawaa.rw
  Field agents             0788900101   0788900102   0788900103

To go back to your own data, stop that API and start it as usual.
`, dbName, dbName, password, adminEmail)
}

// ---------------------------------------------------------------------------------------------

type person struct{ email, name, role string }

func (s *seeder) seed(ctx context.Context) {
	now := s.now
	root := s.login(adminEmail)

	// --- The cooperative, its Org Admin and Director, and its places ---
	s.must(201, "POST", "/api/v1/organizations", root, body{
		"code": "DEMO", "name": "Demo Coffee Cooperative", "type": "cooperative",
		"admin": body{"email": "orgadmin@demo.kawaa.rw", "full_name": "Chantal Ingabire", "password": password},
	})
	// The platform makes the Org Admin, who appoints the Director.
	s.must(201, "POST", "/api/v1/members", s.login("orgadmin@demo.kawaa.rw"), body{
		"email": "director@demo.kawaa.rw", "full_name": "Divine Uwase", "password": password,
		"roles": []any{body{"role_code": "organization_admin"}},
	})
	director := s.login("director@demo.kawaa.rw")
	site := func(code, name, kind string) string {
		return str(s.must(201, "POST", "/api/v1/facilities", director, body{"code": code, "name": name, "type": kind}), "id")
	}
	kin := site("KIN", "Kinigi Collection Site", "collection_site")
	mus := site("MUS", "Mushubati Collection Site", "collection_site")
	nya := site("NYA", "Nyabihu Collection Site", "collection_site")
	ws := site("WS1", "Rutsiro Washing Station", "washing_station")
	site("DM1", "Kigali Dry Mill", "dry_mill")
	sites := []struct{ id, code string }{{kin, "KIN"}, {mus, "MUS"}, {nya, "NYA"}}

	// --- People, one for each role ---
	people := []struct {
		person
		at string
	}{
		{person{"coopadmin@demo.kawaa.rw", "Jean Claude Habimana", "cooperative_admin"}, ""},
		{person{"accountant@demo.kawaa.rw", "Aline Mukamana", "finance_officer"}, ""},
		{person{"finance@demo.kawaa.rw", "Eric Ndayisaba", "finance_manager"}, ""},
		{person{"auditor@demo.kawaa.rw", "Beatrice Uwimana", "auditor"}, ""},
		{person{"expenses@demo.kawaa.rw", "Patrick Nsengimana", "expense_clerk"}, ws},
		{person{"production@demo.kawaa.rw", "Claudine Mukashema", "washing_station_manager"}, ws},
		{person{"storekeeper@demo.kawaa.rw", "Innocent Habyarimana", "station_storekeeper"}, ws},
		{person{"approver@demo.kawaa.rw", "Solange Uwera", "stock_approver"}, ws},
		{person{"sales@demo.kawaa.rw", "Olivier Nkusi", "sales_manager"}, ws},
		{person{"reception@demo.kawaa.rw", "Josiane Mutoni", "washing_station_staff"}, ws},
		{person{"labour@demo.kawaa.rw", "Emmanuel Rurangwa", "station_labour_clerk"}, ws},
	}
	for _, p := range people {
		role := body{"role_code": p.role}
		if p.at != "" {
			role["facility_id"] = p.at
		}
		s.must(201, "POST", "/api/v1/members", director, body{
			"email": p.email, "full_name": p.name, "password": password, "roles": []any{role},
		})
	}
	accountant, finance := s.login("accountant@demo.kawaa.rw"), s.login("finance@demo.kawaa.rw")
	clerk, production := s.login("expenses@demo.kawaa.rw"), s.login("production@demo.kawaa.rw")
	keeper, approver := s.login("storekeeper@demo.kawaa.rw"), s.login("approver@demo.kawaa.rw")
	sales, reception := s.login("sales@demo.kawaa.rw"), s.login("reception@demo.kawaa.rw")
	labour := s.login("labour@demo.kawaa.rw")
	_ = production

	// --- Coffee, a season, and approved prices ---
	arabica := str(s.must(201, "POST", "/api/v1/coffee-types", director, body{"code": "ARABICA", "name": "Arabica"}), "id")
	grade := func(code, name string) string {
		return str(s.must(201, "POST", "/api/v1/grades", director, body{"coffee_type_id": arabica, "coffee_form": "cherry", "code": code, "name": name}), "id")
	}
	gradeA, gradeB := grade("A", "Grade A"), grade("B", "Grade B")
	session := str(s.must(201, "POST", "/api/v1/sessions", director, body{
		"code": "2026-A", "name": "Season 2026 A", "starts_on": day(now.AddDate(0, 0, -45)), "ends_on": day(now.AddDate(0, 0, 90)),
		"facility_ids": []string{kin, mus, nya},
	}), "id")
	s.must(200, "POST", "/api/v1/sessions/"+session+"/open", director, nil)
	var entries []any
	for _, st := range sites {
		entries = append(entries,
			body{"facility_id": st.id, "grade_id": gradeA, "price_per_kg": "600"},
			body{"facility_id": st.id, "grade_id": gradeB, "price_per_kg": "450"},
			body{"facility_id": st.id, "grade_id": gradeA, "payment_terms": "deferred", "price_per_kg": "630", "deferred_due_days": 60},
		)
	}
	proposed := s.must(201, "POST", "/api/v1/sessions/"+session+"/prices", director, body{"entries": entries})
	var priceIDs []string
	for _, p := range list(proposed, "items") {
		priceIDs = append(priceIDs, str(p, "id"))
	}
	s.must(200, "POST", "/api/v1/prices/approve", finance, body{"ids": priceIDs})
	// Prices cannot be approved into the past, so for a demo that spans weeks they are made to apply from
	// the start of the season. This is the only direct write; it exists in the demo database alone.
	if _, err := s.owner.Exec(ctx, `UPDATE coffee_prices SET effective_from = $2 WHERE session_id = $1`, session, now.AddDate(0, 0, -44)); err != nil {
		log.Fatalf("seed: back-dating prices: %v", err)
	}

	// --- Agents, each with a phone, a rate and a float ---
	type agent struct {
		id, tok, device, code string
		site, siteCode        string
		seq                   int
	}
	var agents []*agent
	for i, st := range sites {
		phone := fmt.Sprintf("078890010%d", i+1)
		a := s.must(201, "POST", "/api/v1/agents", director, body{
			"user":         body{"phone": phone, "full_name": []string{"Marie Claire Uwase", "Jean Baptiste Nkurunziza", "Chantal Mukamusoni"}[i], "password": password},
			"facility_ids": []string{st.id},
		})
		ag := &agent{id: str(a, "id"), site: st.id, siteCode: st.code}
		s.must(200, "PATCH", "/api/v1/agents/"+ag.id, director, body{"commission_per_kg": "20"})
		ag.tok = s.login(phone)
		ag.device = uuid.NewString()
		d := s.must(200, "POST", "/api/v1/devices/register", ag.tok, body{"device_id": ag.device, "platform": "android", "app_version": "1.0.0"})
		ag.code = str(d, "device_code")
		agents = append(agents, ag)
	}
	// The accountant first puts the cooperative's opening money in the cash box and bank, then hands out float.
	purposes := map[string]string{}
	for _, p := range list(s.must(200, "GET", "/api/v1/cashbook/purposes", accountant, nil), "items") {
		purposes[str(p, "code")] = str(p, "id")
	}
	cashIn := func(account, purpose, amount, reason, ref string, ago int) {
		s.must(201, "POST", "/api/v1/cashbook/entries", accountant, body{
			"id": uuid.NewString(), "direction": "in", "money_account": account, "purpose_id": purposes[purpose], "amount": amount,
			"entry_on": day(now.AddDate(0, 0, -ago)), "reason": reason, "reference": ref,
		})
	}
	cashIn("cash", "3000", "16000000", "Opening cash from the members' contributions", "OPEN-001", 44)
	cashIn("bank", "3000", "15000000", "Opening bank balance", "OPEN-002", 44)
	cashIn("mobile_money", "3000", "4000000", "Opening mobile money balance", "OPEN-003", 44)
	cashIn("bank", "4100", "8000000", "Grant from the district for the washing station", "GRANT-2026-04", 20)
	for _, ag := range agents {
		s.must(201, "POST", "/api/v1/agents/"+ag.id+"/cash-floats", accountant, body{
			"facility_id": ag.site, "kind": "issued", "amount": "3000000", "method": "cash", "reference": "FLOAT-" + ag.code,
		})
	}

	// --- Farmers, registered at their home sites ---
	names := []string{"Alphonsine Mukarwego", "Jean de Dieu Habineza", "Vestine Nyiransabimana", "Emmanuel Ntakirutimana",
		"Odette Mukandayisenga", "Straton Hakizimana", "Immaculee Uwamahoro", "Augustin Niyonzima", "Dative Mukamana",
		"Francois Bizimana", "Esperance Nyirahabimana", "Theogene Ndagijimana", "Console Mukeshimana", "Protais Habimana",
		"Beata Uwizeyimana", "Callixte Munyaneza", "Marthe Nyirangirimana", "Damascene Sibomana", "Eugenie Mukashyaka",
		"Janvier Nsabimana", "Perpetue Uwingabire", "Faustin Twagirayezu", "Domitille Nyirabagenzi", "Celestin Hategekimana"}
	type farmer struct{ id, site, siteCode string }
	var farmers []farmer
	for i, n := range names {
		st := sites[i%3]
		f := body{"full_name": n, "home_facility_id": st.id}
		if i%3 != 2 {
			f["phone"] = fmt.Sprintf("0788%06d", 410000+i*37)
		}
		farmers = append(farmers, farmer{id: str(s.must(201, "POST", "/api/v1/farmers", director, f), "id"), site: st.id, siteCode: st.code})
	}

	// --- Two weeks of buying: most paid at the scale from the float, some from the agent's own pocket, some on credit ---
	type buy struct {
		id, farmer, kind string
		agent            *agent
		receipt          string
		at               time.Time
	}
	var buys []buy
	refused := 0
	push := func(tok, device string, txs []body) {
		for len(txs) > 0 {
			n := min(len(txs), 40)
			out := s.must(200, "POST", "/api/v1/sync/push", tok, body{"device_id": device, "transactions": txs[:n]})
			for _, r := range list(out, "results") { // a push answers 200 even when single items are refused
				if str(r, "status") != "accepted" {
					refused++
					s.warns = append(s.warns, fmt.Sprintf("a delivery was refused: %s", str(r, "code")))
				}
			}
			txs = txs[n:]
		}
	}
	perAgent := map[*agent][]body{}
	for d := 14; d >= 1; d-- {
		for _, ag := range agents {
			for k := 0; k < 2+s.rng.Intn(3); k++ {
				var f farmer
				for {
					f = farmers[s.rng.Intn(len(farmers))]
					if f.site == ag.site {
						break
					}
				}
				kind := "float"
				switch r := s.rng.Intn(100); {
				case r < 18:
					kind = "own"
				case r < 40:
					kind = "unpaid"
				case r < 52:
					kind = "deferred"
				}
				ag.seq++
				g := []string{gradeA, gradeA, gradeB}[s.rng.Intn(3)]
				if kind == "deferred" {
					g = gradeA // the only grade with a deferred price
				}
				at := now.AddDate(0, 0, -d).Add(time.Duration(7+s.rng.Intn(8)) * time.Hour)
				p := body{"session_id": session, "facility_id": ag.site, "farmer_id": f.id,
					"receipt_number": fmt.Sprintf("%s-%s-%06d", ag.siteCode, ag.code, ag.seq),
					"lines":          []any{body{"grade_id": g, "gross_kg": fmt.Sprint(30 + s.rng.Intn(370))}}}
				switch kind {
				case "float":
					p["cash_paid_at_delivery"], p["cash_source"] = true, "cooperative_float"
				case "own":
					p["cash_paid_at_delivery"], p["cash_source"] = true, "agent_own"
				case "deferred":
					p["payment_terms"] = "deferred"
				}
				id := uuid.NewString()
				perAgent[ag] = append(perAgent[ag], body{"client_transaction_id": id, "type": "coffee_delivery",
					"device_recorded_at": at.Format(time.RFC3339Nano), "payload": p})
				buys = append(buys, buy{id: id, farmer: f.id, kind: kind, agent: ag, receipt: str(p, "receipt_number"), at: at})
			}
		}
	}
	for _, ag := range agents {
		push(ag.tok, ag.device, perAgent[ag])
	}
	// Agents pay some of the farmers they owed, in cash from the float.
	for _, ag := range agents {
		var pay []body
		n := 0
		for _, b := range buys {
			if b.agent == ag && b.kind == "unpaid" && n < 4 {
				n++
				pay = append(pay, body{"client_transaction_id": uuid.NewString(), "type": "farmer_payment",
					"device_recorded_at": b.at.Add(48 * time.Hour).Format(time.RFC3339Nano),
					"payload":            body{"facility_id": ag.site, "delivery_ids": []string{b.id}, "cash_source": "cooperative_float"}})
			}
		}
		if len(pay) > 0 {
			if code, out := s.call("POST", "/api/v1/sync/push", ag.tok, body{"device_id": ag.device, "transactions": pay}); code != 200 {
				s.warns = append(s.warns, fmt.Sprintf("agent payments: %d %v", code, out))
			}
		}
	}

	// --- Loads to the washing station, weighed again on arrival ---
	truck := str(s.must(201, "POST", "/api/v1/transporters", director, body{
		"name": "Kigali Express Transport", "phone": "0788700111", "vehicle_type": "truck", "facility_ids": []string{kin, mus, nya},
	}), "id")
	moto := str(s.must(201, "POST", "/api/v1/transporters", director, body{
		"name": "Bosco Moto Carrier", "phone": "0788700222", "vehicle_type": "motorcycle", "facility_ids": []string{kin},
	}), "id")
	recDevice := uuid.NewString()
	s.must(200, "POST", "/api/v1/devices/register", reception, body{"device_id": recDevice, "platform": "android", "app_version": "1.0.0"})
	loads := []struct {
		ag   *agent
		a, b string
		ago  int
	}{{agents[0], "1800", "1200", 9}, {agents[1], "1500", "900", 6}, {agents[2], "1200", "800", 3}}
	for i, l := range loads {
		l.ag.seq++
		id := uuid.NewString()
		total := atoi(l.a) + atoi(l.b)
		s.must(200, "POST", "/api/v1/sync/push", l.ag.tok, body{"device_id": l.ag.device, "transactions": []body{{
			"client_transaction_id": id, "type": "dispatch", "device_recorded_at": now.AddDate(0, 0, -l.ago).Format(time.RFC3339Nano),
			"payload": body{"session_id": session, "from_facility_id": l.ag.site, "to_facility_id": ws, "transporter_id": truck,
				"slip_number": fmt.Sprintf("%s-%s-T%04d", l.ag.siteCode, l.ag.code, i+1), "dispatched_kg": fmt.Sprint(total)},
		}}})
		s.must(200, "POST", "/api/v1/sync/push", reception, body{"device_id": recDevice, "transactions": []body{{
			"client_transaction_id": uuid.NewString(), "type": "dispatch_receipt", "device_recorded_at": now.AddDate(0, 0, -l.ago).Add(3 * time.Hour).Format(time.RFC3339Nano),
			"payload": body{"dispatch_id": id, "lines": []any{body{"grade_id": gradeA, "kg": l.a}, body{"grade_id": gradeB, "kg": l.b}}},
		}}})
	}
	// The agents pay the carriers: from the float, and once from their own pocket.
	s.try("transporter payment", 201, "POST", "/api/v1/transporters/"+truck+"/payments", agents[0].tok, body{"facility_id": kin, "cash_source": "cooperative_float", "amount": "60000", "note": "Loads to the station"})
	s.try("transporter payment", 201, "POST", "/api/v1/transporters/"+moto+"/payments", agents[0].tok, body{"facility_id": kin, "cash_source": "agent_own", "amount": "15000", "note": "Moto runs"})

	// --- The station: drying and bagging, then two sales ---
	for _, b := range []struct {
		grade, kg string
		sacks     int
		cherry    string
	}{{gradeA, "820", 14, "4500"}, {gradeB, "540", 9, "2900"}} {
		s.must(201, "POST", "/api/v1/stock/bagging", keeper, body{"id": uuid.NewString(), "facility_id": ws, "lines": []any{
			body{"grade_id": b.grade, "kg": b.kg, "sacks": b.sacks, "cherry_kg": b.cherry}}})
	}
	sale := func(buyer, ref string, a, b int, approve bool) string {
		id := uuid.NewString()
		s.must(201, "POST", "/api/v1/stock/out", keeper, body{"id": id, "facility_id": ws, "purpose": "sale", "buyer": buyer, "reference": ref, "lines": []any{
			body{"grade_id": gradeA, "coffee_form": "dry_parchment", "kg": fmt.Sprint(a), "sacks": a / 60},
			body{"grade_id": gradeB, "coffee_form": "dry_parchment", "kg": fmt.Sprint(b), "sacks": b / 60},
		}})
		if approve {
			s.must(200, "POST", "/api/v1/stock/out-requests/"+id+"/decision", approver, body{"decision": "approve"})
		}
		return id
	}
	first := sale("Rwanda Coffee Traders Ltd", "CONTRACT-2026-014", 480, 300, true)
	s.must(200, "POST", "/api/v1/stock/out-requests/"+first+"/prices", sales, body{"lines": []any{
		body{"line_no": 1, "price_per_kg": "3400"}, body{"line_no": 2, "price_per_kg": "2900"}}})
	// The buyer pays part by bank transfer, the rest is still to come.
	s.must(201, "POST", "/api/v1/stock/out-requests/"+first+"/payments", accountant, body{
		"id": uuid.NewString(), "amount": "1500000", "method": "bank_transfer", "reference": "TRX-88421",
		"received_at": now.AddDate(0, 0, -2).Format(time.RFC3339)})
	second := sale("Kigali Specialty Roasters", "PO-7731", 180, 120, true)
	s.must(200, "POST", "/api/v1/stock/out-requests/"+second+"/prices", sales, body{"lines": []any{
		body{"line_no": 1, "price_per_kg": "3600"}, body{"line_no": 2, "price_per_kg": "3100"}}})
	sale("Musanze Coffee Hub", "PO-9020", 120, 60, false) // asked for, waiting for approval
	// That buyer paid ahead of the price: money held for them until the sale is priced.
	s.must(201, "POST", "/api/v1/buyer-advances", accountant, body{"id": uuid.NewString(), "buyer": "Musanze Coffee Hub", "amount": "400000",
		"method": "bank_transfer", "reference": "ADV-MCH-01", "note": "Deposit on order PO-9020",
		"received_at": now.AddDate(0, 0, -1).Format(time.RFC3339)})

	// --- Daily workers at the station ---
	var workers []string
	for _, w := range []struct{ name, task, rate string }{{"Aimable Niyonsenga", "Sorting", "3000"}, {"Beata Mukeshimana", "Sorting", "3000"},
		{"Celestin Nzeyimana", "Drying beds", "3500"}, {"Dancilla Uwase", "Washing", "3200"}, {"Elias Gatera", "Hauling", "3500"}, {"Florence Ingabire", "Sorting", "3000"}} {
		workers = append(workers, str(s.must(201, "POST", "/api/v1/labour/workers", labour, body{
			"id": uuid.NewString(), "facility_id": ws, "full_name": w.name, "task": w.task, "daily_rate": w.rate}), "id"))
	}
	for d := 4; d >= 0; d-- {
		for i, w := range workers {
			if (i+d)%5 == 4 {
				continue // not everybody works every day
			}
			part := "full"
			if (i+d)%4 == 3 {
				part = "half"
			}
			s.try("attendance", 200, "PUT", "/api/v1/labour/attendance", labour, body{"worker_id": w, "work_date": day(now.AddDate(0, 0, -d)), "day_part": part})
		}
	}
	for i, w := range workers[:3] { // the first three are paid, the others are still owed
		s.try("labour payment", 201, "POST", "/api/v1/labour/payments", labour, body{"id": uuid.NewString(), "worker_id": w, "method": []string{"cash", "mobile_money", "cash"}[i]})
	}

	// --- Expenses: the Director sets the limit and the kinds; the clerk records; the accountant approves ---
	// The usual kinds of expense, added the way a Director would, in one go.
	s.must(200, "POST", "/api/v1/expense-categories/starter", director, nil)
	kinds := map[string]string{}
	for _, c := range list(s.must(200, "GET", "/api/v1/expense-categories", director, nil), "items") {
		kinds[str(c, "name")] = str(c, "id")
	}
	cat := func(name string) string {
		id, ok := kinds[name]
		if !ok {
			log.Fatalf("seed: no kind of expense called %q", name)
		}
		return id
	}
	fuel, power := cat("Fuel: delivering coffee to buyers"), cat("Electricity and water")
	sacks, repairs, airtime := cat("Sacks and packaging"), cat("Repairs and maintenance"), cat("Airtime and internet")
	s.must(200, "PUT", "/api/v1/expense-settings", director, body{"approval_limit": "50000", "reason": "A small station float; larger amounts need a second person"})
	spend := func(tok, cat, amount, from, supplier, receipt, note string, ago int) body {
		return s.must(201, "POST", "/api/v1/expenses", tok, body{"id": uuid.NewString(), "facility_id": ws, "category_id": cat, "amount": amount,
			"incurred_on": day(now.AddDate(0, 0, -ago)), "paid_from": from, "supplier": supplier, "receipt_no": receipt, "note": note})
	}
	spend(clerk, fuel, "28000", "cash", "Total Musanze", "TM-20418", "Delivery to Rwanda Coffee Traders, 780 kg", 5)
	spend(clerk, fuel, "21500", "cash", "Total Musanze", "TM-20533", "Delivery to Kigali Specialty Roasters", 2)
	spend(clerk, power, "38000", "mobile_money", "REG", "EUCL-77210", "Station electricity, November", 6)
	spend(clerk, airtime, "12000", "mobile_money", "MTN Rwanda", "MTN-5521", "Airtime for agents", 8)
	for _, e := range []struct {
		cat, amount, from, supplier, receipt, note string
		ago                                        int
	}{
		{sacks, "145000", "bank", "Kigali Packaging Ltd", "KP-1182", "400 jute sacks", 7},
		{repairs, "92000", "cash", "Mechanic Habiyaremye", "MH-031", "Pulper bearing replaced", 4},
		{sacks, "260000", "on_credit", "Kigali Packaging Ltd", "KP-1203", "Sacks for the next lots, to pay in 30 days", 1},
	} {
		x := spend(clerk, e.cat, e.amount, e.from, e.supplier, e.receipt, e.note, e.ago) // above the limit: waits
		if e.cat == sacks && e.from == "bank" || e.cat == repairs {
			s.must(200, "POST", "/api/v1/expenses/"+str(x, "id")+"/decision", accountant, body{"decision": "approve"})
		}
	}

	// --- More of the cash book: a deposit, and a large payment waiting for approval ---
	s.must(201, "POST", "/api/v1/cashbook/entries", accountant, body{"id": uuid.NewString(), "direction": "out", "money_account": "cash",
		"purpose_id": purposes["1010"], "amount": "2500000", "entry_on": day(now.AddDate(0, 0, -3)), "reason": "Deposit of cash to the bank", "reference": "DEP-5512"})
	pending := s.must(201, "POST", "/api/v1/cashbook/entries", accountant, body{"id": uuid.NewString(), "direction": "out", "money_account": "bank",
		"purpose_id": purposes["2100"], "amount": "260000", "entry_on": day(now), "reason": "Pay Kigali Packaging, invoice KP-1203", "reference": "KP-1203"})
	_ = pending
	if out := s.try("deposit approval", 200, "GET", "/api/v1/cashbook/entries?status=pending", director, nil); out != nil {
		for _, e := range list(out, "items") {
			if strings.HasPrefix(str(e, "reason"), "Deposit") {
				s.try("approve deposit", 200, "POST", "/api/v1/cashbook/entries/"+str(e, "id")+"/decision", director, body{"decision": "approve"})
			}
		}
	}

	// --- Agents' statements: one approved and paid, one waiting ---
	for i, ag := range agents[:2] {
		st := s.try("statement", 201, "POST", "/api/v1/agents/"+ag.id+"/settlements", accountant, body{"note": "Fortnight to date"})
		if st == nil {
			continue
		}
		if i == 0 {
			s.try("approve statement", 200, "POST", "/api/v1/agent-settlements/"+str(st, "id")+"/approve", finance, nil)
			s.try("pay statement", 200, "POST", "/api/v1/agent-settlements/"+str(st, "id")+"/pay", accountant, body{"method": "mtn_momo", "reference": "MOMO-ST-0112"})
		}
	}

	// --- Paying the farmers: the first twelve are paid what they are owed, a second payment waits for approval ---
	var first12 []string
	for _, f := range farmers[:12] {
		first12 = append(first12, f.id)
	}
	if run := s.try("owed run", 201, "POST", "/api/v1/farmer-payment-runs", accountant, body{"id": uuid.NewString(), "kind": "owed", "farmer_ids": first12, "note": "First twelve farmers"}); run != nil {
		s.try("approve run", 200, "POST", "/api/v1/farmer-payment-runs/"+str(run, "id")+"/approve", finance, nil)
		s.try("pay run", 200, "POST", "/api/v1/farmer-payment-runs/"+str(run, "id")+"/pay", accountant, body{"method": "mobile_money", "reference": "MOMO-BATCH-001"})
	}
	s.try("second payment", 201, "POST", "/api/v1/farmer-payment-runs", accountant, body{"id": uuid.NewString(), "kind": "second", "session_id": session,
		"note": "Second payment, first half of the season", "rates": []any{body{"grade_id": gradeA, "rate_per_kg": "40"}, body{"grade_id": gradeB, "rate_per_kg": "30"}}})

	// --- A check that the books agree with themselves ---
	var debits, credits int64
	tb := s.must(200, "GET", "/api/v1/ledger/trial-balance?from="+day(now.AddDate(0, 0, -60))+"&to="+day(now.AddDate(0, 0, 3)), director, nil)
	for _, a := range list(tb, "items") {
		debits += cents(str(a, "debit"))
		credits += cents(str(a, "credit"))
	}
	fmt.Printf("Seeded %d farmers, %d deliveries, %d agents, 3 loads, 2 sales and the books. Debits %d = credits %d: %v\n",
		len(farmers), len(buys), len(agents), debits/100, credits/100, debits == credits)
	if debits != credits {
		log.Fatal("seed: the books do not balance")
	}
}

func atoi(v string) int { var n int; fmt.Sscan(v, &n); return n }

func cents(v string) int64 {
	neg := strings.HasPrefix(v, "-")
	v = strings.TrimPrefix(v, "-")
	var n int64
	fmt.Sscan(strings.ReplaceAll(v, ".", ""), &n)
	if neg {
		return -n
	}
	return n
}
