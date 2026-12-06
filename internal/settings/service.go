package settings

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/netguard"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// MCPServerConfig represents an administrator-configured external tool/MCP endpoint.
type MCPServerConfig struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Endpoint    string `json:"endpoint"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	AuthHeader  string `json:"auth_header,omitempty"`
}

// SensitiveWordRule defines a configurable content-control keyword and disposition.
type SensitiveWordRule struct {
	Word   string `json:"word"`
	Action string `json:"action"` // block | mask | review
}

// WorkspaceSettingsDTO is the clean product-facing settings payload (redacting raw API keys).
type WorkspaceSettingsDTO struct {
	WorkspaceID               string                        `json:"workspace_id"`
	BrandName                 string                        `json:"brand_name"`
	PrimaryColor              string                        `json:"primary_color"`
	WelcomeMessage            string                        `json:"welcome_message"`
	QuickPrompts              []string                      `json:"quick_prompts"`
	RefundAutoLimitCNY        int32                         `json:"refund_auto_limit_cny"`
	SystemPrompt              string                        `json:"system_prompt"`
	PrimaryModel              string                        `json:"primary_model"`
	VisionModel               string                        `json:"vision_model"`
	EmbeddingModel            string                        `json:"embedding_model"`
	LLMBaseURL                string                        `json:"llm_base_url"`
	HasAPIKey                 bool                          `json:"has_api_key"`
	WidgetEnabled             bool                          `json:"widget_enabled"`
	WidgetPosition            string                        `json:"widget_position"`
	BotAvatarURL              string                        `json:"bot_avatar_url"`
	MCPServers                []MCPServerConfig             `json:"mcp_servers"`
	WorkingHoursEnabled       bool                          `json:"working_hours_enabled"`
	WorkingTimezone           string                        `json:"working_timezone"`
	WorkingHours              map[string]WorkingDaySchedule `json:"working_hours"`
	OffHoursMessage           string                        `json:"off_hours_message"`
	AutoAssignEnabled         bool                          `json:"auto_assign_enabled"`
	MemoryMode                string                        `json:"memory_mode"`
	MemoryExtractDelaySeconds int32                         `json:"memory_extract_delay_seconds"`
	MemoryVectorRecall        bool                          `json:"memory_vector_recall"`
	MemoryInstructions        string                        `json:"memory_instructions"`
	PIIMaskingEnabled         bool                          `json:"pii_masking_enabled"`
	SensitiveWords            []SensitiveWordRule           `json:"sensitive_words"`
	ApprovalTimeoutMinutes    int                           `json:"approval_timeout_minutes"`
	SemanticCacheEnabled      bool                          `json:"semantic_cache_enabled"`
	DailyTokenQuota           int64                         `json:"daily_token_quota"`
	VisitorDailyTurnQuota     int                           `json:"visitor_daily_turn_quota"`
	KBGeneration              int                           `json:"kb_generation"`
	UpdatedAt                 time.Time                     `json:"updated_at"`
}

// UpdateInput carries settings fields editable from the Desk Settings Center.
type UpdateInput struct {
	BrandName                 string                        `json:"brand_name"`
	PrimaryColor              string                        `json:"primary_color"`
	WelcomeMessage            string                        `json:"welcome_message"`
	QuickPrompts              []string                      `json:"quick_prompts"`
	RefundAutoLimitCNY        int32                         `json:"refund_auto_limit_cny"`
	SystemPrompt              string                        `json:"system_prompt"`
	PrimaryModel              string                        `json:"primary_model"`
	VisionModel               string                        `json:"vision_model"`
	EmbeddingModel            string                        `json:"embedding_model"`
	LLMBaseURL                string                        `json:"llm_base_url"`
	LLMAPIKey                 string                        `json:"llm_api_key"`
	WidgetEnabled             bool                          `json:"widget_enabled"`
	WidgetPosition            string                        `json:"widget_position"`
	BotAvatarURL              string                        `json:"bot_avatar_url"`
	MCPServers                []MCPServerConfig             `json:"mcp_servers"`
	WorkingHoursEnabled       bool                          `json:"working_hours_enabled"`
	WorkingTimezone           string                        `json:"working_timezone"`
	WorkingHours              map[string]WorkingDaySchedule `json:"working_hours"`
	OffHoursMessage           string                        `json:"off_hours_message"`
	AutoAssignEnabled         bool                          `json:"auto_assign_enabled"`
	MemoryMode                string                        `json:"memory_mode"`
	MemoryExtractDelaySeconds *int32                        `json:"memory_extract_delay_seconds,omitempty"`
	MemoryVectorRecall        *bool                         `json:"memory_vector_recall,omitempty"`
	MemoryInstructions        *string                       `json:"memory_instructions,omitempty"`
	PIIMaskingEnabled         *bool                         `json:"pii_masking_enabled,omitempty"`
	SensitiveWords            *[]SensitiveWordRule          `json:"sensitive_words,omitempty"`
	ApprovalTimeoutMinutes    *int                          `json:"approval_timeout_minutes,omitempty"`
	SemanticCacheEnabled      *bool                         `json:"semantic_cache_enabled,omitempty"`
	DailyTokenQuota           *int64                        `json:"daily_token_quota,omitempty"`
	VisitorDailyTurnQuota     *int                          `json:"visitor_daily_turn_quota,omitempty"`
}

// Service manages workspace settings, embed widget config, external tool connections, and multi-channel adapters.
type Service struct {
	queries        *sqlc.Queries
	authSvc        *auth.Service
	cfg            config.Config
	outboundPolicy netguard.Policy
	httpClient     *http.Client
}

func NewService(queries *sqlc.Queries, authSvc *auth.Service, cfg config.Config) *Service {
	policy := netguard.BlockMetadata(!strings.EqualFold(cfg.AppEnv, "production"))
	return &Service{
		queries:        queries,
		authSvc:        authSvc,
		cfg:            cfg,
		outboundPolicy: policy,
		httpClient:     netguard.NewHTTPClient(policy, 10*time.Second),
	}
}

// EnsureDefaults idempotently creates default settings and default channels for workspaceID.
func (s *Service) EnsureDefaults(ctx context.Context, workspaceID uuid.UUID, brandName string) error {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	if _, err := s.queries.GetWorkspaceSettings(ctx, wsPG); err != nil {
		prompts, _ := json.Marshal([]string{
			"退货运费险怎么赔付？",
			"商品破损怎么理赔？",
			"七天无理由退货条件是什么？",
			"如何补开电子发票？",
		})
		defaultWH, _ := json.Marshal(DefaultWorkingHours())
		_, err = s.queries.UpsertWorkspaceSettings(ctx, sqlc.UpsertWorkspaceSettingsParams{
			WorkspaceID:               wsPG,
			BrandName:                 cmp.Or(brandName, "Vera 智能客服"),
			PrimaryColor:              "#4355E8",
			WelcomeMessage:            "您好！有什么可以帮您？支持查订单、问政策或发送商品照片办理售后。",
			QuickPrompts:              prompts,
			RefundAutoLimitCny:        500,
			SystemPrompt:              "",
			PrimaryModel:              s.cfg.LLMPrimaryModel,
			VisionModel:               s.cfg.LLMVisionModel,
			EmbeddingModel:            s.cfg.LLMEmbedModel,
			LlmBaseUrl:                s.cfg.LLMBaseURL,
			LlmApiKey:                 "",
			WidgetEnabled:             true,
			WidgetPosition:            "bottom-right",
			McpServers:                json.RawMessage("[]"),
			BotAvatarUrl:              "preset:bot-indigo",
			WorkingHoursEnabled:       false,
			WorkingTimezone:           "Asia/Shanghai",
			WorkingHours:              defaultWH,
			OffHoursMessage:           defaultOffHoursMessageZH,
			AutoAssignEnabled:         false,
			MemoryMode:                "auto",
			MemoryExtractDelaySeconds: 60,
			MemoryVectorRecall:        true,
			MemoryInstructions:        "",
			PiiMaskingEnabled:         true,
			SensitiveWords:            json.RawMessage("[]"),
			ApprovalTimeoutMinutes:    60,
			SemanticCacheEnabled:      false,
			DailyTokenQuota:           0,
			VisitorDailyTurnQuota:     0,
		})
		if err != nil {
			return fmt.Errorf("seed workspace settings: %w", err)
		}
	}

	channels, _ := s.queries.ListChannelsByWorkspace(ctx, wsPG)
	if len(channels) == 0 {
		_, _ = s.queries.CreateChannel(ctx, sqlc.CreateChannelParams{
			WorkspaceID:   wsPG,
			Kind:          "web_widget",
			Name:          "官网悬浮客服挂件",
			Status:        "active",
			Config:        json.RawMessage(`{"position":"bottom-right"}`),
			WebhookSecret: "ch_" + uuid.NewString()[:12],
		})
	}
	return nil
}

// EnsureEnglishGlobalDefaults idempotently seeds English branding, prompts, and system prompt for the Global Store.
func (s *Service) EnsureEnglishGlobalDefaults(ctx context.Context, workspaceID uuid.UUID) error {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	if _, err := s.queries.GetWorkspaceSettings(ctx, wsPG); err != nil {
		prompts, _ := json.Marshal([]string{
			"How does return shipping protection work?",
			"My parcel arrived damaged — how do I claim?",
			"What is the 7-day return & refund policy?",
			"How do I request an electronic VAT invoice?",
		})
		defaultWH, _ := json.Marshal(DefaultWorkingHours())
		_, err = s.queries.UpsertWorkspaceSettings(ctx, sqlc.UpsertWorkspaceSettingsParams{
			WorkspaceID:               wsPG,
			BrandName:                 "Vera Global Support",
			PrimaryColor:              "#18181B",
			WelcomeMessage:            "Hi! I'm Vera, your AI support concierge. Ask me to track orders, handle returns & claims, or connect you to a human specialist anytime.",
			QuickPrompts:              prompts,
			RefundAutoLimitCny:        500,
			SystemPrompt:              "You are Vera, a calm, accurate, policy-grounded English e-commerce customer support concierge for Vera Global Store. Always reply in clear, concise, natural English. Ground policy answers in retrieved knowledge documents and never fabricate order details or unauthorized refunds.",
			PrimaryModel:              s.cfg.LLMPrimaryModel,
			VisionModel:               s.cfg.LLMVisionModel,
			EmbeddingModel:            s.cfg.LLMEmbedModel,
			LlmBaseUrl:                s.cfg.LLMBaseURL,
			LlmApiKey:                 "",
			WidgetEnabled:             true,
			WidgetPosition:            "bottom-right",
			McpServers:                json.RawMessage("[]"),
			BotAvatarUrl:              "preset:bot-obsidian",
			WorkingHoursEnabled:       false,
			WorkingTimezone:           "UTC",
			WorkingHours:              defaultWH,
			OffHoursMessage:           defaultOffHoursMessageEN,
			AutoAssignEnabled:         false,
			MemoryMode:                "auto",
			MemoryExtractDelaySeconds: 60,
			MemoryVectorRecall:        true,
			MemoryInstructions:        "",
			PiiMaskingEnabled:         true,
			SensitiveWords:            json.RawMessage("[]"),
			ApprovalTimeoutMinutes:    60,
			SemanticCacheEnabled:      false,
			DailyTokenQuota:           0,
			VisitorDailyTurnQuota:     0,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// GetRaw returns the raw database row (including secret API key for backend runtime calls).
func (s *Service) GetRaw(ctx context.Context, workspaceID uuid.UUID) (sqlc.WorkspaceSetting, error) {
	row, err := s.queries.GetWorkspaceSettings(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		_ = s.EnsureDefaults(ctx, workspaceID, "")
		return s.queries.GetWorkspaceSettings(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	}
	return row, nil
}

// Get returns the safe DTO for workspaceID.
func (s *Service) Get(ctx context.Context, workspaceID uuid.UUID) (WorkspaceSettingsDTO, error) {
	row, err := s.GetRaw(ctx, workspaceID)
	if err != nil {
		return WorkspaceSettingsDTO{}, apperror.Internal("load workspace settings", err)
	}
	return s.toDTO(row), nil
}

// GetByWorkspaceSlug returns public widget configuration for an external site embedding /widget.js.
func (s *Service) GetByWorkspaceSlug(ctx context.Context, slug string) (WorkspaceSettingsDTO, string, error) {
	slug = cmp.Or(strings.TrimSpace(slug), "default")
	ws, err := s.queries.GetWorkspaceBySlug(ctx, slug)
	if err != nil {
		// Fall back to default workspace so demo embeds always work cleanly.
		wsID := s.authSvc.DefaultWorkspaceID()
		dto, gErr := s.Get(ctx, wsID)
		return dto, "default", gErr
	}
	dto, err := s.Get(ctx, uuid.UUID(ws.ID.Bytes))
	return dto, ws.Slug, err
}

// Update saves workspace settings and records an audit entry.
func (s *Service) Update(ctx context.Context, actor auth.Principal, in UpdateInput) (WorkspaceSettingsDTO, error) {
	if in.RefundAutoLimitCNY <= 0 {
		in.RefundAutoLimitCNY = 500
	}
	if in.WidgetPosition != "bottom-left" {
		in.WidgetPosition = "bottom-right"
	}
	prompts := in.QuickPrompts
	if prompts == nil {
		prompts = []string{}
	}
	promptsJSON, _ := json.Marshal(prompts)

	servers := in.MCPServers
	if servers == nil {
		servers = []MCPServerConfig{}
	}
	for i := range servers {
		if strings.TrimSpace(servers[i].ID) == "" {
			servers[i].ID = "ext-" + uuid.NewString()[:8]
		}
	}
	mcpJSON, _ := json.Marshal(servers)
	workingHoursJSON, _ := json.Marshal(NormalizeWorkingHours(in.WorkingHours))

	existing, existErr := s.queries.GetWorkspaceSettings(ctx, pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true})
	memMode := normalizeMemoryMode(in.MemoryMode)
	if strings.TrimSpace(in.MemoryMode) == "" {
		if existErr == nil {
			memMode = normalizeMemoryMode(existing.MemoryMode)
		} else {
			memMode = "auto"
		}
	}
	memDelay := int32(60)
	if in.MemoryExtractDelaySeconds != nil {
		memDelay = min(max(*in.MemoryExtractDelaySeconds, 0), 3600)
	} else if existErr == nil {
		memDelay = min(max(existing.MemoryExtractDelaySeconds, 0), 3600)
	}
	memVectorRecall := true
	if in.MemoryVectorRecall != nil {
		memVectorRecall = *in.MemoryVectorRecall
	} else if existErr == nil {
		memVectorRecall = existing.MemoryVectorRecall
	}
	memInstructions := ""
	if in.MemoryInstructions != nil {
		memInstructions = truncateSettingRunes(strings.TrimSpace(*in.MemoryInstructions), 1000)
	} else if existErr == nil {
		memInstructions = truncateSettingRunes(strings.TrimSpace(existing.MemoryInstructions), 1000)
	}

	piiMasking := true
	if existErr == nil {
		piiMasking = existing.PiiMaskingEnabled
	}
	if in.PIIMaskingEnabled != nil {
		piiMasking = *in.PIIMaskingEnabled
	}

	sensitiveWordsJSON := json.RawMessage("[]")
	if existErr == nil && len(existing.SensitiveWords) > 0 {
		sensitiveWordsJSON = existing.SensitiveWords
	}
	if in.SensitiveWords != nil {
		cleaned := make([]SensitiveWordRule, 0, len(*in.SensitiveWords))
		for _, r := range *in.SensitiveWords {
			w := strings.TrimSpace(r.Word)
			if w == "" {
				continue
			}
			act := strings.ToLower(strings.TrimSpace(r.Action))
			switch act {
			case "block", "mask", "review":
			default:
				return WorkspaceSettingsDTO{}, apperror.BadRequest("invalid_sensitive_word_action", "sensitive word action must be block, mask, or review")
			}
			cleaned = append(cleaned, SensitiveWordRule{Word: w, Action: act})
		}
		sensitiveWordsJSON, _ = json.Marshal(cleaned)
	}

	approvalTimeout := int32(60)
	if existErr == nil {
		approvalTimeout = existing.ApprovalTimeoutMinutes
	}
	if in.ApprovalTimeoutMinutes != nil {
		if *in.ApprovalTimeoutMinutes != 0 && (*in.ApprovalTimeoutMinutes < 5 || *in.ApprovalTimeoutMinutes > 10080) {
			return WorkspaceSettingsDTO{}, apperror.BadRequest("invalid_approval_timeout", "approval_timeout_minutes must be 0 or between 5 and 10080")
		}
		approvalTimeout = int32(*in.ApprovalTimeoutMinutes)
	}

	semanticCache := false
	if existErr == nil {
		semanticCache = existing.SemanticCacheEnabled
	}
	if in.SemanticCacheEnabled != nil {
		semanticCache = *in.SemanticCacheEnabled
	}

	dailyTokenQuota := int64(0)
	if existErr == nil {
		dailyTokenQuota = existing.DailyTokenQuota
	}
	if in.DailyTokenQuota != nil {
		if *in.DailyTokenQuota < 0 {
			return WorkspaceSettingsDTO{}, apperror.BadRequest("invalid_daily_token_quota", "daily_token_quota must be >= 0")
		}
		dailyTokenQuota = *in.DailyTokenQuota
	}

	visitorDailyTurnQuota := int32(0)
	if existErr == nil {
		visitorDailyTurnQuota = existing.VisitorDailyTurnQuota
	}
	if in.VisitorDailyTurnQuota != nil {
		if *in.VisitorDailyTurnQuota < 0 {
			return WorkspaceSettingsDTO{}, apperror.BadRequest("invalid_visitor_daily_turn_quota", "visitor_daily_turn_quota must be >= 0")
		}
		visitorDailyTurnQuota = int32(*in.VisitorDailyTurnQuota)
	}

	wsPG := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	row, err := s.queries.UpsertWorkspaceSettings(ctx, sqlc.UpsertWorkspaceSettingsParams{
		WorkspaceID:               wsPG,
		BrandName:                 cmp.Or(strings.TrimSpace(in.BrandName), "Vera 智能客服"),
		PrimaryColor:              cmp.Or(strings.TrimSpace(in.PrimaryColor), "#4355E8"),
		WelcomeMessage:            cmp.Or(strings.TrimSpace(in.WelcomeMessage), "您好！有什么可以帮您？"),
		QuickPrompts:              promptsJSON,
		RefundAutoLimitCny:        in.RefundAutoLimitCNY,
		SystemPrompt:              strings.TrimSpace(in.SystemPrompt),
		PrimaryModel:              strings.TrimSpace(in.PrimaryModel),
		VisionModel:               strings.TrimSpace(in.VisionModel),
		EmbeddingModel:            strings.TrimSpace(in.EmbeddingModel),
		LlmBaseUrl:                strings.TrimSpace(in.LLMBaseURL),
		LlmApiKey:                 strings.TrimSpace(in.LLMAPIKey),
		WidgetEnabled:             in.WidgetEnabled,
		WidgetPosition:            in.WidgetPosition,
		McpServers:                mcpJSON,
		BotAvatarUrl:              cmp.Or(strings.TrimSpace(in.BotAvatarURL), "preset:bot-indigo"),
		WorkingHoursEnabled:       in.WorkingHoursEnabled,
		WorkingTimezone:           cmp.Or(strings.TrimSpace(in.WorkingTimezone), "Asia/Shanghai"),
		WorkingHours:              workingHoursJSON,
		OffHoursMessage:           cmp.Or(strings.TrimSpace(in.OffHoursMessage), defaultOffHoursMessageZH),
		AutoAssignEnabled:         in.AutoAssignEnabled,
		MemoryMode:                memMode,
		MemoryExtractDelaySeconds: memDelay,
		MemoryVectorRecall:        memVectorRecall,
		MemoryInstructions:        memInstructions,
		PiiMaskingEnabled:         piiMasking,
		SensitiveWords:            sensitiveWordsJSON,
		ApprovalTimeoutMinutes:    approvalTimeout,
		SemanticCacheEnabled:      semanticCache,
		DailyTokenQuota:           dailyTokenQuota,
		VisitorDailyTurnQuota:     visitorDailyTurnQuota,
	})
	if err != nil {
		return WorkspaceSettingsDTO{}, apperror.Internal("update workspace settings", err)
	}
	if existErr == nil && strings.TrimSpace(in.SystemPrompt) != strings.TrimSpace(existing.SystemPrompt) {
		if newGen, bErr := s.queries.BumpWorkspaceKBGeneration(ctx, wsPG); bErr == nil {
			row.KbGeneration = newGen
		}
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "settings.update", "workspace_settings", actor.WorkspaceID.String(), map[string]any{
			"brand_name":            row.BrandName,
			"refund_auto_limit_cny": row.RefundAutoLimitCny,
			"primary_model":         row.PrimaryModel,
		})
	}
	return s.toDTO(row), nil
}

// TestModelConnection sends a tiny probe request to verify model endpoint reachability.
func (s *Service) TestModelConnection(ctx context.Context, workspaceID uuid.UUID, baseURL, apiKey, model string) (int64, string, error) {
	raw, _ := s.GetRaw(ctx, workspaceID)
	baseURL = cmp.Or(strings.TrimSpace(baseURL), raw.LlmBaseUrl, s.cfg.LLMBaseURL)
	apiKey = cmp.Or(strings.TrimSpace(apiKey), raw.LlmApiKey, s.cfg.LLMAPIKey)
	model = cmp.Or(strings.TrimSpace(model), raw.PrimaryModel, s.cfg.LLMPrimaryModel)

	targetURL := strings.TrimRight(baseURL, "/") + "/chat/completions"
	if _, vErr := netguard.ValidateURL(ctx, targetURL, s.outboundPolicy); vErr != nil {
		if errors.Is(vErr, netguard.ErrSSRFBlocked) {
			return 0, "", apperror.Forbidden("blocked_host", "不允许访问受限或元数据地址")
		}
		return 0, "", apperror.BadRequest("invalid_url", "接口地址格式无效")
	}

	start := time.Now()
	body, _ := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]string{{"role": "user", "content": "回复 OK"}},
		"max_tokens": 16,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, "", apperror.BadRequest("invalid_url", "接口地址格式无效")
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	applyModelProbeHeaders(req, baseURL)
	resp, err := s.httpClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return latency, "", fmt.Errorf("连接失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return latency, "", fmt.Errorf("模型服务返回状态码 %d", resp.StatusCode)
	}
	return latency, model, nil
}

// applyModelProbeHeaders attaches gateway-specific routing headers (e.g. OpenCode Go session routing)
// matching the ADK runtime client so probe calls succeed against strict upstream gateways.
func applyModelProbeHeaders(req *http.Request, baseURL string) {
	if strings.Contains(strings.ToLower(strings.TrimSpace(baseURL)), "opencode.ai") {
		req.Header.Set("User-Agent", "vera-go/2.0 (openai-go)")
		req.Header.Set("x-opencode-session", "vera-"+uuid.NewString()[:8])
	}
}

// TestExternalEndpoint probes an external tool server URL via HTTP GET/HEAD.
func (s *Service) TestExternalEndpoint(ctx context.Context, endpoint string) (int64, int, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return 0, 0, apperror.BadRequest("invalid_url", "服务地址不能为空")
	}
	if _, vErr := netguard.ValidateURL(ctx, endpoint, s.outboundPolicy); vErr != nil {
		if errors.Is(vErr, netguard.ErrSSRFBlocked) {
			return 0, 0, apperror.Forbidden("blocked_host", "不允许访问受限或元数据地址")
		}
		return 0, 0, apperror.BadRequest("invalid_url", "服务地址格式无效")
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, 0, apperror.BadRequest("invalid_url", "服务地址格式无效")
	}
	resp, err := s.httpClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return latency, 0, err
	}
	defer resp.Body.Close()
	return latency, resp.StatusCode, nil
}

// Channel CRUD

func (s *Service) ListChannels(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.Channel, error) {
	rows, err := s.queries.ListChannelsByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list channels", err)
	}
	return rows, nil
}

func (s *Service) CreateChannel(ctx context.Context, actor auth.Principal, kind, name string, cfg map[string]any) (sqlc.Channel, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return sqlc.Channel{}, apperror.BadRequest("invalid_input", "渠道名称不能为空")
	}
	switch kind {
	case "web_widget", "wecom", "wecom_kf", "feishu", "lark", "wechat_mp", "webhook":
	default:
		return sqlc.Channel{}, apperror.BadRequest("invalid_kind", "不支持的渠道类型")
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	cfgJSON, _ := json.Marshal(cfg)
	row, err := s.queries.CreateChannel(ctx, sqlc.CreateChannelParams{
		WorkspaceID:   pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
		Kind:          kind,
		Name:          name,
		Status:        "active",
		Config:        cfgJSON,
		WebhookSecret: "ch_" + uuid.NewString()[:16],
	})
	if err != nil {
		return sqlc.Channel{}, apperror.Internal("create channel", err)
	}
	return row, nil
}

func (s *Service) UpdateChannel(ctx context.Context, actor auth.Principal, id uuid.UUID, name, status string, cfg map[string]any) (sqlc.Channel, error) {
	if status != "paused" {
		status = "active"
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	cfgJSON, _ := json.Marshal(cfg)
	row, err := s.queries.UpdateChannel(ctx, sqlc.UpdateChannelParams{
		ID:          pgtype.UUID{Bytes: id, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
		Name:        cmp.Or(strings.TrimSpace(name), "未命名渠道"),
		Status:      status,
		Config:      cfgJSON,
	})
	if err != nil {
		return sqlc.Channel{}, apperror.NotFound("channel_not_found", "渠道不存在")
	}
	return row, nil
}

func (s *Service) DeleteChannel(ctx context.Context, actor auth.Principal, id uuid.UUID) error {
	n, err := s.queries.DeleteChannel(ctx, sqlc.DeleteChannelParams{
		ID:          pgtype.UUID{Bytes: id, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("delete channel", err)
	}
	if n == 0 {
		return apperror.NotFound("channel_not_found", "渠道不存在")
	}
	return nil
}

func (s *Service) GetChannel(ctx context.Context, id uuid.UUID) (sqlc.Channel, error) {
	row, err := s.queries.GetChannelByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		return sqlc.Channel{}, apperror.NotFound("channel_not_found", "渠道不存在")
	}
	return row, nil
}

func (s *Service) TouchChannelEvent(ctx context.Context, id uuid.UUID) {
	_ = s.queries.TouchChannelEvent(ctx, pgtype.UUID{Bytes: id, Valid: true})
}

// CheckWorkingHours loads workspace working-hours config and evaluates whether now is within live support hours.
func (s *Service) CheckWorkingHours(ctx context.Context, workspaceID uuid.UUID, now time.Time) (bool, string) {
	dto, err := s.Get(ctx, workspaceID)
	if err != nil {
		return true, ""
	}
	cfg := WorkingHoursConfig{
		Enabled:         dto.WorkingHoursEnabled,
		Timezone:        dto.WorkingTimezone,
		Schedule:        dto.WorkingHours,
		OffHoursMessage: dto.OffHoursMessage,
	}
	if IsWithinWorkingHours(cfg, now) {
		return true, ""
	}
	return false, cmp.Or(strings.TrimSpace(dto.OffHoursMessage), defaultOffHoursMessageZH)
}

func (s *Service) toDTO(row sqlc.WorkspaceSetting) WorkspaceSettingsDTO {
	var prompts []string
	_ = json.Unmarshal(row.QuickPrompts, &prompts)
	if prompts == nil {
		prompts = []string{}
	}
	var servers []MCPServerConfig
	_ = json.Unmarshal(row.McpServers, &servers)
	if servers == nil {
		servers = []MCPServerConfig{}
	}
	var sensitiveWords []SensitiveWordRule
	_ = json.Unmarshal(row.SensitiveWords, &sensitiveWords)
	if sensitiveWords == nil {
		sensitiveWords = []SensitiveWordRule{}
	}
	return WorkspaceSettingsDTO{
		WorkspaceID:               uuid.UUID(row.WorkspaceID.Bytes).String(),
		BrandName:                 row.BrandName,
		PrimaryColor:              row.PrimaryColor,
		WelcomeMessage:            row.WelcomeMessage,
		QuickPrompts:              prompts,
		RefundAutoLimitCNY:        row.RefundAutoLimitCny,
		SystemPrompt:              row.SystemPrompt,
		PrimaryModel:              cmp.Or(row.PrimaryModel, s.cfg.LLMPrimaryModel),
		VisionModel:               cmp.Or(row.VisionModel, s.cfg.LLMVisionModel),
		EmbeddingModel:            cmp.Or(row.EmbeddingModel, s.cfg.LLMEmbedModel),
		LLMBaseURL:                cmp.Or(row.LlmBaseUrl, s.cfg.LLMBaseURL),
		HasAPIKey:                 row.LlmApiKey != "" || s.cfg.LLMAPIKey != "",
		WidgetEnabled:             row.WidgetEnabled,
		WidgetPosition:            row.WidgetPosition,
		BotAvatarURL:              cmp.Or(row.BotAvatarUrl, "preset:bot-indigo"),
		MCPServers:                servers,
		WorkingHoursEnabled:       row.WorkingHoursEnabled,
		WorkingTimezone:           cmp.Or(row.WorkingTimezone, "Asia/Shanghai"),
		WorkingHours:              parseWorkingHoursJSON(row.WorkingHours),
		OffHoursMessage:           cmp.Or(row.OffHoursMessage, defaultOffHoursMessageZH),
		AutoAssignEnabled:         row.AutoAssignEnabled,
		MemoryMode:                normalizeMemoryMode(row.MemoryMode),
		MemoryExtractDelaySeconds: min(max(row.MemoryExtractDelaySeconds, 0), 3600),
		MemoryVectorRecall:        row.MemoryVectorRecall,
		MemoryInstructions:        row.MemoryInstructions,
		PIIMaskingEnabled:         row.PiiMaskingEnabled,
		SensitiveWords:            sensitiveWords,
		ApprovalTimeoutMinutes:    int(row.ApprovalTimeoutMinutes),
		SemanticCacheEnabled:      row.SemanticCacheEnabled,
		DailyTokenQuota:           row.DailyTokenQuota,
		VisitorDailyTurnQuota:     int(row.VisitorDailyTurnQuota),
		KBGeneration:              int(row.KbGeneration),
		UpdatedAt:                 row.UpdatedAt.Time,
	}
}

func normalizeMemoryMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "off", "rules_only", "auto":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "auto"
	}
}

func truncateSettingRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}
