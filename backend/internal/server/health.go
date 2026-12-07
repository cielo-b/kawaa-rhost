package server

import (
	"context"
	"log/slog"
	"net/http"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"kawaa/internal/platform/authz"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/httpx"
	"kawaa/internal/platform/live"
)

// healthTimeout bounds each check, so that one dependency hanging does not hang
// the page that is there to say so.
const healthTimeout = 2 * time.Second

// slowQueries is how many of the slowest statements are reported.
const slowQueries = 10

const (
	healthOK       = "ok"
	healthDegraded = "degraded"
	healthDown     = "down"
	healthOff      = "off" // not configured
)

// ServiceHealth is one thing the API depends on.
type ServiceHealth struct {
	Key       string `json:"key"`    // database | redis | file_store
	Status    string `json:"status"` // ok | down | off
	LatencyMS int64  `json:"latency_ms"`
}

// DatabaseHealth describes the database and this process's connections to it.
// Version and size are empty when it cannot be reached.
type DatabaseHealth struct {
	Version          string `json:"version"`
	SizeBytes        int64  `json:"size_bytes"`
	ConnectionsInUse int32  `json:"connections_in_use"`
	ConnectionsIdle  int32  `json:"connections_idle"`
	ConnectionsMax   int32  `json:"connections_max"`
	// ConnectionWaits is how often a request had to wait for a connection.
	ConnectionWaits int64 `json:"connection_waits"`
}

// RuntimeHealth describes the API process.
type RuntimeHealth struct {
	GoVersion       string `json:"go_version"`
	Revision        string `json:"revision"` // empty when the build does not record it
	Goroutines      int    `json:"goroutines"`
	MemoryBytes     uint64 `json:"memory_bytes"`
	LiveConnections int    `json:"live_connections"`
}

// PlatformHealth is what GET /platform/health answers.
type PlatformHealth struct {
	Status        string          `json:"status"` // ok | degraded | down
	CheckedAt     time.Time       `json:"checked_at"`
	StartedAt     time.Time       `json:"started_at"`
	UptimeSeconds int64           `json:"uptime_seconds"`
	Environment   string          `json:"environment"`
	Services      []ServiceHealth `json:"services"`
	Database      DatabaseHealth  `json:"database"`
	Storage       StorageHealth   `json:"storage"`
	Traffic       httpx.Traffic   `json:"traffic"`
	// SlowQueries is ranked and narrowed as the request asked; slowest on average first by default.
	SlowQueries []db.QueryStat `json:"slow_queries"`
	Runtime     RuntimeHealth  `json:"runtime"`
}

type pinger interface{ Ping(context.Context) error }

// healthHandler serves GET /api/v1/platform/health, for the system tier. It
// always answers 200 when it can answer at all: what is wrong is in the body.
// (/readyz is the one for load balancers.)
func healthHandler(d Deps, stats *httpx.Stats, hub *live.Hub, started time.Time) gin.HandlerFunc {
	return func(c *gin.Context) {
		queries := db.QueryFilter{Order: db.QueryOrder(c.Query("query_sort")), Search: c.Query("query_search"), Limit: slowQueries}
		if !queries.Order.Valid() {
			httpx.WriteError(c, httpx.FieldErr("query_sort", "Must be average, slowest, total or calls."))
			return
		}
		var redisPing func(context.Context) error
		if d.Redis != nil {
			redisPing = func(ctx context.Context) error { return d.Redis.Ping(ctx).Err() }
		}
		var storePing func(context.Context) error
		if d.Store != nil {
			// A store with nothing to ping (the in-memory one) is as reachable as the process.
			storePing = func(context.Context) error { return nil }
			if p, ok := d.Store.(pinger); ok {
				storePing = p.Ping
			}
		}

		pool := d.Pool.Stat()
		database := DatabaseHealth{
			ConnectionsInUse: pool.AcquiredConns(),
			ConnectionsIdle:  pool.IdleConns(),
			ConnectionsMax:   pool.MaxConns(),
			ConnectionWaits:  pool.EmptyAcquireCount(),
		}
		databasePing := func(ctx context.Context) error {
			return d.Pool.QueryRow(db.Untraced(ctx),
				`SELECT current_setting('server_version'), pg_database_size(current_database())`).
				Scan(&database.Version, &database.SizeBytes)
		}

		checks := []struct {
			key  string
			ping func(context.Context) error
		}{{"database", databasePing}, {"redis", redisPing}, {"file_store", storePing}}
		services := make([]ServiceHealth, len(checks))
		var wg sync.WaitGroup
		for i, check := range checks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				services[i] = probe(c.Request.Context(), d.Logger, check.key, check.ping)
			}()
		}
		wg.Wait()

		storage := StorageHealth{LargestTables: []TableSize{}}
		var diskErr error
		if storage.DiskTotalBytes, storage.DiskFreeBytes, diskErr = diskSpace("."); diskErr != nil {
			d.Logger.Warn("health check failed", "service", "disk", "err", diskErr)
		}
		// Only worth asking a database that has just answered.
		if services[0].Status == healthOK {
			ctx, cancel := context.WithTimeout(db.Untraced(c.Request.Context()), healthTimeout)
			defer cancel()
			if err := readStorage(ctx, d, authz.From(c).Scope(), &storage); err != nil {
				d.Logger.Warn("health check failed", "service", "storage", "err", err)
			}
		}

		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		now := time.Now().UTC()
		c.JSON(http.StatusOK, PlatformHealth{
			Status:        overall(services),
			CheckedAt:     now,
			StartedAt:     started,
			UptimeSeconds: int64(now.Sub(started).Seconds()),
			Environment:   d.Cfg.Env,
			Services:      services,
			Database:      database,
			Storage:       storage,
			Traffic:       stats.Snapshot(),
			SlowQueries:   db.SlowestQueries(d.Pool, queries),
			Runtime: RuntimeHealth{
				GoVersion:       runtime.Version(),
				Revision:        revision(),
				Goroutines:      runtime.NumGoroutine(),
				MemoryBytes:     mem.Sys,
				LiveConnections: hub.Count(),
			},
		})
	}
}

// probe times one check. The cause of a failure goes to the log, not the answer:
// it can name hosts and accounts.
func probe(ctx context.Context, logger *slog.Logger, key string, ping func(context.Context) error) ServiceHealth {
	if ping == nil {
		return ServiceHealth{Key: key, Status: healthOff}
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	start := time.Now()
	err := ping(ctx)
	s := ServiceHealth{Key: key, Status: healthOK, LatencyMS: time.Since(start).Milliseconds()}
	if err != nil {
		s.Status = healthDown
		logger.Warn("health check failed", "service", key, "err", err)
	}
	return s
}

// overall is down without the database, which nothing works without, and
// degraded when something else that is configured fails.
func overall(services []ServiceHealth) string {
	status := healthOK
	for _, s := range services {
		if s.Status != healthDown {
			continue
		}
		if s.Key == "database" {
			return healthDown
		}
		status = healthDegraded
	}
	return status
}

// revision is the commit the binary was built from.
func revision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}
