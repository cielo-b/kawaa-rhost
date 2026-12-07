package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestAddressLimitRefillsAndForgets(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newAddressLimit(3, func() time.Time { return now })
	for i := range 3 {
		if ok, _ := l.take("a"); !ok {
			t.Fatalf("request %d was refused", i+1)
		}
	}
	ok, wait := l.take("a")
	if ok || wait <= 19*time.Second || wait > 20*time.Second {
		t.Fatalf("the fourth: ok=%v wait=%s", ok, wait)
	}
	if ok, _ := l.take("b"); !ok {
		t.Fatal("another address has its own allowance")
	}
	now = now.Add(21 * time.Second)
	if ok, _ := l.take("a"); !ok {
		t.Fatal("one is given back after a third of a minute")
	}
	now = now.Add(2 * time.Minute)
	l.take("c")
	if len(l.buckets) != 1 {
		t.Fatalf("idle addresses are forgotten: %v", l.buckets)
	}
}

func TestAddressKeyGroupsAnIPv6Network(t *testing.T) {
	if addressKey("2001:db8:1:2::1") != addressKey("2001:db8:1:2:ffff::9") {
		t.Fatal("one /64 is one client")
	}
	if addressKey("2001:db8:1:2::1") == addressKey("2001:db8:1:3::1") {
		t.Fatal("two networks are two clients")
	}
	if addressKey("::ffff:10.0.0.1") != "10.0.0.1" {
		t.Fatal("a mapped IPv4 address is that address")
	}
}

func TestLimitByAddress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := func(trusted []string) *gin.Engine {
		r := gin.New()
		if err := r.SetTrustedProxies(trusted); err != nil {
			t.Fatal(err)
		}
		r.GET("/", LimitByAddress(1, len(trusted) > 0, quiet), func(c *gin.Context) { c.Status(http.StatusOK) })
		return r
	}
	call := func(r *gin.Engine, remote, forwarded string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = remote + ":5000"
		if forwarded != "" {
			req.Header.Set("X-Forwarded-For", forwarded)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code {
			t.Fatalf("got %d, want %d: %s", w.Code, code, w.Body)
		}
	}

	direct := server(nil)
	expect(call(direct, "203.0.113.5", ""), 200)
	refused := call(direct, "203.0.113.5", "")
	expect(refused, 429)
	if refused.Header().Get("Retry-After") != "60" {
		t.Fatalf("Retry-After: %q", refused.Header().Get("Retry-After"))
	}
	// A stranger on the internet cannot escape by claiming to have been forwarded.
	expect(call(direct, "203.0.113.5", "198.51.100.1"), 429)

	// Through a trusted proxy, each client behind it is counted alone.
	proxied := server([]string{"127.0.0.1"})
	expect(call(proxied, "127.0.0.1", "198.51.100.1"), 200)
	expect(call(proxied, "127.0.0.1", "198.51.100.2"), 200)
	expect(call(proxied, "127.0.0.1", "198.51.100.1"), 429)

	// Through a proxy nobody configured, everybody looks alike: nobody is limited.
	unknown := server(nil)
	expect(call(unknown, "127.0.0.1", "198.51.100.1"), 200)
	expect(call(unknown, "127.0.0.1", "198.51.100.2"), 200)
}
