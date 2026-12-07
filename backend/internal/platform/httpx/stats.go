package httpx

import (
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// recentErrors is how many failed requests are remembered.
const recentErrors = 20

// FailedRequest is a request the server answered with a 5xx. It holds the route
// pattern rather than the path, and no body or user, so nothing personal is kept.
type FailedRequest struct {
	At        time.Time `json:"at"`
	Method    string    `json:"method"`
	Route     string    `json:"route"`
	Status    int       `json:"status"`
	RequestID string    `json:"request_id"`
}

// Traffic is what this process has served since it started.
type Traffic struct {
	Requests     int64   `json:"requests"`
	ServerErrors int64   `json:"server_errors"`
	AverageMS    float64 `json:"average_ms"`
	// RecentErrors is newest first.
	RecentErrors []FailedRequest `json:"recent_errors"`
}

// Stats counts requests. It lives in memory: a restart starts it again, and each
// API instance counts only its own.
type Stats struct {
	mu       sync.Mutex
	requests int64
	failed   int64
	took     time.Duration
	recent   []FailedRequest
}

func NewStats() *Stats { return &Stats{} }

// Middleware counts every request except those to the skipped routes. It must be
// registered outside Recovery, so that a panic is counted as the 500 it becomes.
func (s *Stats) Middleware(skip ...string) gin.HandlerFunc {
	skipped := map[string]bool{}
	for _, route := range skip {
		skipped[route] = true
	}
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if skipped[route] {
			return
		}
		if route == "" {
			route = "(no such route)"
		}
		s.add(FailedRequest{At: start.UTC(), Method: c.Request.Method, Route: route,
			Status: c.Writer.Status(), RequestID: RequestID(c)}, time.Since(start))
	}
}

func (s *Stats) add(r FailedRequest, took time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	s.took += took
	if r.Status < 500 {
		return
	}
	s.failed++
	s.recent = append(s.recent, r)
	if len(s.recent) > recentErrors {
		s.recent = s.recent[1:]
	}
}

// Snapshot is the counts as they stand.
func (s *Stats) Snapshot() Traffic {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := Traffic{Requests: s.requests, ServerErrors: s.failed, RecentErrors: []FailedRequest{}}
	if s.requests > 0 {
		t.AverageMS = float64(s.took.Microseconds()) / 1000 / float64(s.requests)
	}
	for i := len(s.recent) - 1; i >= 0; i-- {
		t.RecentErrors = append(t.RecentErrors, s.recent[i])
	}
	return t
}
