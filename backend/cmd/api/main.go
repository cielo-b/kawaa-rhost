// Command api runs the Kawaa HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // IANA zones available even in minimal containers

	"github.com/redis/go-redis/v9"

	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
	"kawaa/internal/platform/live"
	"kawaa/internal/platform/objectstore"
	"kawaa/internal/server"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// The API always reads and writes timestamps in UTC; clients convert to the
	// user's time zone (readme §8). pgx returns timestamptz in time.Local.
	time.Local = time.UTC

	if err := config.LoadDotEnv(".env"); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var handler slog.Handler = slog.NewJSONHandler(os.Stdout, nil)
	if cfg.Env == "development" {
		handler = slog.NewTextHandler(os.Stdout, nil)
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)
	if err := cfg.ValidateAPI(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DB.AppURL())
	if err != nil {
		return err
	}
	defer pool.Close()

	hub := live.NewHub()
	store, err := openStore(ctx, cfg, logger)
	if err != nil {
		return err
	}
	rdb, err := openRedis(ctx, cfg, logger)
	if err != nil {
		return err
	}
	if rdb != nil {
		defer rdb.Close()
	}
	router, err := server.New(server.Deps{Cfg: cfg, Pool: pool, Logger: logger, Live: hub, Store: store, Redis: rdb, EnvFile: ".env"})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	// Shutdown leaves open sockets alone, so they are told to go.
	srv.RegisterOnShutdown(hub.Close)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		for _, u := range networkURLs(cfg.HTTPAddr) {
			// Phones on the same network use one of these as the server address.
			logger.Info("reachable at", "url", u)
		}
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// openStore connects to the file store. With none configured, attaching is switched off. If the store
// cannot be reached the API still starts outside production, so a developer without MinIO running can
// work on everything else; in production it refuses to start rather than lose slips.
func openStore(ctx context.Context, cfg config.Config, logger *slog.Logger) (objectstore.Store, error) {
	if !cfg.S3.Enabled() {
		logger.Warn("file store not configured: attaching files is switched off")
		return nil, nil
	}
	s3, err := objectstore.NewS3(objectstore.S3Config{
		Endpoint: cfg.S3.Endpoint, Bucket: cfg.S3.Bucket,
		AccessKey: cfg.S3.AccessKey, SecretKey: cfg.S3.SecretKey, Region: cfg.S3.Region,
	})
	if err != nil {
		return nil, err
	}
	setup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s3.EnsureBucket(setup); err != nil {
		if cfg.Env == "production" {
			return nil, err
		}
		logger.Warn("file store unreachable: attaching may fail until it is running", "err", err)
	}
	return s3, nil
}

// openRedis connects to Redis for two-factor's short-lived state. Without a URL it
// returns nil and two-factor is unavailable; with one that cannot be reached it
// fails, so a misconfigured deployment is noticed at start rather than at sign-in.
func openRedis(ctx context.Context, cfg config.Config, logger *slog.Logger) (*redis.Client, error) {
	if cfg.RedisURL == "" {
		logger.Warn("KAWAA_REDIS_URL is not set; two-factor sign-in is unavailable")
		return nil, nil
	}
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, fmt.Errorf("KAWAA_REDIS_URL: %w", err)
	}
	rdb := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("redis: %w", err)
	}
	return rdb, nil
}
