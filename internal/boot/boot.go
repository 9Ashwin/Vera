package boot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/conversation"
	internaldb "github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/fallback"
	"github.com/9Ashwin/vera/internal/handlers"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/server"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/exaring/otelpgx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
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
	EcommerceService    *ecommerce.Service
	CommerceProvider    ecommerce.Provider
	LedgerService       *ledger.Service
	ApprovalService     *ledger.ApprovalService
	HandoffService      *handoff.Service
	KnowledgeService    *knowledge.Service
	TicketService       *ticket.Service
	FallbackService     *fallback.Service
	EvalStudioService   *evalstudio.Service
	AttachmentService   *attachments.Service
	MemoryService       *memory.Service
	SettingsService     *settings.Service
	AutomationService   *automation.Service
	OpsProService       *opspro.Service
	Broker              *realtime.Broker
	RunRegistry         *realtime.RunRegistry
	AssistantEngine     *assistant.Engine
	stopSandboxReaper   context.CancelFunc
	Handler             http.Handler
}

// New initializes infrastructure, runs optional migrations, seeds default data, and builds the pure API HTTP handler.
func New(ctx context.Context, cfg config.Config, opts ...Options) (*App, error) {
	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}

	logger := slog.Default()

	tp, err := telemetry.Setup(ctx, telemetry.Options{
		ServiceName:       cfg.OTelServiceName,
		OTLPEndpoint:      cfg.OTelEndpoint,
		OTLPHeaders:       cfg.OTelHeaders,
		LangfuseBaseURL:   cfg.LangfuseBaseURL,
		LangfusePublicKey: cfg.LangfusePublicKey,
		LangfuseSecretKey: cfg.LangfuseSecretKey,
	})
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
	authSvc.SetBootstrapAdmin(cfg.BootstrapAdminEmail, cfg.BootstrapAdminPassword)
	if err := authSvc.SeedDefaultWorkspace(ctx); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default workspace: %w", err)
	}

	convSvc := conversation.NewService(queries)
	broker := realtime.NewBroker(rdb)
	runRegistry := realtime.NewRunRegistry(rdb)
	ecomSvc := ecommerce.NewService()
	var commerceProv ecommerce.Provider = ecomSvc
	if cfg.CommerceAPIURL != "" {
		commerceProv = ecommerce.NewHTTPClient(cfg.CommerceAPIURL, cfg.CommerceHMACSecret)
		logger.Info("commerce adapter configured", "mode", "http", "url", cfg.CommerceAPIURL, "hmac_enabled", cfg.CommerceHMACSecret != "")
	}
	ledgerSvc := ledger.NewService(queries)
	handoffSvc := handoff.NewService(queries, convSvc, authSvc, broker)
	ticketSvc := ticket.NewService(queries, rdb, broker)
	fallbackSvc := fallback.NewService(queries)
	if err := fallbackSvc.SeedDefaultRules(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default fallback rules: %w", err)
	}

	embedder := knowledge.NewEmbedder(cfg.LLMEmbedBaseURL, cfg.LLMEmbedAPIKey, cfg.LLMEmbedModel)
	embedder.SetCache(rdb)
	if cfg.LLMEmbedModel != "" {
		logger.Info("remote embedding configured", "model", cfg.LLMEmbedModel, "base_url", cfg.LLMEmbedBaseURL, "redis_cache", true)
	}
	knowledgeSvc := knowledge.NewService(pool, queries, authSvc, embedder)
	if cfg.LLMRerankModel != "" {
		reranker := knowledge.NewReranker(cfg.LLMRerankBaseURL, cfg.LLMRerankAPIKey, cfg.LLMRerankModel)
		knowledgeSvc.SetReranker(reranker)
		logger.Info("cross-encoder reranker configured", "model", cfg.LLMRerankModel, "base_url", cfg.LLMRerankBaseURL)
	}
	if err := knowledgeSvc.SeedDefaultPolicies(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default policies: %w", err)
	}

	attachSvc := attachments.NewService(queries, cfg.UploadDir, attachments.VisionConfig{
		BaseURL: cfg.LLMBaseURL,
		APIKey:  cfg.LLMAPIKey,
		Model:   cfg.LLMVisionModel,
	})
	memorySvc := memory.NewService(queries)
	settingsSvc := settings.NewService(queries, authSvc, cfg)
	if err := settingsSvc.EnsureDefaults(ctx, authSvc.DefaultWorkspaceID(), "Vera 旗舰店客服"); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default workspace settings: %w", err)
	}
	if gID := authSvc.GlobalWorkspaceID(); gID != uuid.Nil {
		_ = knowledgeSvc.SeedEnglishGlobalPolicies(ctx, gID)
		_ = settingsSvc.EnsureEnglishGlobalDefaults(ctx, gID)
		_ = fallbackSvc.SeedDefaultRulesForLocale(ctx, gID, i18n.LocaleEN)
	}

	approvalSvc := ledger.NewApprovalService(queries, ledgerSvc, convSvc, authSvc, func(ctx context.Context, toolName, buyerExternalID string, args map[string]any, idempotencyKey string) (any, error) {
		orderID := fmt.Sprint(args["order_id"])
		reason := fmt.Sprint(args["reason"])
		switch toolName {
		case "create_refund":
			return commerceProv.CreateRefund(ctx, buyerExternalID, orderID, reason, idempotencyKey)
		case "create_return":
			return commerceProv.CreateReturn(ctx, buyerExternalID, orderID, reason)
		default:
			return nil, fmt.Errorf("unsupported write tool: %s", toolName)
		}
	})
	approvalSvc.SetBroker(broker)

	modelRouter := assistant.NewModelRouter(assistant.RouterConfig{
		ProviderType:  assistant.ProviderType(cfg.LLMProvider),
		BaseURL:       cfg.LLMBaseURL,
		APIKey:        cfg.LLMAPIKey,
		PrimaryModel:  cfg.LLMPrimaryModel,
		FastModel:     cfg.LLMFastModel,
		FallbackModel: cfg.LLMFallbackModel,
		HTTPClient:    opt.LLMHTTPClient,
	})
	engine := assistant.NewEngine(modelRouter, convSvc)
	engine.SetObserver(func(obsCtx context.Context, in assistant.RunInput, out assistant.RunOutcome) {
		_, _ = queries.InsertAgentRun(obsCtx, sqlc.InsertAgentRunParams{
			WorkspaceID:      pgtype.UUID{Bytes: in.WorkspaceID, Valid: true},
			ConversationID:   pgtype.UUID{Bytes: in.ConversationID, Valid: true},
			ModelSlot:        string(out.ModelSlot),
			ModelName:        out.ModelName,
			PromptTokens:     int32(out.PromptTokens),
			CompletionTokens: int32(out.CompletionTokens),
			LatencyMs:        out.LatencyMs,
			TtftMs:           out.TTFTMs,
			ToolCalls:        int32(out.ToolCalls),
			Outcome:          out.Status,
			TraceID:          telemetry.TraceID(obsCtx),
		})
	})
	engine.SetFallbackHandler(func(fbCtx context.Context, in assistant.RunInput, cause error) (assistant.FallbackResult, error) {
		res, evalErr := fallbackSvc.Evaluate(fbCtx, in.WorkspaceID, in.UserMessage)
		if evalErr != nil {
			return assistant.FallbackResult{}, evalErr
		}
		out := assistant.FallbackResult{
			Handled:         true,
			RuleName:        res.RuleName,
			ResponseText:    res.ResponseText,
			MenuOptions:     res.MenuOptions,
			EscalateToHuman: res.EscalateToHuman,
		}
		if res.EscalateToHuman {
			if pkg, hErr := handoffSvc.Escalate(fbCtx, handoff.EscalateInput{
				WorkspaceID:       in.WorkspaceID,
				ConversationID:    in.ConversationID,
				Reason:            "llm_degradation_handoff",
				Intent:            in.UserMessage,
				VerifiedEntities:  map[string]any{"buyer_external_id": in.BuyerExternalID},
				ActionsTaken:      []string{"deterministic_fallback_chain"},
				SuggestedNextStep: "大模型引擎异常触发降级转人工，请人工坐席优先接待。",
			}); hErr == nil {
				out.HandoffPayload = map[string]any{
					"handoff_package_id":  uuid.UUID(pkg.ID.Bytes).String(),
					"reason":              pkg.Reason,
					"intent":              pkg.Intent,
					"suggested_next_step": pkg.SuggestedNextStep,
				}
			}
		}
		return out, nil
	})
	ecommerce.RegisterTools(engine, commerceProv, approvalSvc)
	handoff.RegisterTool(engine, handoffSvc)
	_ = knowledge.RegisterProviders(engine, knowledgeSvc, authSvc.DefaultWorkspaceID())
	engine.RegisterContextProvider(memorySvc.NewContextProvider())

	evalStudioSvc := evalstudio.NewService(queries, convSvc, engine, tp)
	if err := evalStudioSvc.SeedDefaultDataset(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default eval dataset: %w", err)
	}
	if gID := authSvc.GlobalWorkspaceID(); gID != uuid.Nil {
		_ = evalStudioSvc.SeedEnglishDefaultDataset(ctx, gID)
	}

	automationSvc := automation.NewService(pool, queries, commerceProv, evalStudioSvc, broker)
	automationSvc.SetTicketService(ticketSvc)
	if err := automationSvc.SeedDefaultRules(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		_ = rdb.Close()
		pool.Close()
		_ = tp.Shutdown(ctx)
		return nil, fmt.Errorf("seed default automation rules: %w", err)
	}
	if gID := authSvc.GlobalWorkspaceID(); gID != uuid.Nil {
		_ = automationSvc.SeedDefaultRules(ctx, gID)
	}

	opsProSvc := opspro.NewService(pool, convSvc, knowledgeSvc, ticketSvc, broker)
	opsProSvc.SetAuthService(authSvc)
	engine.RegisterContextProvider(opsProSvc.NewVisitorActivityContextProvider())
	_ = opsProSvc.EnsureDefaultSkillGroups(ctx, authSvc.DefaultWorkspaceID())
	_ = opsProSvc.EnsureDefaultAgentProfiles(ctx, authSvc.DefaultWorkspaceID())
	_ = opsProSvc.EnsureDefaultCannedResponses(ctx, authSvc.DefaultWorkspaceID(), i18n.LocaleZH)
	_ = opsProSvc.EnsureDefaultMacros(ctx, authSvc.DefaultWorkspaceID(), i18n.LocaleZH)
	if gID := authSvc.GlobalWorkspaceID(); gID != uuid.Nil {
		_ = opsProSvc.EnsureDefaultSkillGroupsForLocale(ctx, gID, i18n.LocaleEN)
		_ = opsProSvc.EnsureDefaultAgentProfilesForLocale(ctx, gID, i18n.LocaleEN)
		_ = opsProSvc.EnsureDefaultCannedResponses(ctx, gID, i18n.LocaleEN)
		_ = opsProSvc.EnsureDefaultMacros(ctx, gID, i18n.LocaleEN)
	}
	automationSvc.SetTickHook(func(tCtx context.Context) {
		opsProSvc.WakeDueSnoozedConversations(tCtx)
	})
	automationSvc.Start(ctx)
	handoffSvc.SetLifecycleHooks(
		func(hCtx context.Context, wsID, convID uuid.UUID, hint string) {
			opsProSvc.AutoAssignSkillGroup(hCtx, wsID, convID, hint)
			_, _ = opsProSvc.DrainWaitingQueue(hCtx, wsID, false)
		},
		func(wsID, convID uuid.UUID) {
			qaCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = opsProSvc.InspectConversation(qaCtx, wsID, convID)
		},
	)
	handoffSvc.SetSlotFreedHook(func(wsID uuid.UUID) {
		drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = opsProSvc.DrainWaitingQueue(drainCtx, wsID, false)
	})

	healthHandler := handlers.NewHealthHandler(pool, rdb)
	authHandler := handlers.NewAuthHandler(authSvc)
	authHandler.SetPolicy(handlers.AuthPolicy{
		DemoQuickLogin:    cfg.EnableDemoQuickLogin,
		SandboxEnabled:    cfg.SandboxEnabled,
		SandboxInviteCode: cfg.SandboxInviteCode,
		SandboxTTLHours:   cfg.SandboxTTLHours,
		SandboxMaxActive:  cfg.SandboxMaxActive,
		SandboxMaxAITurns: cfg.SandboxMaxAITurns,
	})
	chatHandler := handlers.NewChatHandler(convSvc, engine, handoffSvc, broker)
	chatHandler.ConfigurePhase4(memorySvc, settingsSvc, queries)
	chatHandler.ConfigureOpsPro(opsProSvc)
	chatHandler.ConfigureAutomation(automationSvc)
	chatHandler.ConfigureRunRegistry(runRegistry)
	chatHandler.ConfigureSandboxGuard(authSvc, cfg.SandboxMaxAITurns)
	approvalHandler := handlers.NewApprovalHandler(approvalSvc, ledgerSvc, convSvc)
	handoffHandler := handlers.NewHandoffHandler(handoffSvc, convSvc, broker)
	knowledgeHandler := handlers.NewKnowledgeHandler(knowledgeSvc)
	metricsHandler := handlers.NewMetricsHandler(queries)
	opsPhase2Handler := handlers.NewOpsPhase2Handler(queries, convSvc, commerceProv, knowledgeSvc, engine, ticketSvc, fallbackSvc, authSvc, tp)
	evalStudioHandler := handlers.NewEvalStudioHandler(evalStudioSvc, authSvc, tp)
	phase4Handler := handlers.NewPhase4Handler(
		queries, authSvc, attachSvc, settingsSvc, memorySvc, automationSvc,
		knowledgeSvc, fallbackSvc, convSvc, engine, broker, cfg.VisitorAppURL,
	)
	phase4Handler.ConfigureRunRegistry(runRegistry)
	phase4Handler.SetOperatorOnlineHook(func(wsID uuid.UUID) {
		drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = opsProSvc.DrainWaitingQueue(drainCtx, wsID, false)
	})
	opsProHandler := handlers.NewOpsProHandler(opsProSvc)

	router := server.NewRouter(server.Dependencies{
		Health:                     healthHandler,
		Auth:                       authHandler,
		Chat:                       chatHandler,
		Approvals:                  approvalHandler,
		Handoff:                    handoffHandler,
		Knowledge:                  knowledgeHandler,
		Metrics:                    metricsHandler,
		OpsPhase2:                  opsPhase2Handler,
		EvalStudio:                 evalStudioHandler,
		Phase4:                     phase4Handler,
		OpsPro:                     opsProHandler,
		AuthService:                authSvc,
		Redis:                      rdb,
		PublicRateLimit:            opt.PublicRateLimit,
		PublicRateWindow:           opt.PublicRateWindow,
		SandboxRateLimitHour:       int64(cfg.SandboxRateLimitHour),
		SandboxRateLimitDay:        int64(cfg.SandboxRateLimitDay),
		VisitorMsgRateLimitMin:     int64(cfg.VisitorMsgRateLimitMin),
		VisitorMsgRateLimitDay:     int64(cfg.VisitorMsgRateLimitDay),
		VisitorUploadRateLimitHour: int64(cfg.VisitorUploadRateLimitHour),
	})

	reaperCtx, stopReaper := context.WithCancel(context.Background())
	go func() {
		if n, rErr := authSvc.CleanupExpiredSandboxes(reaperCtx); rErr == nil && n > 0 {
			logger.Info("cleaned up expired demo sandboxes", "count", n)
		}
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-reaperCtx.Done():
				return
			case <-ticker.C:
				if n, rErr := authSvc.CleanupExpiredSandboxes(reaperCtx); rErr == nil && n > 0 {
					logger.Info("cleaned up expired demo sandboxes", "count", n)
				}
			}
		}
	}()

	app := &App{
		Config:              cfg,
		Logger:              logger,
		Telemetry:           tp,
		Pool:                pool,
		Queries:             queries,
		Redis:               rdb,
		AuthService:         authSvc,
		ConversationService: convSvc,
		EcommerceService:    ecomSvc,
		CommerceProvider:    commerceProv,
		LedgerService:       ledgerSvc,
		ApprovalService:     approvalSvc,
		HandoffService:      handoffSvc,
		KnowledgeService:    knowledgeSvc,
		TicketService:       ticketSvc,
		FallbackService:     fallbackSvc,
		EvalStudioService:   evalStudioSvc,
		AttachmentService:   attachSvc,
		MemoryService:       memorySvc,
		SettingsService:     settingsSvc,
		AutomationService:   automationSvc,
		OpsProService:       opsProSvc,
		Broker:              broker,
		RunRegistry:         runRegistry,
		AssistantEngine:     engine,
		stopSandboxReaper:   stopReaper,
		Handler:             router,
	}
	authHandler.SetSandboxSeeder(func(sCtx context.Context, wsID uuid.UUID, locale string) error {
		return SeedIsolatedSandboxWorkspace(sCtx, app, wsID, locale)
	})
	if cfg.SeedDemoData {
		if sum, sErr := SeedShowcaseDemoData(ctx, app); sErr != nil {
			logger.Warn("showcase demo seed failed", "error", sErr)
		} else if len(sum.SeededWorkspaces) > 0 {
			logger.Info("showcase demo data seeded", "workspaces", sum.SeededWorkspaces, "conversations", sum.Conversations, "approvals", sum.Approvals, "tickets", sum.Tickets)
		}
	}
	return app, nil
}

// Close releases all infrastructure connections gracefully.
func (a *App) Close(ctx context.Context) error {
	var firstErr error
	if a.stopSandboxReaper != nil {
		a.stopSandboxReaper()
	}
	if a.AutomationService != nil {
		a.AutomationService.Stop()
	}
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
