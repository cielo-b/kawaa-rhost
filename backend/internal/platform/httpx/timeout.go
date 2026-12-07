package httpx

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrTimedOut is the answer to a request the server gave up on. The work was not
// stored: a transaction that is cut off rolls back.
var ErrTimedOut = NewError(http.StatusServiceUnavailable, "server_busy",
	"The server is busy and could not finish this in time. Please try again in a moment.")

// RequestTimeout gives each request this long, waiting for a database connection
// included; 0 sets no limit. The skipped routes stay open as long as they like.
func RequestTimeout(limit time.Duration, skip ...string) gin.HandlerFunc {
	skipped := map[string]bool{}
	for _, route := range skip {
		skipped[route] = true
	}
	return func(c *gin.Context) {
		if limit <= 0 || skipped[c.FullPath()] {
			c.Next()
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), limit)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// timedOut says whether err is a time limit being reached: the request's own, or
// one of the database's.
func timedOut(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	switch pgErr.Code {
	case "57014", // statement_timeout (or a cancelled query)
		"55P03", // lock_timeout
		"25P03": // idle_in_transaction_session_timeout
		return true
	}
	return false
}
