package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestStatsCountServerErrorsAndPanics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := NewStats()
	r := gin.New()
	r.Use(s.Middleware("/skipped"), Recovery())
	r.GET("/ok", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/skipped", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/broken/:id", func(c *gin.Context) { c.Status(http.StatusBadGateway) })
	r.GET("/panics", func(*gin.Context) { panic("boom") })
	for _, path := range []string{"/ok", "/skipped", "/broken/7", "/panics"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	got := s.Snapshot()
	if got.Requests != 3 || got.ServerErrors != 2 {
		t.Fatalf("counts: %+v", got)
	}
	if got.RecentErrors[0].Route != "/panics" || got.RecentErrors[1].Route != "/broken/:id" {
		t.Fatalf("recent: %+v", got.RecentErrors)
	}
}

func TestStatsKeepOnlyTheLatestErrors(t *testing.T) {
	s := NewStats()
	for i := range recentErrors + 5 {
		s.add(FailedRequest{Status: 500 + i%2}, 0)
	}
	if got := s.Snapshot(); len(got.RecentErrors) != recentErrors || got.ServerErrors != recentErrors+5 {
		t.Fatalf("snapshot: %+v", got)
	}
}
