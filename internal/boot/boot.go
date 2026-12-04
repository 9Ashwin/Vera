package boot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/conversation"
	internaldb "github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/embedchannel"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/fallback"
	"github.com/9Ashwin/vera/internal/handlers"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/modelcatalog"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/9Ashwin/vera/internal/server"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/9Ashwin/vera/internal/ticket"
	rootskills "github.com/9Ashwin/vera/skills"
	a2acore "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/exaring/otelpgx"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/exp/appinfo"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/server/adka2a/v2"
	"google.golang.org/adk/v2/server/adkrest"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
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
	ResilientRouter     *adkruntime.ResilientRouter
	FenceService        *runtimefence.Service
	ADKSessionService   *adkruntime.PGSessionService
	ADKArtifactService  *adkruntime.PGArtifactService
	ADKMemoryService    *adkruntime.PGMemoryService
	ADKAppLoader        *adkruntime.AppLoader
	ADKPluginConfig     runner.PluginConfig
	ChannelRegistry     *channel.Registry
	DedupStore          *channel.DedupStore
	OutboxService       *channel.OutboxService
	IMManager           *channel.IMManager
	stopSandboxReaper   context.CancelFunc
	stopOutboxWorker    context.CancelFunc
	stopMemoryWorker    context.CancelFunc
	Handler             http.Handler
}

