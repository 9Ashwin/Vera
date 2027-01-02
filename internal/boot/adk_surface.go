package boot

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/netguard"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/9Ashwin/vera/internal/settings"
	rootskills "github.com/9Ashwin/vera/skills"
	a2acore "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/exp/appinfo"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/server/adka2a/v2"
	"google.golang.org/adk/v2/server/adkrest"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

type adkSurfaceBundle struct {
	appLoader        *adkruntime.AppLoader
	pluginConfig     runner.PluginConfig
	restServer       *adkrest.Server
	restHandler      http.Handler
	agentCardHandler http.Handler
	a2aHandler       http.Handler
}

func buildADKSurface(
	ctx context.Context,
	cfg config.Config,
	engine *assistant.Engine,
	resilientRouter *adkruntime.ResilientRouter,
	workspaceSkillProvider skill.Source,
	opsProSvc *opspro.Service,
	defaultWSID uuid.UUID,
	pgSessionSvc *adkruntime.PGSessionService,
	pgArtifactSvc *adkruntime.PGArtifactService,
	pgMemorySvc *adkruntime.PGMemoryService,
) (*adkSurfaceBundle, error) {
	guardrailPlugin, err := adkruntime.NewGuardrailPlugin(adkruntime.GuardrailConfig{
		Name:                   "vera_guardrail",
		FastModel:              resilientRouter.FastModel(),
		MaxToolOutputChars:     4000,
		Redact:                 redact.Redact,
		EnableToolSpotlighting: true,
		MaxNumericParamCaps:    map[string]float64{"amount": 500, "refund_amount": 500},
	})
	if err != nil {
		return nil, fmt.Errorf("init ADK guardrail plugin: %w", err)
	}
	adkPluginCfg := runner.PluginConfig{
		Plugins: []*plugin.Plugin{guardrailPlugin},
	}

	adkTools := make([]tool.Tool, 0, len(engine.BaseTools()))
	for _, t := range engine.BaseTools() {
		adapted, aErr := assistant.ToADKTool(t)
		if aErr != nil {
			return nil, fmt.Errorf("adapt tool %q for ADK surface: %w", t.Name(), aErr)
		}
		adkTools = append(adkTools, adapted)
	}
	defaultWSAPITools, _ := opsProSvc.BuildWorkspaceADKTools(ctx, defaultWSID)

	rootADKAgent, err := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Name:              adkruntime.SupportAgentName,
		Description:       "Vera e-commerce customer support agent powered by ADK-Go v2",
		Model:             resilientRouter,
		SystemPrompt:      assistant.DefaultSystemPrompt(),
		Tools:             adkTools,
		SkillSource:       workspaceSkillProvider,
		WorkspaceAPITools: defaultWSAPITools,
		EnableMemoryTool:  true,
		EnableToolSearch:  len(defaultWSAPITools) > 0,
		ApprovalGate:      engine.ApprovalGate(),
	})
	if err != nil {
		return nil, fmt.Errorf("build ADK root agent: %w", err)
	}

	appLoader, err := adkruntime.NewAppLoader(adkruntime.DefaultAppName, rootADKAgent)
	if err != nil {
		return nil, fmt.Errorf("init ADK AppLoader: %w", err)
	}

	scopedSessionSvc := adkruntime.NewTenantScopedSessionService(pgSessionSvc)
	scopedArtifactSvc := adkruntime.NewTenantScopedArtifactService(pgArtifactSvc)
	scopedMemorySvc := adkruntime.NewTenantScopedMemoryService(pgMemorySvc)

	adkRestServer, err := adkrest.NewServer(adkrest.ServerConfig{
		SessionService:  scopedSessionSvc,
		MemoryService:   scopedMemorySvc,
		AgentLoader:     appLoader,
		ArtifactService: scopedArtifactSvc,
		PluginConfig:    adkPluginCfg,
		AllowedOrigins:  []string{"*"}, // Strictly gated behind Vera AuthenticateDesk + Admin/Tenant middleware.
		DebugAPIConfig: adkrest.DebugAPIConfig{
			IncludeDebugAPI: cfg.AppEnv != "production",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("init ADK REST server: %w", err)
	}

	adkMux := mux.NewRouter()
	adkMux.HandleFunc("/apps/{app_name}/app-info", appinfo.Handler(appLoader)).Methods(http.MethodGet)
	adkMux.PathPrefix("/").Handler(adkRestServer)

	agentCardHandler, a2aHandler, err := buildA2AHandlers(cfg, rootADKAgent, scopedSessionSvc, scopedArtifactSvc, scopedMemorySvc, adkPluginCfg)
	if err != nil {
		return nil, fmt.Errorf("init A2A handlers: %w", err)
	}

	return &adkSurfaceBundle{
		appLoader:        appLoader,
		pluginConfig:     adkPluginCfg,
		restServer:       adkRestServer,
		restHandler:      requireTenantAdminMiddleware(adkMux),
		agentCardHandler: agentCardHandler,
		a2aHandler:       requireTenantAdminMiddleware(a2aHandler),
	}, nil
}

func requireTenantAdminMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := auth.PrincipalFromContext(r.Context())
		if !ok {
			apperror.WriteHTTP(w, apperror.Unauthorized("unauthorized", "authentication required"))
			return
		}
		if principal.Role != auth.RoleOwner && principal.Role != auth.RoleAdmin {
			apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "owner or admin role required for ADK/A2A surface"))
			return
		}
		ctx := adkruntime.WithTenantWorkspace(r.Context(), principal.WorkspaceID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func buildWorkspaceSkillSourceFactory(
	defaultWSID uuid.UUID,
	opsProSvc *opspro.Service,
) func(workspaceID uuid.UUID) skill.Source {
	provider := adkruntime.WorkspaceSkillProviderFunc(func(sCtx context.Context, rawWSID string) ([]adkruntime.SkillRecord, error) {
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
	return func(wsID uuid.UUID) skill.Source {
		return adkruntime.NewMergedSkillSource(adkruntime.MergedSkillSourceConfig{
			EmbeddedFS:  rootskills.FS,
			WorkspaceID: wsID.String(),
			Provider:    provider,
		})
	}
}

func buildMCPToolsetsProvider(cfg config.Config, settingsSvc *settings.Service) assistant.MCPToolsetsProvider {
	policy := netguard.BlockMetadata(!strings.EqualFold(cfg.AppEnv, "production"))
	return func(ctx context.Context, workspaceID uuid.UUID) ([]tool.Toolset, func(), error) {
		dto, err := settingsSvc.Get(ctx, workspaceID)
		if err != nil {
			return nil, nil, err
		}
		if len(dto.MCPServers) == 0 {
			return nil, nil, nil
		}
		specs := make([]adkruntime.MCPServerSpec, 0, len(dto.MCPServers))
		for _, s := range dto.MCPServers {
			specs = append(specs, adkruntime.MCPServerSpec{
				ID:          s.ID,
				Name:        s.Name,
				Endpoint:    s.Endpoint,
				Description: s.Description,
				Enabled:     s.Enabled,
				AuthHeader:  s.AuthHeader,
			})
		}
		toolsets, cleanup := adkruntime.BuildMCPToolsets(ctx, specs, adkruntime.MCPToolsetBuilderConfig{
			Policy: policy,
		})
		return toolsets, cleanup, nil
	}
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
	sessSvc *adkruntime.TenantScopedSessionService,
	artSvc *adkruntime.TenantScopedArtifactService,
	memSvc *adkruntime.TenantScopedMemoryService,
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
