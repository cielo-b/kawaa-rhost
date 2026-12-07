// Package server wires modules into the HTTP router.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"kawaa/internal/modules/agents"
	"kawaa/internal/modules/attachments"
	"kawaa/internal/modules/auditlog"
	"kawaa/internal/modules/cashbook"
	"kawaa/internal/modules/catalog"
	"kawaa/internal/modules/collection"
	"kawaa/internal/modules/drymill"
	"kawaa/internal/modules/expenses"
	"kawaa/internal/modules/farmerpay"
	"kawaa/internal/modules/farmers"
	"kawaa/internal/modules/identity"
	"kawaa/internal/modules/labour"
	"kawaa/internal/modules/loans"
	"kawaa/internal/modules/offline"
	"kawaa/internal/modules/organizations"
	"kawaa/internal/modules/oversight"
	"kawaa/internal/modules/pricing"
	"kawaa/internal/modules/sessions"
	"kawaa/internal/modules/stock"
	"kawaa/internal/modules/transport"
	"kawaa/internal/platform/approvals"
	"kawaa/internal/platform/auth"
	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/config"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/live"
	"kawaa/internal/platform/objectstore"
	"kawaa/internal/platform/pii"
	"kawaa/internal/platform/siteaccess"
)

type Deps struct {
	Cfg    config.Config
	Pool   *pgxpool.Pool
	Logger *slog.Logger
	// Live carries nudges to connected phones; one is made when not given.
	// Close it on shutdown, which does not end sockets by itself.
	Live *live.Hub
	// Store keeps attached files. Without one, attaching is refused and the rest of the API works.
	Store objectstore.Store
	// Redis keeps short-lived sign-in state for two-factor. Without it, two-factor is
	// unavailable (and refuses to start rather than fall back to a weaker sign-in).
	Redis *redis.Client
	// EnvFile is the .env file the session security settings are written back to when a system
	// administrator changes them. Empty keeps them in memory only.
	EnvFile string
}