// New initializes infrastructure, runs optional migrations, seeds default data, and builds the pure API HTTP handler.
func New(ctx context.Context, cfg config.Config, opts ...Options) (*App, error) {
	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}

	// Register all configured runtime secrets before initializing logging or agents.
	registerRuntimeSecrets(cfg)
	logger := slog.New(redact.NewSlogHandler(slog.NewTextHandler(os.Stderr, nil), redact.Default()))
	slog.SetDefault(logger)

	if cfg.AutoMigrate {
		if err := internaldb.Migrate(cfg.DatabaseURL()); err != nil {
			return nil, fmt.Errorf("auto migrate: %w", err)
		}
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL())
	if err != nil {
		return nil, fmt.Errorf("parse db pool config: %w", err)
	}
	poolCfg.ConnConfig.Tracer = otelpgx.NewTracer()

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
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
		return nil, fmt.Errorf("ping redis: %w", err)
	}

	var tp *telemetry.Provider
	cleanupOnErr := func() {
		_ = rdb.Close()
		pool.Close()
		if tp != nil {
			_ = tp.Shutdown(ctx)
		}
	}

	queries := sqlc.New(pool)
	authSvc := auth.NewService(queries, cfg.JWTSecret, cfg.VisitorTokenSecret)
	authSvc.SetBootstrapAdmin(cfg.BootstrapAdminEmail, cfg.BootstrapAdminPassword)
	authSvc.SetSSOTicketStore(auth.NewSSOTicketStore(rdb))
	if err := authSvc.SeedDefaultWorkspace(ctx); err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("seed default workspace: %w", err)
	}

	convSvc := conversation.NewService(queries)
	fenceSvc := runtimefence.New(pool, queries)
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
	handoffSvc.SetFenceService(fenceSvc)
	ticketSvc := ticket.NewService(queries, rdb, broker)
	fallbackSvc := fallback.NewService(queries)
	if err := fallbackSvc.SeedDefaultRules(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		cleanupOnErr()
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
		cleanupOnErr()
		return nil, fmt.Errorf("seed default policies: %w", err)
	}

	attachSvc := attachments.NewService(queries, cfg.UploadDir, attachments.VisionConfig{
		BaseURL: cfg.LLMBaseURL,
		APIKey:  cfg.LLMAPIKey,
		Model:   cfg.LLMVisionModel,
	})
	memorySvc := memory.NewService(queries)
	memorySvc.SetPool(pool)
	memorySvc.SetEmbedder(embedder)
	memorySvc.SetLogger(logger)
	settingsSvc := settings.NewService(queries, authSvc, cfg)
	memorySvc.SetSettingsReader(func(sCtx context.Context, wsID uuid.UUID) (memory.WorkspaceMemoryConfig, error) {
		dto, sErr := settingsSvc.Get(sCtx, wsID)
		if sErr != nil {
			return memory.WorkspaceMemoryConfig{}, sErr
		}
		return memory.WorkspaceMemoryConfig{
			Mode:                dto.MemoryMode,
			ExtractDelaySeconds: dto.MemoryExtractDelaySeconds,
			VectorRecall:        dto.MemoryVectorRecall,
			Instructions:        dto.MemoryInstructions,
		}, nil
	})
	memorySvc.SetAuditRecorder(authSvc.RecordAudit)
	if err := settingsSvc.EnsureDefaults(ctx, authSvc.DefaultWorkspaceID(), "Vera 旗舰店客服"); err != nil {
		cleanupOnErr()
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

	opsProSvc := opspro.NewService(pool, convSvc, knowledgeSvc, ticketSvc, broker)
	opsProSvc.SetAuthService(authSvc)
	opsProSvc.SetFenceService(fenceSvc)
	// Wire IM employee dispatcher after channelReg initialization below.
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

	// Build ADK-Go v2 PostgreSQL services and resilient multi-tier model router.
	pgSessionSvc := adkruntime.NewPGSessionService(pool)
	pgArtifactSvc := adkruntime.NewPGArtifactService(pool)
	pgMemorySvc := adkruntime.NewPGMemoryService(pool)
	resilientRouter, err := adkruntime.NewRouterFromAppConfig(ctx, cfg, opt.LLMHTTPClient)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("init ADK resilient router: %w", err)
	}
	memorySvc.SetRouter(resilientRouter)

	engine := assistant.NewEngine(resilientRouter, convSvc)
	engine.SetFenceService(fenceSvc)
	engine.SetCompactionStore(&pgCompactionStore{q: queries})
	engine.SetObserver(func(obsCtx context.Context, in assistant.RunInput, out assistant.RunOutcome) {
		_, _ = queries.InsertAgentRun(obsCtx, sqlc.InsertAgentRunParams{
			WorkspaceID:      pgtype.UUID{Bytes: in.WorkspaceID, Valid: true},
			ConversationID:   pgtype.UUID{Bytes: in.ConversationID, Valid: true},
			VisitorID:        pgtype.UUID{Bytes: in.VisitorID, Valid: in.VisitorID != uuid.Nil},
			ModelSlot:        string(out.ModelSlot),
			ModelName:        out.ModelName,
			PromptTokens:     int32(out.PromptTokens),
			CompletionTokens: int32(out.CompletionTokens),
			EstimatedCostUsd: modelcatalog.EstimateCostUSD(out.ModelName, out.PromptTokens, out.CompletionTokens),
			LatencyMs:        out.LatencyMs,
			TtftMs:           out.TTFTMs,
			ToolCalls:        int32(out.ToolCalls),
			Outcome:          out.Status,
			CacheHit:         out.CacheHit,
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
	knowledge.RegisterTools(engine, knowledgeSvc)
	_ = knowledge.RegisterProviders(engine, knowledgeSvc, authSvc.DefaultWorkspaceID())
	engine.RegisterContextProvider(memorySvc.NewContextProvider())
	engine.RegisterContextProvider(opsProSvc.NewVisitorActivityContextProvider())
	memorySvc.RegisterTool(engine)
	wireRuntimeGuardsAndCache(engine, queries, settingsSvc, handoffSvc, authSvc, approvalSvc, embedder)

	// Build ADK REST + AppInfo + A2A surface BEFORE initializing telemetry so ADK REST's
	// SpanProcessor & LogProcessor are attached to Vera's single global OTel TracerProvider & LoggerProvider.
	guardrailPlugin, err := adkruntime.NewGuardrailPlugin(adkruntime.GuardrailConfig{
		Name:      "vera_guardrail",
		FastModel: resilientRouter.FastModel(),
		Redact:    redact.Redact,
	})
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("init ADK guardrail plugin: %w", err)
	}
	adkPluginCfg := runner.PluginConfig{
		Plugins: []*plugin.Plugin{guardrailPlugin},
	}

	defaultWSID := authSvc.DefaultWorkspaceID()
	workspaceSkillProvider := adkruntime.WorkspaceSkillProviderFunc(func(sCtx context.Context, rawWSID string) ([]adkruntime.SkillRecord, error) {
		wsID := defaultWSID
		if parsed, pErr := uuid.Parse(strings.TrimSpace(rawWSID)); pErr == nil {
			wsID = parsed
		}
		skills, lErr := opsProSvc.ListWorkspaceSkills(sCtx, wsID)
		if lErr != nil {
			return nil, lErr
		}
		records := make([]adkruntime.SkillRecord, 0, len(skills))
		for _, s := range skills {
			records = append(records, adkruntime.SkillRecord{
				Slug:        s.Slug,
				Name:        s.Name,
				Description: s.Description,
				Content:     s.Content,
				Enabled:     s.Enabled,
			})
		}
		return records, nil
	})
	engine.SetSkillSourceFactory(func(wsID uuid.UUID) skill.Source {
		return adkruntime.NewMergedSkillSource(adkruntime.MergedSkillSourceConfig{
			EmbeddedFS:  rootskills.FS,
			WorkspaceID: wsID.String(),
			Provider:    workspaceSkillProvider,
		})
	})
	engine.SetWorkspaceAPIToolsProvider(opsProSvc.BuildWorkspaceADKTools)

	skillSource := adkruntime.NewMergedSkillSource(adkruntime.MergedSkillSourceConfig{
		EmbeddedFS:  rootskills.FS,
		WorkspaceID: defaultWSID.String(),
		Provider:    workspaceSkillProvider,
	})

	adkTools := make([]tool.Tool, 0, len(engine.BaseTools()))
	for _, t := range engine.BaseTools() {
		adapted, aErr := assistant.ToADKTool(t)
		if aErr != nil {
			cleanupOnErr()
			return nil, fmt.Errorf("adapt tool %q for ADK surface: %w", t.Name(), aErr)
		}
		adkTools = append(adkTools, adapted)
	}
	defaultWSAPITools, _ := opsProSvc.BuildWorkspaceADKTools(ctx, defaultWSID)

	rootADKAgent, err := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Name:              "vera_support_agent",
		Description:       "Vera e-commerce customer support agent powered by ADK-Go v2",
		Model:             resilientRouter,
		SystemPrompt:      assistant.DefaultSystemPrompt(),
		Tools:             adkTools,
		SkillSource:       skillSource,
		WorkspaceAPITools: defaultWSAPITools,
		EnableToolSearch:  len(defaultWSAPITools) > 0,
		ApprovalGate:      engine.ApprovalGate(),
	})
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("build ADK root agent: %w", err)
	}

	appLoader, err := adkruntime.NewAppLoader(adkruntime.DefaultAppName, rootADKAgent)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("init ADK AppLoader: %w", err)
	}

	adkRestServer, err := adkrest.NewServer(adkrest.ServerConfig{
		SessionService:  pgSessionSvc,
		MemoryService:   pgMemorySvc,
		AgentLoader:     appLoader,
		ArtifactService: pgArtifactSvc,
		PluginConfig:    adkPluginCfg,
		AllowedOrigins:  []string{"*"}, // Strictly gated behind Vera AuthenticateDesk middleware.
		DebugAPIConfig: adkrest.DebugAPIConfig{
			IncludeDebugAPI: cfg.AppEnv != "production",
		},
	})
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("init ADK REST server: %w", err)
	}

	// Single global OTel TracerProvider & LoggerProvider shared by Vera, Langfuse, and ADK REST.
	tp, err = telemetry.Init(
		ctx,
		telemetry.Options{
			ServiceName:       cfg.OTelServiceName,
			OTLPEndpoint:      cfg.OTelEndpoint,
			OTLPHeaders:       cfg.OTelHeaders,
			LangfuseBaseURL:   cfg.LangfuseBaseURL,
			LangfusePublicKey: cfg.LangfusePublicKey,
			LangfuseSecretKey: cfg.LangfuseSecretKey,
		},
		telemetry.WithSpanProcessor(adkRestServer.SpanProcessor()),
		telemetry.WithLogProcessor(adkRestServer.LogProcessor()),
	)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("init telemetry: %w", err)
	}

	adkMux := mux.NewRouter()
	adkMux.HandleFunc("/apps/{app_name}/app-info", appinfo.Handler(appLoader)).Methods(http.MethodGet)
	adkMux.PathPrefix("/").Handler(adkRestServer)

	// Build A2A discovery card and JSON-RPC handler.
	agentCardHandler, a2aHandler, err := buildA2AHandlers(cfg, rootADKAgent, pgSessionSvc, pgArtifactSvc, pgMemorySvc, adkPluginCfg)
	if err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("init A2A handlers: %w", err)
	}

	// Initialize channel adapter registry, inbound deduplicator, durable outbox worker, and IM employee dispatcher.
	channelReg := channel.NewRegistry(nil)
	dedupStore := channel.NewDedupStore(queries)
	outboxSvc := channel.NewOutboxService(queries, channelReg, channel.NewQueriesChannelResolver(queries))
	imDispatcher := opspro.NewIMDispatcher(queries, channelReg, authSvc, cfg.VisitorAppURL)
	opsProSvc.SetIMDispatcher(imDispatcher.Dispatch)

	evalStudioSvc := evalstudio.NewService(queries, convSvc, engine, tp)
	if err := evalStudioSvc.SeedDefaultDataset(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("seed default eval dataset: %w", err)
	}
	if gID := authSvc.GlobalWorkspaceID(); gID != uuid.Nil {
		_ = evalStudioSvc.SeedEnglishDefaultDataset(ctx, gID)
	}

	automationSvc := automation.NewService(pool, queries, commerceProv, evalStudioSvc, broker)
	automationSvc.SetTicketService(ticketSvc)
	if err := automationSvc.SeedDefaultRules(ctx, authSvc.DefaultWorkspaceID()); err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("seed default automation rules: %w", err)
	}
	if gID := authSvc.GlobalWorkspaceID(); gID != uuid.Nil {
		_ = automationSvc.SeedDefaultRules(ctx, gID)
	}

	automationSvc.SetTickHook(func(tCtx context.Context) {
		opsProSvc.WakeDueSnoozedConversations(tCtx)
	})
	automationSvc.Start(ctx)
	handoffSvc.SetLifecycleHooks(
		func(hCtx context.Context, wsID, convID uuid.UUID, hint string) {
			opsProSvc.AutoAssignSkillGroup(hCtx, wsID, convID, hint)
			assignments, _ := opsProSvc.DrainWaitingQueue(hCtx, wsID, false)
			assigned := false
			for _, a := range assignments {
				if a.ConversationID == convID.String() {
					assigned = true
					break
				}
			}
			if !assigned {
				go func() {
					dCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					opsProSvc.DispatchHandoffFallback(dCtx, wsID, convID, hint)
				}()
			}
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
	authHandler.SetSSOSecret(cfg.DeskSSOSecret)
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
		knowledgeSvc, fallbackSvc, convSvc, cfg.VisitorAppURL,
	)
	phase4Handler.ConfigureChannels(channelReg, dedupStore, outboxSvc)
	imBridge := &imTurnBridge{
		queries:     queries,
		convSvc:     convSvc,
		engine:      engine,
		handoffSvc:  handoffSvc,
		attachSvc:   attachSvc,
		opsProSvc:   opsProSvc,
		settingsSvc: settingsSvc,
		memorySvc:   memorySvc,
		broker:      broker,
		runRegistry: runRegistry,
	}
	imManager := channel.NewIMManager(queries, channelReg, dedupStore, outboxSvc, rdb, imBridge, logger)
	phase4Handler.ConfigureIMManager(imManager)
	if imErr := imManager.Start(context.Background()); imErr != nil {
		logger.Warn("im websocket manager start failed", "error", imErr)
	}
	phase4Handler.SetOperatorOnlineHook(func(wsID uuid.UUID) {
		drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = opsProSvc.DrainWaitingQueue(drainCtx, wsID, false)
	})
	opsProHandler := handlers.NewOpsProHandler(opsProSvc)
	v2DeskHandler := handlers.NewV2DeskHandler(cfg, resilientRouter, outboxSvc)
	embedChannelSvc := embedchannel.NewService(
		queries,
		embedchannel.NewSessionStore(rdb),
		embedchannel.NewRateLimiter(rdb),
		embedchannel.NewWebhookDispatcher(nil),
		cfg.AppEnv,
	)
	embedChannelHandler := handlers.NewEmbedChannelHandler(
		embedChannelSvc, queries, convSvc, engine, handoffSvc, opsProSvc, settingsSvc, memorySvc, broker, runRegistry,
	)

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
		V2Desk:                     v2DeskHandler,
		EmbedChannels:              embedChannelHandler,
		ADKHandler:                 adkMux,
		A2AHandler:                 a2aHandler,
		AgentCardHandler:           agentCardHandler,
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

	outboxCtx, stopOutbox := context.WithCancel(context.Background())
	outboxSvc.StartWorker(outboxCtx, 2*time.Second)

	memCtx, stopMemoryWorker := context.WithCancel(context.Background())
	memorySvc.StartWorker(memCtx, 5*time.Second)

	approvalSvc.StartSweeper(context.Background(), time.Minute)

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
		ResilientRouter:     resilientRouter,
		FenceService:        fenceSvc,
		ADKSessionService:   pgSessionSvc,
		ADKArtifactService:  pgArtifactSvc,
		ADKMemoryService:    pgMemorySvc,
		ADKAppLoader:        appLoader,
		ADKPluginConfig:     adkPluginCfg,
		ChannelRegistry:     channelReg,
		DedupStore:          dedupStore,
		OutboxService:       outboxSvc,
		IMManager:           imManager,
		stopSandboxReaper:   stopReaper,
		stopOutboxWorker:    stopOutbox,
		stopMemoryWorker:    stopMemoryWorker,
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

func registerRuntimeSecrets(cfg config.Config) {
	redact.SetSecrets(
		cfg.LLMAPIKey,
		cfg.LLMEmbedAPIKey,
		cfg.LLMRerankAPIKey,
		cfg.LangfusePublicKey,
		cfg.LangfuseSecretKey,
		cfg.JWTSecret,
		cfg.VisitorTokenSecret,
		cfg.DeskSSOSecret,
		cfg.CommerceHMACSecret,
		cfg.DBPassword,
		cfg.RedisPassword,
		cfg.DatabaseURL(),
		cfg.OTelHeaders,
	)
}

func buildA2AHandlers(
	cfg config.Config,
	rootAgent agent.Agent,
	sessSvc *adkruntime.PGSessionService,
	artSvc *adkruntime.PGArtifactService,
	memSvc *adkruntime.PGMemoryService,
	pluginCfg runner.PluginConfig,
) (http.Handler, http.Handler, error) {
	baseURL := resolveA2ABaseURL(cfg.AppAddr)
	invokeURL, err := url.JoinPath(baseURL, "/api/v1/a2a/invoke")
	if err != nil {
		return nil, nil, err
	}

	agentCard := &a2acore.AgentCard{
		Name:               rootAgent.Name(),
		Description:        rootAgent.Description(),
		DefaultInputModes:  []string{"text/plain"},
		DefaultOutputModes: []string{"text/plain"},
		SupportedInterfaces: []*a2acore.AgentInterface{
			{
				URL:             invokeURL,
				ProtocolBinding: a2acore.TransportProtocolJSONRPC,
				ProtocolVersion: a2acore.Version,
			},
		},
		Version: "2.0.0",
		Skills:  adka2a.BuildAgentSkills(rootAgent),
		Capabilities: a2acore.AgentCapabilities{
			Streaming: true,
			Extensions: []a2acore.AgentExtension{{
				URI:         adka2a.ADKExtensionURI,
				Description: "Content is spread across task artifacts and the status message, which carries long-running function calls.",
			}},
		},
	}

	cardHandler := a2asrv.NewStaticAgentCardHandler(agentCard)

	executor := adka2a.NewExecutor(adka2a.ExecutorConfig{
		RunnerConfig: runner.Config{
			AppName:         adkruntime.DefaultAppName,
			Agent:           rootAgent,
			SessionService:  sessSvc,
			ArtifactService: artSvc,
			MemoryService:   memSvc,
			PluginConfig:    pluginCfg,
		},
	})
	reqHandler := a2asrv.NewHandler(executor)

	a2aMux := http.NewServeMux()
	a2aMux.Handle("/invoke", a2asrv.NewJSONRPCHandler(reqHandler))
	return cardHandler, a2aMux, nil
}

func resolveA2ABaseURL(appAddr string) string {
	addr := strings.TrimSpace(appAddr)
	if addr == "" {
		return "http://localhost:8088"
	}
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/")
	}
	if strings.HasPrefix(addr, ":") {
		return "http://localhost" + addr
	}
	return "http://" + addr
}

