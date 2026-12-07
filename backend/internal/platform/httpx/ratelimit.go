package httpx

import (
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// ErrTooManyRequests is the answer to an address that has asked too often.
var ErrTooManyRequests = NewError(http.StatusTooManyRequests, "too_many_requests",
	"Too many sign-in attempts from this network. Please wait a moment and try again.")

type bucket struct {
	tokens float64
	at     time.Time
}

// addressLimit is a token bucket for each client address: perMinute requests may
// come at once, and they are given back evenly over a minute. It is held in
// memory, so each API instance counts on its own and a restart forgets.
type addressLimit struct {
	mu        sync.Mutex
	perMinute float64
	buckets   map[string]bucket
	swept     time.Time
	now       func() time.Time
}

func newAddressLimit(perMinute int, now func() time.Time) *addressLimit {
	return &addressLimit{perMinute: float64(perMinute), buckets: map[string]bucket{}, swept: now(), now: now}
}

// take spends one request for key. When there is none left, it says how long
// until there is.
func (l *addressLimit) take(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	// A bucket untouched for a minute is full again, the same as not being there,
	// so forgetting those keeps the map to the addresses of the last minute or two.
	if now.Sub(l.swept) >= time.Minute {
		for k, b := range l.buckets {
			if now.Sub(b.at) >= time.Minute {
				delete(l.buckets, k)
			}
		}
		l.swept = now
	}
	b, known := l.buckets[key]
	if !known {
		b = bucket{tokens: l.perMinute, at: now}
	}
	b.tokens = math.Min(l.perMinute, b.tokens+now.Sub(b.at).Minutes()*l.perMinute)
	b.at = now
	ok := b.tokens >= 1
	if ok {
		b.tokens--
	}
	l.buckets[key] = b
	if ok {
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) / l.perMinute * float64(time.Minute))
}

// addressKey groups what one client can freely choose between: an IPv6 user is
// usually given a whole /64.
func addressKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

// behindUnknownProxy is a request passed on by a proxy on this machine or network
// that the API was not told to trust, so every client appears to be the proxy.
func behindUnknownProxy(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") == "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// LimitByAddress allows each client address perMinute requests to the routes it
// guards, counted together; 0 allows any number. proxiesTrusted says whether any
// proxy is configured. With none, requests that came through one are let by:
// limiting them would limit everybody together, and one caller could lock all out.
func LimitByAddress(perMinute int, proxiesTrusted bool, logger *slog.Logger) gin.HandlerFunc {
	if perMinute <= 0 {
		return func(c *gin.Context) { c.Next() }
	}
	limit := newAddressLimit(perMinute, time.Now)
	var warn sync.Once
	return func(c *gin.Context) {
		if !proxiesTrusted && behindUnknownProxy(c.Request) {
			warn.Do(func() {
				logger.Warn("sign-in rate limit is not applied: requests arrive through a proxy that is not trusted; set KAWAA_TRUSTED_PROXIES",
					"proxy", c.RemoteIP())
			})
			c.Next()
			return
		}
		ok, wait := limit.take(addressKey(c.ClientIP()))
		if !ok {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			WriteError(c, ErrTooManyRequests)
			return
		}
		c.Next()
	}
}
