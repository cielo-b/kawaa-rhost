package httpx

import (
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

var (
	// ErrBodyTooLarge is the answer to a request body over the limit.
	ErrBodyTooLarge = NewError(http.StatusRequestEntityTooLarge, "body_too_large", "The request is too large.")
	// ErrOverloaded is the answer while as many requests as are allowed are already being handled.
	ErrOverloaded = NewError(http.StatusServiceUnavailable, "server_busy", "The server is busy. Please try again in a moment.")
)

// overloadLogEvery is how often turning requests away is reported, however many there are.
const overloadLogEvery = time.Minute

// LimitInFlight handles at most limit requests at once and turns the rest away
// at once: under overload, some are refused quickly instead of all of them
// slowing until none finishes. 0 sets no limit. The skipped routes are neither
// counted nor refused.
func LimitInFlight(limit int, logger *slog.Logger, skip ...string) gin.HandlerFunc {
	skipped := routes(skip)
	if limit <= 0 {
		return func(c *gin.Context) { c.Next() }
	}
	slots := make(chan struct{}, limit)
	var logged atomic.Int64
	return func(c *gin.Context) {
		if skipped[c.FullPath()] {
			c.Next()
			return
		}
		select {
		case slots <- struct{}{}:
			// Deferred, so that a panic gives the place back too.
			defer func() { <-slots }()
			c.Next()
		default:
			now := time.Now().UnixNano()
			if last := logged.Load(); now-last >= int64(overloadLogEvery) && logged.CompareAndSwap(last, now) {
				logger.Warn("turning requests away: too many at once", "limit", limit)
			}
			c.Header("Retry-After", "2")
			WriteError(c, ErrOverloaded)
		}
	}
}

// LimitBody refuses request bodies over limit bytes; 0 sets no limit. The
// skipped routes take larger ones and limit themselves.
func LimitBody(limit int64, skip ...string) gin.HandlerFunc {
	skipped := routes(skip)
	return func(c *gin.Context) {
		if limit <= 0 || c.Request.Body == nil || skipped[c.FullPath()] {
			c.Next()
			return
		}
		// A body that says it is too large is refused unread; one that does not
		// say is cut off when it passes the limit.
		if c.Request.ContentLength > limit {
			WriteError(c, ErrBodyTooLarge)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

func routes(list []string) map[string]bool {
	m := map[string]bool{}
	for _, route := range list {
		m[route] = true
	}
	return m
}