// Close releases all infrastructure connections and background workers gracefully.
func (a *App) Close(ctx context.Context) error {
	var firstErr error
	if a.IMManager != nil {
		a.IMManager.Stop()
	}
	if a.stopOutboxWorker != nil {
		a.stopOutboxWorker()
	}
	if a.OutboxService != nil {
		a.OutboxService.Wait()
	}
	if a.stopMemoryWorker != nil {
		a.stopMemoryWorker()
	}
	if a.MemoryService != nil {
		a.MemoryService.StopWorker()
	}
	if a.stopSandboxReaper != nil {
		a.stopSandboxReaper()
	}
	if a.AutomationService != nil {
		a.AutomationService.Stop()
	}
	if a.ApprovalService != nil {
		a.ApprovalService.StopSweeper()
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

type pgCompactionStore struct {
	q *sqlc.Queries
}

func (s *pgCompactionStore) GetCompactionCheckpoint(ctx context.Context, workspaceID, convID uuid.UUID) (*assistant.CompactionCheckpoint, error) {
	row, err := s.q.GetCompactionCheckpoint(ctx, sqlc.GetCompactionCheckpointParams{
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &assistant.CompactionCheckpoint{
		ConversationID:      uuid.UUID(row.ConversationID.Bytes),
		WorkspaceID:         uuid.UUID(row.WorkspaceID.Bytes),
		CoveredUntil:        row.CoveredUntil.Time,
		CoveredMessageCount: int(row.CoveredMessageCount),
		Summary:             row.Summary,
		Degraded:            row.Degraded,
	}, nil
}

func (s *pgCompactionStore) UpsertCompactionCheckpoint(ctx context.Context, cp assistant.CompactionCheckpoint) error {
	_, err := s.q.UpsertCompactionCheckpoint(ctx, sqlc.UpsertCompactionCheckpointParams{
		ConversationID:      pgtype.UUID{Bytes: cp.ConversationID, Valid: true},
		WorkspaceID:         pgtype.UUID{Bytes: cp.WorkspaceID, Valid: true},
		CoveredUntil:        pgtype.Timestamptz{Time: cp.CoveredUntil.UTC(), Valid: true},
		CoveredMessageCount: int32(cp.CoveredMessageCount),
		Summary:             cp.Summary,
		Degraded:            cp.Degraded,
	})
	return err
}

func (s *pgCompactionStore) DeleteCompactionCheckpoint(ctx context.Context, workspaceID, convID uuid.UUID) error {
	return s.q.DeleteCompactionCheckpoint(ctx, sqlc.DeleteCompactionCheckpointParams{
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
}