func New(d Deps) (*gin.Engine, error) {
	if d.Cfg.Env == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else if d.Cfg.Env == "test" {
		gin.SetMode(gin.TestMode)
	}
	httpx.Init()
	auth.LimitPasswordChecks(d.Cfg.PasswordChecks)

	r := gin.New()
	// Only trust X-Forwarded-For from configured proxies (e.g. Nginx); otherwise
	// clients could spoof the IP recorded in the audit log.
	if err := r.SetTrustedProxies(d.Cfg.TrustedProxies); err != nil {
		return nil, err
	}
	started := time.Now().UTC()
	stats := httpx.NewStats()
	r.Use(httpx.RequestIDMiddleware(), httpx.CORS(d.Cfg.CORSOrigins), httpx.AccessLog(d.Logger),
		// Left out of the counts: the page that reads them, and a socket that stays open for as long as its token.
		stats.Middleware("/api/v1/platform/health", "/api/v1/live", appUploadRoute), httpx.Recovery(),
		// The checks stay reachable when everything else is being turned away; a socket or an
		// app download lasts too long to hold one of the places.
		httpx.LimitInFlight(d.Cfg.MaxInFlight, d.Logger,
			"/healthz", "/readyz", "/api/v1/platform/health", "/api/v1/live", "/api/v1/app/android"),
		httpx.RequestTimeout(d.Cfg.RequestTimeout, "/api/v1/live", appUploadRoute),
		// Attached files and the app are larger than anything else, and are limited where they are taken.
		httpx.LimitBody(d.Cfg.MaxBodyBytes, "/api/v1/attachments", appUploadRoute))
	r.NoRoute(func(c *gin.Context) { httpx.WriteError(c, httpx.NotFound("route_not_found", "No such endpoint.")) })

	r.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := d.Pool.Ping(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})

	issuer := auth.NewIssuer(d.Cfg.JWTSecret, d.Cfg.AccessTokenTTL)
	protector, err := pii.New(d.Cfg.DataKey)
	if err != nil {
		return nil, err
	}
	identitySvc := identity.NewService(d.Pool, issuer, protector, d.Redis, d.Cfg.RefreshTokenTTL, d.Cfg.RefreshReuseGrace)
	identitySvc.UsePhoneIdleTimeout(d.Cfg.PhoneIdleTimeout)
	identitySvc.UseSecurity(identity.NewSecurityStore(d.Cfg.Security, d.EnvFile))
	orgSvc := organizations.NewService(d.Pool,
		func(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, orgType string, a organizations.AdminInput) (uuid.UUID, error) {
			res, err := identitySvc.ProvisionMember(ctx, tx, orgID,
				identity.NewUser{Email: a.Email, Phone: a.Phone, FullName: a.FullName, Password: a.Password, RequireNew: !a.LinkExisting},
				[]identity.RoleAssignment{{RoleCode: identity.AdminRoleFor(orgType)}}, nil)
			return res.MemberID, err
		})
	farmerSvc := farmers.NewService(d.Pool, protector)

	// Agents and transporters get logins through the identity module. Granting
	// their site role is authorised by agent.manage / transporter.manage, so no
	// per-permission escalation check is applied here.
	provision := func(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, m siteaccess.NewMember, roleCode string, facilityIDs []uuid.UUID) (uuid.UUID, error) {
		roles := make([]identity.RoleAssignment, 0, len(facilityIDs))
		for _, f := range facilityIDs {
			roles = append(roles, identity.RoleAssignment{RoleCode: roleCode, FacilityID: &f})
		}
		res, err := identitySvc.ProvisionMember(ctx, tx, orgID,
			identity.NewUser{Email: m.Email, Phone: m.Phone, FullName: m.FullName, Password: m.Password}, roles, nil)
		return res.MemberID, err
	}
	agentSvc := agents.NewService(d.Pool, provision)
	transportSvc := transport.NewService(d.Pool, protector, provision)
	hub := d.Live
	if hub == nil {
		hub = live.NewHub()
	}
	// Nudges to phones, once the news is stored: the station hears a load is on
	// its way, the sending site that it has been weighed.
	loadEvent := func(kind string, load transport.Dispatch) live.Event {
		return live.Event{Type: kind, DispatchID: &load.ID,
			FromFacilityID: &load.FromFacilityID, FromFacilityName: load.FromFacilityName,
			ToFacilityID: &load.ToFacilityID, ToFacilityName: load.ToFacilityName,
			TransporterName: load.TransporterName, SlipNumber: load.SlipNumber}
	}
	transportSvc.OnDispatched = func(orgID, actor uuid.UUID, load transport.Dispatch) {
		hub.Publish(orgID, load.ToFacilityID, actor, loadEvent("dispatch.sent", load))
	}
	transportSvc.OnReceived = func(orgID, actor uuid.UUID, load transport.Dispatch) {
		hub.Publish(orgID, load.FromFacilityID, actor, loadEvent("dispatch.received", load))
	}

	identityH := identity.NewHandler(identitySvc)
	orgH := organizations.NewHandler(orgSvc)
	farmerH := farmers.NewHandler(farmerSvc)
	agentH := agents.NewHandler(agentSvc)
	transportH := transport.NewHandler(transportSvc)
	labourH := labour.NewHandler(labour.NewService(d.Pool))
	stockH := stock.NewHandler(stock.NewService(d.Pool))
	expensesH := expenses.NewHandler(expenses.NewService(d.Pool))
	cashbookH := cashbook.NewHandler(cashbook.NewService(d.Pool))
	approvalsH := approvals.NewHandler(approvals.NewService(d.Pool))
	attachmentsH := attachments.NewHandler(attachments.NewService(d.Pool, d.Store))
	farmerPayH := farmerpay.NewHandler(farmerpay.NewService(d.Pool))
	auditH := auditlog.NewHandler(auditlog.NewService(d.Pool))
	catalogH := catalog.NewHandler(catalog.NewService(d.Pool))
	sessionH := sessions.NewHandler(sessions.NewService(d.Pool))
	pricingH := pricing.NewHandler(pricing.NewService(d.Pool))
	dryMillH := drymill.NewHandler(drymill.NewService(d.Pool))
	loansH := loans.NewHandler(loans.NewService(d.Pool))
	oversightH := oversight.NewHandler(oversight.NewService(d.Pool))
	collectionSvc := collection.NewService(d.Pool)
	collectionH := collection.NewHandler(collectionSvc)
	offlineH := offline.NewHandler(offline.NewService(d.Pool, collectionSvc, farmerSvc, transportSvc))

	v1 := r.Group("/api/v1")
	// One allowance for the whole sign-in, so its steps cannot be flooded one at a time.
	identityH.RegisterPublic(v1, httpx.LimitByAddress(d.Cfg.SignInPerMinute, len(d.Cfg.TrustedProxies) > 0, d.Logger))
	app := registerAppDownload(v1, d.Cfg.AppDir)
	// Signs in with its first message, not a header: see liveHandler.
	v1.GET("/live", liveHandler(d.Pool, issuer, hub))

	authed := v1.Group("", authz.Authenticate(issuer))
	identityH.RegisterAuthenticated(authed)
	orgH.RegisterAuthenticated(authed)

	authed.GET("/platform/health", authz.RequireSystemAdmin(), healthHandler(d, stats, hub, started))
	authed.POST("/platform/app/android", authz.RequireSystemAdmin(), httpx.Handle((&appUpload{download: app, pool: d.Pool}).handle))

	tenant := authed.Group("", authz.RequireOrg(d.Pool))
	identityH.RegisterTenant(tenant)
	orgH.RegisterTenant(tenant)
	farmerH.RegisterTenant(tenant)
	agentH.RegisterTenant(tenant)
	transportH.RegisterTenant(tenant)
	auditH.RegisterTenant(tenant)
	labourH.RegisterTenant(tenant)
	stockH.RegisterTenant(tenant)
	dryMillH.RegisterTenant(tenant)
	loansH.RegisterTenant(tenant)
	expensesH.RegisterTenant(tenant)
	cashbookH.RegisterTenant(tenant)
	approvalsH.RegisterTenant(tenant)
	attachmentsH.RegisterTenant(tenant)
	farmerPayH.RegisterTenant(tenant)
	catalogH.RegisterTenant(tenant)
	sessionH.RegisterTenant(tenant)
	pricingH.RegisterTenant(tenant)
	collectionH.RegisterTenant(tenant)
	oversightH.RegisterTenant(tenant)
	offlineH.RegisterTenant(tenant)

	return r, nil
}
