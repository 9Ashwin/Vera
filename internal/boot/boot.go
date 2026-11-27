package boot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/9Ashwin/relaydesk/internal/config"
	internaldb "github.com/9Ashwin/relaydesk/internal/db"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/9Ashwin/relaydesk/internal/handlers"
	"github.com/9Ashwin/relaydesk/internal/server"
	"github.com/9Ashwin/relaydesk/internal/telemetry"
	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// App holds wired application dependencies and lifecycle hooks.
type App struct {
	Config    config.Config
	Logger    *slog.Logger
	Telemetry *telemetry.Provider
	Pool      *pgxpool.Pool
	Queries   *sqlc.Queries
	Redis     *redis.Client
	Handler   http.Handler
}

// New initializes infrastructure, runs optional migrations, and constructs the HTTP handler.
func New(ctx context.Context, cfg config.Config) (*App, error) {
	logger := slog.Default()

	tp, err := telemetry.Setup(ctx, cfg.OTelServiceName, cfg.OTelEndpoint)
	if err != nil {
		return nil, fmt.Errorf("setup telemetry: %w", err)
	}

	if cfg.AutoMigrate {
		if err := internaldb.Migrate(cfg.DatabaseURL()); err != nil {
			_ = tp.Shutdown(ctx)
			return nil, fmt.Errorf("auto migrate: %w", err)
		}
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL())
	if err != nil {
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("parse db pool config: %w", err)
	}
	poolCfg.ConnConfig.Tracer = otelpgx.NewTracer()

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("ping redis: %w", err)
	}

	queries := sqlc.New(pool)
	healthHandler := handlers.NewHealthHandler(pool, rdb)
	router := server.NewRouter(server.Dependencies{
		Health: healthHandler,
	})

	return &App{
		Config:    cfg,
		Logger:    logger,
		Telemetry: tp,
		Pool:      pool,
		Queries:   queries,
		Redis:     rdb,
		Handler:   router,
	}, nil
}

// Close releases all infrastructure connections gracefully.
func (a *App) Close(ctx context.Context) error {
	var firstErr error
	if a.Redis != nil {
		if err := a.Redis.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if a.Pool != nil {
		a.Pool.Close()
	}
	if a.Telemetry != nil {
		if err := a.Telemetry.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
