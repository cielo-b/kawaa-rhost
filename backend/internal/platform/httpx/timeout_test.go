package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRequestTimeoutAnswersBusy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestTimeout(10*time.Millisecond, "/open"))
	slow := Handle(func(c *gin.Context) error {
		select {
		case <-c.Request.Context().Done():
			return c.Request.Context().Err()
		case <-time.After(100 * time.Millisecond):
			c.Status(http.StatusOK)
			return nil
		}
	})
	r.GET("/slow", slow)
	r.GET("/open", slow)
	for path, want := range map[string]int{"/slow": http.StatusServiceUnavailable, "/open": http.StatusOK} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Fatalf("%s: got %d: %s", path, w.Code, w.Body)
		}
	}
}
