package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLimitInFlightTurnsAwayTheOverflow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	entered, release := make(chan struct{}), make(chan struct{})
	r := gin.New()
	r.Use(Recovery(), LimitInFlight(1, slog.New(slog.NewTextHandler(io.Discard, nil)), "/health"))
	r.GET("/slow", func(c *gin.Context) {
		entered <- struct{}{}
		<-release
		c.Status(http.StatusOK)
	})
	r.GET("/quick", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/health", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/panics", func(*gin.Context) { panic("boom") })
	call := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	expect := func(path string, code int) {
		t.Helper()
		if w := call(path); w.Code != code {
			t.Fatalf("%s: got %d, want %d: %s", path, w.Code, code, w.Body)
		}
	}

	done := make(chan int)
	go func() { done <- call("/slow").Code }()
	<-entered
	expect("/quick", http.StatusServiceUnavailable)
	expect("/health", http.StatusOK)
	close(release)
	if code := <-done; code != http.StatusOK {
		t.Fatalf("the request in progress: %d", code)
	}
	expect("/quick", http.StatusOK)
	expect("/panics", http.StatusInternalServerError)
	expect("/quick", http.StatusOK) // the panic gave its place back
}

func TestLimitBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	Init()
	r := gin.New()
	r.Use(LimitBody(32, "/upload"))
	r.POST("/json", Handle(func(c *gin.Context) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := BindJSON(c, &in); err != nil {
			return err
		}
		c.Status(http.StatusOK)
		return nil
	}))
	r.POST("/upload", func(c *gin.Context) { c.Status(http.StatusOK) })
	long := `{"name":"` + strings.Repeat("a", 100) + `"}`
	for _, test := range []struct {
		name, path, body string
		undeclared       bool
		want             int
	}{
		{"small", "/json", `{"name":"a"}`, false, http.StatusOK},
		{"declared too large", "/json", long, false, http.StatusRequestEntityTooLarge},
		{"too large without saying", "/json", long, true, http.StatusRequestEntityTooLarge},
		{"a route with its own limit", "/upload", long, false, http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
		if test.undeclared {
			req.ContentLength = -1
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != test.want {
			t.Fatalf("%s: got %d, want %d: %s", test.name, w.Code, test.want, w.Body)
		}
	}
}
