package db

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// maxStatements is how many different statements are remembered. Some are built
// to fit a filter, so there is no fixed number of them.
const maxStatements = 500

// maxStatementText is how much of a statement is reported.
const maxStatementText = 2000

// QueryStat is how long one statement has taken. It holds the statement as
// written, with its $n placeholders, and never the values sent with it, so
// nothing personal is kept.
type QueryStat struct {
	SQL       string  `json:"sql"`
	Calls     int64   `json:"calls"`
	AverageMS float64 `json:"average_ms"`
	MaxMS     float64 `json:"max_ms"`
	TotalMS   float64 `json:"total_ms"`
}

type timing struct {
	calls      int64
	total, max time.Duration
}

// queryStats times the statements a pool runs, from sending one until its last
// row has been read. It lives in memory: a restart starts it again.
type queryStats struct {
	mu    sync.Mutex
	byRaw map[string]*timing
}

func newQueryStats() *queryStats { return &queryStats{byRaw: map[string]*timing{}} }

type startedKey struct{}

type untracedKey struct{}

type started struct {
	sql string
	at  time.Time
}

// Untraced leaves the statements run with this context out of the timings: the
// health page's own, which would otherwise report on itself.
func Untraced(ctx context.Context) context.Context {
	return context.WithValue(ctx, untracedKey{}, true)
}

func (s *queryStats) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	switch d.SQL {
	// pgx's own transaction control says nothing about any query.
	case "begin", "commit", "rollback":
		return context.WithValue(ctx, startedKey{}, nil)
	}
	if ctx.Value(untracedKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, startedKey{}, started{sql: d.SQL, at: time.Now()})
}

func (s *queryStats) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if q, ok := ctx.Value(startedKey{}).(started); ok {
		s.add(q.sql, time.Since(q.at))
	}
}

func (s *queryStats) add(sql string, took time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.byRaw[sql]
	if t == nil {
		if len(s.byRaw) >= maxStatements {
			s.forgetFastest()
		}
		t = &timing{}
		s.byRaw[sql] = t
	}
	t.calls++
	t.total += took
	t.max = max(t.max, took)
}

// forgetFastest makes room by dropping the statement that has never been slow.
func (s *queryStats) forgetFastest() {
	var fastest string
	least := time.Duration(-1)
	for sql, t := range s.byRaw {
		if least < 0 || t.max < least {
			fastest, least = sql, t.max
		}
	}
	delete(s.byRaw, fastest)
}

// QueryOrder is what the slowest statements are ranked by.
type QueryOrder string

const (
	ByAverage QueryOrder = "average" // the default
	ByMax     QueryOrder = "slowest" // the worst single run
	ByTotal   QueryOrder = "total"   // all runs added up
	ByCalls   QueryOrder = "calls"
)

// Valid says whether o is one of the orders; "" is the default one.
func (o QueryOrder) Valid() bool {
	switch o {
	case "", ByAverage, ByMax, ByTotal, ByCalls:
		return true
	}
	return false
}

func (o QueryOrder) of(q QueryStat) float64 {
	switch o {
	case ByMax:
		return q.MaxMS
	case ByTotal:
		return q.TotalMS
	case ByCalls:
		return float64(q.Calls)
	}
	return q.AverageMS
}

// QueryFilter chooses which statements are reported.
type QueryFilter struct {
	Order QueryOrder
	// Search keeps the statements containing it, in any case; "" keeps all.
	Search string
	Limit  int
}

// slowest is the statements f chooses, highest first by its order.
func (s *queryStats) slowest(f QueryFilter) []QueryStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	search := strings.ToLower(oneLine(f.Search))
	out := make([]QueryStat, 0, len(s.byRaw))
	for sql, t := range s.byRaw {
		// Looked for in the whole statement, as it is read rather than as written.
		if search != "" && !strings.Contains(strings.ToLower(oneLine(sql)), search) {
			continue
		}
		total := milliseconds(t.total)
		out = append(out, QueryStat{SQL: sql, Calls: t.calls,
			AverageMS: total / float64(t.calls), MaxMS: milliseconds(t.max), TotalMS: total})
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := f.Order.of(out[i]), f.Order.of(out[j]); a != b {
			return a > b
		}
		return out[i].SQL < out[j].SQL
	})
	out = out[:min(f.Limit, len(out))]
	for i := range out {
		out[i].SQL = readable(out[i].SQL)
	}
	return out
}

func milliseconds(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func oneLine(sql string) string { return strings.Join(strings.Fields(sql), " ") }

// readable puts a statement on one line and cuts a very long one short.
func readable(sql string) string {
	text := []rune(oneLine(sql))
	if len(text) > maxStatementText {
		return string(text[:maxStatementText]) + "…"
	}
	return string(text)
}

// SlowestQueries is the statements f chooses from those this process has run,
// for a pool made by Connect; none for any other.
func SlowestQueries(pool *pgxpool.Pool, f QueryFilter) []QueryStat {
	if s, ok := pool.Config().ConnConfig.Tracer.(*queryStats); ok {
		return s.slowest(f)
	}
	return []QueryStat{}
}
