package server

import (
	"context"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/live"
)

// Close codes the field app acts on.
const (
	liveUnauthorized websocket.StatusCode = 4401 // sign in again (or refresh the token) and reconnect
	liveForbidden    websocket.StatusCode = 4403 // nothing to hear about: do not reconnect
)

const (
	liveHelloTimeout = 10 * time.Second
	liveWriteTimeout = 5 * time.Second
	// A message at least this often, so that a phone can tell a dead
	// connection from a quiet one.
	liveHeartbeat = 30 * time.Second
)

// Who hears what: the permission needed at the facility the news is for.
var livePermissions = map[string]string{
	"dispatch.sent":     "dispatch.receive", // at the washing station it is going to
	"dispatch.received": "dispatch.create",  // at the collection site that sent it
}

// liveHandler serves GET /api/v1/live, the socket on which a washing station's
// phone hears that a load is on its way, and the sending site's that it has
// been weighed.
//
// The client's first message is {"token": "<access token>"}: not a query
// parameter, which would put the token in logs, and not a header, which a
// browser cannot set. Because nothing is authenticated by cookie, another
// site's page gains nothing by opening this, so the Origin is not checked
// (React Native sends its own).
//
// The connection ends when the token does; the phone reconnects with a fresh
// one, which also picks up roles added or removed meanwhile.
func liveHandler(pool *pgxpool.Pool, issuer *auth.Issuer, hub *live.Hub) gin.HandlerFunc {
	return func(c *gin.Context) {
		conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return // Accept has answered
		}
		defer conn.CloseNow()
		conn.SetReadLimit(8 << 10)
		ctx := c.Request.Context()

		var hello struct {
			Token string `json:"token"`
		}
		helloCtx, cancel := context.WithTimeout(ctx, liveHelloTimeout)
		err = wsjson.Read(helloCtx, conn, &hello)
		cancel()
		if err != nil {
			return
		}
		claims, err := issuer.Parse(hello.Token)
		if err != nil {
			_ = conn.Close(liveUnauthorized, "invalid token")
			return
		}
		userID, e1 := uuid.Parse(claims.Subject)
		orgID, e2 := uuid.Parse(claims.OrgID)
		if e1 != nil || e2 != nil {
			_ = conn.Close(liveForbidden, "no organization")
			return
		}
		var grants authz.Grants
		err = db.InTx(ctx, pool, db.Scope{UserID: userID, OrgID: orgID}, func(tx pgx.Tx) error {
			var err error
			_, grants, err = authz.LoadGrants(ctx, tx, orgID, userID)
			return err
		})
		hears := false
		for _, perm := range livePermissions {
			hears = hears || (err == nil && grants.Has(perm))
		}
		if !hears {
			_ = conn.Close(liveForbidden, "not allowed")
			return
		}

		sub := hub.Subscribe(orgID, userID, func(eventType string, facility uuid.UUID) bool {
			perm, known := livePermissions[eventType]
			return known && grants.HasAt(perm, facility)
		})
		defer hub.Unsubscribe(sub)

		// Nothing more is expected from the phone; this also answers its close.
		ctx = conn.CloseRead(ctx)
		expired := time.NewTimer(time.Until(claims.ExpiresAt.Time))
		defer expired.Stop()
		beat := time.NewTicker(liveHeartbeat)
		defer beat.Stop()

		send := func(e live.Event) error {
			wctx, cancel := context.WithTimeout(ctx, liveWriteTimeout)
			defer cancel()
			return wsjson.Write(wctx, conn, e)
		}
		if send(live.Event{Type: "ready"}) != nil {
			return
		}
		for {
			var next live.Event
			select {
			case <-ctx.Done():
				return
			case <-hub.Done():
				_ = conn.Close(websocket.StatusGoingAway, "server restarting")
				return
			case <-expired.C:
				_ = conn.Close(liveUnauthorized, "token expired")
				return
			case <-beat.C:
				next = live.Event{Type: "ping"}
			case next = <-sub.Events:
			}
			if send(next) != nil {
				return
			}
		}
	}
}
