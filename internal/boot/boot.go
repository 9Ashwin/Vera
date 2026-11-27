package boot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/9Ashwin/relaydesk/internal/assistant"
	"github.com/9Ashwin/relaydesk/internal/auth"
	"github.com/9Ashwin/relaydesk/internal/config"
	"github.com/9Ashwin/relaydesk/internal/conversation"
	internaldb "github.com/9Ashwin/relaydesk/internal/db"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/9Ashwin/relaydesk/internal/handlers"
	"github.com/9Ashwin/relaydesk/internal/server"
	"github.com/9Ashwin/relaydesk/internal/telemetry"
	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Options allows tests to tune runtime knobs like rate limits or custom LLM HTTP client.
type Options struct {
	PublicRateLimit  int64
	PublicRateWindow time.Duration
	LLMHTTPClient    *http.Client
}

// App holds wired application dependencies and lifecycle hooks.
type App struct {
	Config              config.Config
	Logger              *slog.Logger
	Telemetry           *telemetry.Provider
	Pool                *pgxpool.Pool
	Queries             *sqlc.Queries
	Redis               *redis.Client
	AuthService         *auth.Service
	ConversationService *conversation.Service
	AssistantEngine     *assistant.Engine
	Handler             http.Handler
}

// New initializes infrastructure, runs optional migrations, seeds default data, and builds the HTTP handler.
func New(ctx context.Context, cfg config.Config, opts ...Options) (*App, error) {
	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}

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
	authSvc := auth.NewService(queries, cfg.JWTSecret, cfg.VisitorTokenSecret)
	if err := authSvc.SeedDefaultWorkspace(ctx); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default workspace: %w", err)
	}

	convSvc := conversation.NewService(queries)
	modelRouter := assistant.NewModelRouter(assistant.RouterConfig{
		BaseURL:       cfg.LLMBaseURL,
		APIKey:        cfg.LLMAPIKey,
		PrimaryModel:  cfg.LLMPrimaryModel,
		FastModel:     cfg.LLMFastModel,
		FallbackModel: cfg.LLMFallbackModel,
		HTTPClient:    opt.LLMHTTPClient,
	})
	engine := assistant.NewEngine(modelRouter, convSvc)

	healthHandler := handlers.NewHealthHandler(pool, rdb)
	authHandler := handlers.NewAuthHandler(authSvc)
	chatHandler := handlers.NewChatHandler(convSvc, engine)

	router := server.NewRouter(server.Dependencies{
		Health:           healthHandler,
		Auth:             authHandler,
		Chat:             chatHandler,
		AuthService:      authSvc,
		Redis:            rdb,
		PublicRateLimit:  opt.PublicRateLimit,
		PublicRateWindow: opt.PublicRateWindow,
	})

	return &App{
		Config:              cfg,
		Logger:              logger,
		Telemetry:           tp,
		Pool:                pool,
		Queries:             queries,
		Redis:               rdb,
		AuthService:         authSvc,
		ConversationService: convSvc,
		AssistantEngine:     engine,
		Handler:             router,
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
