package db

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestSlowestQueries(t *testing.T) {
	s := newQueryStats()
	s.add("SELECT slow", 40*time.Millisecond)
	s.add("SELECT slow", 20*time.Millisecond)
	s.add("SELECT\n\t  quick", time.Millisecond)
	s.add("SELECT middle", 10*time.Millisecond)

	got := s.slowest(QueryFilter{Limit: 2})
	if len(got) != 2 || got[0].SQL != "SELECT slow" || got[1].SQL != "SELECT middle" {
		t.Fatalf("order: %+v", got)
	}
	if got[0].Calls != 2 || got[0].AverageMS != 30 || got[0].MaxMS != 40 || got[0].TotalMS != 60 {
		t.Fatalf("figures: %+v", got[0])
	}
	if all := s.slowest(QueryFilter{Limit: 10}); len(all) != 3 || all[2].SQL != "SELECT quick" {
		t.Fatalf("all: %+v", all)
	}
}

func TestSlowestQueriesFiltered(t *testing.T) {
	s := newQueryStats()
	s.add("SELECT * FROM farmers", 50*time.Millisecond)
	for range 20 {
		s.add("SELECT *\n\t FROM loans", 5*time.Millisecond)
	}
	s.add("UPDATE farmers SET x = $1", 2*time.Millisecond)
	s.add("UPDATE farmers SET x = $1", 60*time.Millisecond)
	first := func(f QueryFilter) string {
		f.Limit = 1
		return s.slowest(f)[0].SQL
	}
	for order, want := range map[QueryOrder]string{
		ByAverage: "SELECT * FROM farmers",
		ByMax:     "UPDATE farmers SET x = $1",
		ByTotal:   "SELECT * FROM loans",
		ByCalls:   "SELECT * FROM loans",
	} {
		if got := first(QueryFilter{Order: order}); got != want {
			t.Fatalf("by %s: %s", order, got)
		}
	}
	// Any case, and across the line breaks of the statement as written.
	if got := first(QueryFilter{Search: "from  LOANS"}); got != "SELECT * FROM loans" {
		t.Fatalf("search: %s", got)
	}
	if got := s.slowest(QueryFilter{Search: "farmers", Limit: 10}); len(got) != 2 {
		t.Fatalf("matches: %+v", got)
	}
	if got := s.slowest(QueryFilter{Search: "nothing", Limit: 10}); got == nil || len(got) != 0 {
		t.Fatalf("no match: %#v", got)
	}
	if !QueryOrder("").Valid() || QueryOrder("sql").Valid() {
		t.Fatal("valid orders")
	}
}

func TestTransactionControlAndUntracedStatementsAreNotTimed(t *testing.T) {
	s := newQueryStats()
	run := func(ctx context.Context, sql string) {
		s.TraceQueryEnd(s.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: sql}), nil, pgx.TraceQueryEndData{})
	}
	run(context.Background(), "begin")
	run(context.Background(), "commit")
	run(Untraced(context.Background()), "SELECT health")
	run(context.Background(), "SELECT 1")
	if got := s.slowest(QueryFilter{Limit: 10}); len(got) != 1 || got[0].SQL != "SELECT 1" {
		t.Fatalf("timed: %+v", got)
	}
}

func TestRememberedStatementsAreBoundedAndSlowOnesKept(t *testing.T) {
	s := newQueryStats()
	s.add("SELECT slow", time.Second)
	for i := range maxStatements * 2 {
		s.add(fmt.Sprintf("SELECT %d", i), time.Millisecond)
	}
	if len(s.byRaw) != maxStatements || s.slowest(QueryFilter{Limit: 1})[0].SQL != "SELECT slow" {
		t.Fatalf("kept %d, slowest %+v", len(s.byRaw), s.slowest(QueryFilter{Limit: 1}))
	}
	if long := readable(strings.Repeat("é", maxStatementText+5)); len([]rune(long)) != maxStatementText+1 {
		t.Fatalf("length %d", len([]rune(long)))
	}
}
