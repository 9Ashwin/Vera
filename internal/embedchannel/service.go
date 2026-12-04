package embedchannel

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/embedpolicy"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrChannelDisabled indicates the target embed channel exists but is disabled.
	ErrChannelDisabled = errors.New("embed channel is disabled")
	// ErrUnauthorized indicates the channel token does not match.
	ErrUnauthorized = errors.New("invalid embed channel or token")
)

// DTO is the Desk administration representation of an Embed Channel.
// WebhookSecret is never returned; HasWebhookSecret indicates whether one is configured.
type DTO struct {
	ID                    string    `json:"id"`
	WorkspaceID           string    `json:"workspace_id"`
	Name                  string    `json:"name"`
	Enabled               bool      `json:"enabled"`
	AgentProfileID        string    `json:"agent_profile_id"`
	DefaultSkillGroupSlug string    `json:"default_skill_group_slug"`
	PublishToken          string    `json:"publish_token"`
	AllowedOrigins        []string  `json:"allowed_origins"`
	WelcomeMessage        string    `json:"welcome_message"`
	PrimaryColor          string    `json:"primary_color"`
	PageTitle             string    `json:"page_title"`
	WidgetPosition        string    `json:"widget_position"`
	RateLimitPerMinute    int       `json:"rate_limit_per_minute"`
	RateLimitPerDay       int       `json:"rate_limit_per_day"`
	AllowFileUpload       bool      `json:"allow_file_upload"`
	DefaultLocale         string    `json:"default_locale"`
	WebhookURL            string    `json:"webhook_url"`
	HasWebhookSecret      bool      `json:"has_webhook_secret"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// PublicConfig contains safe public rendering properties returned by GET /api/v1/embed/{channelId}/config.
// Never exposes publish_token, webhook_url, webhook_secret, or LLM API credentials.
type PublicConfig struct {
	ChannelID             string   `json:"channel_id"`
	WorkspaceID           string   `json:"workspace_id"`
	Name                  string   `json:"name"`
	DisplayTitle          string   `json:"display_title"`
	AgentProfileID        string   `json:"agent_profile_id,omitempty"`
	AgentProfileName      string   `json:"agent_profile_name,omitempty"`
	DefaultSkillGroupSlug string   `json:"default_skill_group_slug"`
	WelcomeMessage        string   `json:"welcome_message"`
	QuickPrompts          []string `json:"quick_prompts"`
	PrimaryColor          string   `json:"primary_color"`
	WidgetPosition        string   `json:"widget_position"`
	AllowFileUpload       bool     `json:"allow_file_upload"`
	DefaultLocale         string   `json:"default_locale"`
	BotAvatarURL          string   `json:"bot_avatar_url,omitempty"`
}

// UpsertInput creates or updates an Embed Channel.
type UpsertInput struct {
	Name                  string   `json:"name"`
	Enabled               *bool    `json:"enabled,omitempty"`
	AgentProfileID        string   `json:"agent_profile_id"`
	DefaultSkillGroupSlug string   `json:"default_skill_group_slug"`
	AllowedOrigins        []string `json:"allowed_origins"`
	WelcomeMessage        string   `json:"welcome_message"`
	PrimaryColor          string   `json:"primary_color"`
	PageTitle             string   `json:"page_title"`
	WidgetPosition        string   `json:"widget_position"`
	RateLimitPerMinute    int      `json:"rate_limit_per_minute"`
	RateLimitPerDay       int      `json:"rate_limit_per_day"`
	AllowFileUpload       *bool    `json:"allow_file_upload,omitempty"`
	DefaultLocale         string   `json:"default_locale"`
	WebhookURL            string   `json:"webhook_url"`
	WebhookSecret         string   `json:"webhook_secret"`
}

// Service manages Embed Channels, token exchange, session signing, rate limits, and webhooks.
type Service struct {
	q        *sqlc.Queries
	sessions *SessionStore
	limiter  *RateLimiter
	webhooks *WebhookDispatcher
	appEnv   string
}

// NewService constructs the Embed Channel domain service.
func NewService(q *sqlc.Queries, sessions *SessionStore, limiter *RateLimiter, webhooks *WebhookDispatcher, appEnv string) *Service {
	if sessions == nil {
		sessions = NewSessionStore(nil)
	}
	if limiter == nil {
		limiter = NewRateLimiter(nil)
	}
	if webhooks == nil {
		webhooks = NewWebhookDispatcher(nil)
	}
	return &Service{
		q:        q,
		sessions: sessions,
		limiter:  limiter,
		webhooks: webhooks,
		appEnv:   strings.ToLower(strings.TrimSpace(appEnv)),
	}
}

// Sessions returns the short-lived token store.
func (s *Service) Sessions() *SessionStore { return s.sessions }

// Limiter returns the 3-tier rate limiter.
func (s *Service) Limiter() *RateLimiter { return s.limiter }

// Webhooks returns the webhook dispatcher.
func (s *Service) Webhooks() *WebhookDispatcher { return s.webhooks }

func (s *Service) normalizeInput(in UpsertInput) (
	name string,
	enabled bool,
	agentProfilePG pgtype.UUID,
	skillGroup string,
	originsJSON []byte,
	welcome string,
	primaryColor string,
	pageTitle string,
	widgetPos string,
	rlMin int32,
	rlDay int32,
	allowUpload bool,
	locale string,
	webhookURL string,
	webhookSecret string,
	err error,
) {
	name = strings.TrimSpace(in.Name)
	if name == "" {
		err = apperror.BadRequest("empty_name", "embed channel name is required")
		return
	}
	enabled = true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if rawPID := strings.TrimSpace(in.AgentProfileID); rawPID != "" {
		pid, pErr := uuid.Parse(rawPID)
		if pErr != nil {
			err = apperror.BadRequest("invalid_agent_profile_id", "invalid agent_profile_id")
			return
		}
		agentProfilePG = pgtype.UUID{Bytes: pid, Valid: true}
	}
	skillGroup = cmp.Or(strings.ToLower(strings.TrimSpace(in.DefaultSkillGroupSlug)), "general")

	cleanedOrigins := make([]string, 0, len(in.AllowedOrigins))
	seen := make(map[string]bool, len(in.AllowedOrigins))
	for _, raw := range in.AllowedOrigins {
		norm, normErr := embedpolicy.NormalizePattern(raw)
		if normErr != nil {
			err = apperror.BadRequest("invalid_allowed_origin", normErr.Error())
			return
		}
		if norm == "*" && s.appEnv == "production" {
			err = apperror.BadRequest("wildcard_forbidden_in_production", "wildcard '*' allowed_origins is forbidden in production")
			return
		}
		if !seen[norm] {
			seen[norm] = true
			cleanedOrigins = append(cleanedOrigins, norm)
		}
	}
	if len(cleanedOrigins) == 0 {
		err = apperror.BadRequest("allowed_origins_required", "at least one allowed origin is required")
		return
	}
	originsJSON, _ = json.Marshal(cleanedOrigins)

	welcome = strings.TrimSpace(in.WelcomeMessage)
	primaryColor = cmp.Or(strings.TrimSpace(in.PrimaryColor), "#4355E8")
	pageTitle = strings.TrimSpace(in.PageTitle)

	switch strings.TrimSpace(in.WidgetPosition) {
	case "bottom-left", "top-right", "top-left":
		widgetPos = strings.TrimSpace(in.WidgetPosition)
	default:
		widgetPos = "bottom-right"
	}

	minCap := in.RateLimitPerMinute
	if minCap <= 0 {
		minCap = 30
	}
	if minCap < 1 || minCap > 1000 {
		err = apperror.BadRequest("invalid_rate_limit", "rate_limit_per_minute must be between 1 and 1000")
		return
	}
	dayCap := in.RateLimitPerDay
	if dayCap <= 0 {
		dayCap = 10000
	}
	if dayCap < 10 || dayCap > 1000000 {
		err = apperror.BadRequest("invalid_rate_limit", "rate_limit_per_day must be between 10 and 1000000")
		return
	}
	rlMin = int32(minCap)
	rlDay = int32(dayCap)

	allowUpload = true
	if in.AllowFileUpload != nil {
		allowUpload = *in.AllowFileUpload
	}
	switch strings.TrimSpace(in.DefaultLocale) {
	case "zh", "en":
		locale = strings.TrimSpace(in.DefaultLocale)
	default:
		locale = ""
	}

	webhookURL, wErr := ValidateWebhookURL(in.WebhookURL)
	if wErr != nil {
		err = apperror.BadRequest("invalid_webhook_url", wErr.Error())
		return
	}
	webhookSecret = strings.TrimSpace(in.WebhookSecret)
	return
}

// Create provisions a new Embed Channel with an initial vera_em_ publish token.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in UpsertInput) (DTO, error) {
	name, enabled, agentProfilePG, skillGroup, originsJSON, welcome, primaryColor, pageTitle, widgetPos, rlMin, rlDay, allowUpload, locale, webhookURL, webhookSecret, err := s.normalizeInput(in)
	if err != nil {
		return DTO{}, err
	}
	pubTok, err := GeneratePublishToken()
	if err != nil {
		return DTO{}, apperror.Internal("generate publish token", err)
	}
	row, err := s.q.CreateEmbedChannel(ctx, sqlc.CreateEmbedChannelParams{
		WorkspaceID:           pgtype.UUID{Bytes: workspaceID, Valid: true},
		Name:                  name,
		Enabled:               enabled,
		AgentProfileID:        agentProfilePG,
		DefaultSkillGroupSlug: skillGroup,
		PublishToken:          pubTok,
		AllowedOrigins:        originsJSON,
		WelcomeMessage:        welcome,
		PrimaryColor:          primaryColor,
		PageTitle:             pageTitle,
		WidgetPosition:        widgetPos,
		RateLimitPerMinute:    rlMin,
		RateLimitPerDay:       rlDay,
		AllowFileUpload:       allowUpload,
		DefaultLocale:         locale,
		WebhookUrl:            webhookURL,
		WebhookSecret:         webhookSecret,
	})
	if err != nil {
		return DTO{}, apperror.Internal("create embed channel", err)
	}
	return dtoFromFields(
		row.ID, row.WorkspaceID, row.Name, row.Enabled, row.AgentProfileID,
		row.DefaultSkillGroupSlug, row.PublishToken, row.AllowedOrigins,
		row.WelcomeMessage, row.PrimaryColor, row.PageTitle, row.WidgetPosition,
		row.RateLimitPerMinute, row.RateLimitPerDay, row.AllowFileUpload, row.DefaultLocale,
		row.WebhookUrl, row.HasWebhookSecret, row.CreatedAt, row.UpdatedAt,
	), nil
}

// List returns all Embed Channels configured in workspaceID.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID) ([]DTO, error) {
	rows, err := s.q.ListEmbedChannelsByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list embed channels", err)
	}
	out := make([]DTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, dtoFromFields(
			row.ID, row.WorkspaceID, row.Name, row.Enabled, row.AgentProfileID,
			row.DefaultSkillGroupSlug, row.PublishToken, row.AllowedOrigins,
			row.WelcomeMessage, row.PrimaryColor, row.PageTitle, row.WidgetPosition,
			row.RateLimitPerMinute, row.RateLimitPerDay, row.AllowFileUpload, row.DefaultLocale,
			row.WebhookUrl, row.HasWebhookSecret, row.CreatedAt, row.UpdatedAt,
		))
	}
	return out, nil
}

// GetByWorkspace returns a workspace-scoped Embed Channel DTO.
func (s *Service) GetByWorkspace(ctx context.Context, workspaceID, channelID uuid.UUID) (DTO, error) {
	row, err := s.q.GetEmbedChannelByWorkspaceAndID(ctx, sqlc.GetEmbedChannelByWorkspaceAndIDParams{
		ID:          pgtype.UUID{Bytes: channelID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DTO{}, apperror.NotFound("embed_channel_not_found", "embed channel not found")
		}
		return DTO{}, apperror.Internal("get embed channel", err)
	}
	return dtoFromFields(
		row.ID, row.WorkspaceID, row.Name, row.Enabled, row.AgentProfileID,
		row.DefaultSkillGroupSlug, row.PublishToken, row.AllowedOrigins,
		row.WelcomeMessage, row.PrimaryColor, row.PageTitle, row.WidgetPosition,
		row.RateLimitPerMinute, row.RateLimitPerDay, row.AllowFileUpload, row.DefaultLocale,
		row.WebhookUrl, row.HasWebhookSecret, row.CreatedAt, row.UpdatedAt,
	), nil
}

// GetRawByID loads the raw sqlc.EmbedChannel record for auth middleware and internal policy resolution.
func (s *Service) GetRawByID(ctx context.Context, channelID uuid.UUID) (sqlc.EmbedChannel, error) {
	row, err := s.q.GetEmbedChannelByID(ctx, pgtype.UUID{Bytes: channelID, Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.EmbedChannel{}, apperror.NotFound("embed_channel_not_found", "embed channel not found")
		}
		return sqlc.EmbedChannel{}, apperror.Internal("get embed channel", err)
	}
	return row, nil
}

// Update updates channel configuration and allowed origins (preserving webhook_secret when empty).
func (s *Service) Update(ctx context.Context, workspaceID, channelID uuid.UUID, in UpsertInput) (DTO, error) {
	name, enabled, agentProfilePG, skillGroup, originsJSON, welcome, primaryColor, pageTitle, widgetPos, rlMin, rlDay, allowUpload, locale, webhookURL, webhookSecret, err := s.normalizeInput(in)
	if err != nil {
		return DTO{}, err
	}
	row, err := s.q.UpdateEmbedChannel(ctx, sqlc.UpdateEmbedChannelParams{
		ID:                    pgtype.UUID{Bytes: channelID, Valid: true},
		WorkspaceID:           pgtype.UUID{Bytes: workspaceID, Valid: true},
		Name:                  name,
		Enabled:               enabled,
		AgentProfileID:        agentProfilePG,
		DefaultSkillGroupSlug: skillGroup,
		AllowedOrigins:        originsJSON,
		WelcomeMessage:        welcome,
		PrimaryColor:          primaryColor,
		PageTitle:             pageTitle,
		WidgetPosition:        widgetPos,
		RateLimitPerMinute:    rlMin,
		RateLimitPerDay:       rlDay,
		AllowFileUpload:       allowUpload,
		DefaultLocale:         locale,
		WebhookUrl:            webhookURL,
		WebhookSecret:         webhookSecret,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DTO{}, apperror.NotFound("embed_channel_not_found", "embed channel not found")
		}
		return DTO{}, apperror.Internal("update embed channel", err)
	}
	return dtoFromFields(
		row.ID, row.WorkspaceID, row.Name, row.Enabled, row.AgentProfileID,
		row.DefaultSkillGroupSlug, row.PublishToken, row.AllowedOrigins,
		row.WelcomeMessage, row.PrimaryColor, row.PageTitle, row.WidgetPosition,
		row.RateLimitPerMinute, row.RateLimitPerDay, row.AllowFileUpload, row.DefaultLocale,
		row.WebhookUrl, row.HasWebhookSecret, row.CreatedAt, row.UpdatedAt,
	), nil
}

// RotateToken mints a new vera_em_ publish token, immediately invalidating old tokens and HMAC session proofs.
func (s *Service) RotateToken(ctx context.Context, workspaceID, channelID uuid.UUID) (DTO, error) {
	pubTok, err := GeneratePublishToken()
	if err != nil {
		return DTO{}, apperror.Internal("generate publish token", err)
	}
	if _, err := s.q.RotateEmbedChannelToken(ctx, sqlc.RotateEmbedChannelTokenParams{
		ID:           pgtype.UUID{Bytes: channelID, Valid: true},
		WorkspaceID:  pgtype.UUID{Bytes: workspaceID, Valid: true},
		PublishToken: pubTok,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DTO{}, apperror.NotFound("embed_channel_not_found", "embed channel not found")
		}
		return DTO{}, apperror.Internal("rotate embed channel token", err)
	}
	return s.GetByWorkspace(ctx, workspaceID, channelID)
}

// Delete removes an Embed Channel.
func (s *Service) Delete(ctx context.Context, workspaceID, channelID uuid.UUID) error {
	affected, err := s.q.DeleteEmbedChannel(ctx, sqlc.DeleteEmbedChannelParams{
		ID:          pgtype.UUID{Bytes: channelID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("delete embed channel", err)
	}
	if affected == 0 {
		return apperror.NotFound("embed_channel_not_found", "embed channel not found")
	}
	return nil
}

// LookupForEmbed loads an enabled channel and verifies rawPublishToken using constant-time comparison.
func (s *Service) LookupForEmbed(ctx context.Context, channelID uuid.UUID, rawPublishToken string) (sqlc.EmbedChannel, error) {
	ch, err := s.q.GetEmbedChannelByID(ctx, pgtype.UUID{Bytes: channelID, Valid: true})
	if err != nil {
		return sqlc.EmbedChannel{}, ErrUnauthorized
	}
	if !ch.Enabled {
		return sqlc.EmbedChannel{}, ErrChannelDisabled
	}
	if subtle.ConstantTimeCompare([]byte(ch.PublishToken), []byte(strings.TrimSpace(rawPublishToken))) != 1 {
		return sqlc.EmbedChannel{}, ErrUnauthorized
	}
	return ch, nil
}

// LookupEnabled loads an enabled Embed Channel without checking publish_token (used after resolving ems_ tokens).
func (s *Service) LookupEnabled(ctx context.Context, channelID uuid.UUID) (sqlc.EmbedChannel, error) {
	ch, err := s.q.GetEmbedChannelByID(ctx, pgtype.UUID{Bytes: channelID, Valid: true})
	if err != nil {
		return sqlc.EmbedChannel{}, ErrUnauthorized
	}
	if !ch.Enabled {
		return sqlc.EmbedChannel{}, ErrChannelDisabled
	}
	return ch, nil
}

// DecodeOrigins parses channel.AllowedOrigins JSONB into normalized string patterns.
func DecodeOrigins(raw json.RawMessage) []string {
	var list []string
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &list)
	}
	return list
}

// FramePolicy returns the CSP frame-ancestors policy string for channelID (or fail-closed when disabled/missing).
func (s *Service) FramePolicy(ctx context.Context, channelID uuid.UUID) (csp string, statusCode int) {
	ch, err := s.q.GetEmbedChannelByID(ctx, pgtype.UUID{Bytes: channelID, Valid: true})
	if err != nil || !ch.Enabled {
		return "frame-ancestors 'none'", http.StatusForbidden
	}
	return embedpolicy.FrameAncestors(DecodeOrigins(ch.AllowedOrigins)), http.StatusNoContent
}

// BuildPublicConfig returns safe, secret-free UI and routing configuration for GET /api/v1/embed/{channelId}/config.
func (s *Service) BuildPublicConfig(ctx context.Context, ch sqlc.EmbedChannel) PublicConfig {
	wsSettings, sErr := s.q.GetWorkspaceSettings(ctx, ch.WorkspaceID)
	var quickPrompts []string
	var wsWelcome, wsPrimary, wsBrand, botAvatar string
	if sErr == nil {
		wsWelcome = wsSettings.WelcomeMessage
		wsPrimary = wsSettings.PrimaryColor
		wsBrand = wsSettings.BrandName
		botAvatar = wsSettings.BotAvatarUrl
		_ = json.Unmarshal(wsSettings.QuickPrompts, &quickPrompts)
	}
	if len(quickPrompts) == 0 {
		quickPrompts = []string{"退货运费险怎么赔付？", "商品破损怎么理赔？", "七天无理由退货条件是什么？"}
	}

	var profileIDStr, profileName string
	if ch.AgentProfileID.Valid {
		if prof, pErr := s.q.GetAgentProfileByID(ctx, sqlc.GetAgentProfileByIDParams{
			ID:          ch.AgentProfileID,
			WorkspaceID: ch.WorkspaceID,
		}); pErr == nil {
			profileIDStr = uuid.UUID(prof.ID.Bytes).String()
			profileName = prof.Name
		}
	}

	displayTitle := cmp.Or(strings.TrimSpace(ch.PageTitle), strings.TrimSpace(ch.Name), strings.TrimSpace(profileName), strings.TrimSpace(wsBrand), "Vera AI Support")
	return PublicConfig{
		ChannelID:             uuid.UUID(ch.ID.Bytes).String(),
		WorkspaceID:           uuid.UUID(ch.WorkspaceID.Bytes).String(),
		Name:                  ch.Name,
		DisplayTitle:          displayTitle,
		AgentProfileID:        profileIDStr,
		AgentProfileName:      profileName,
		DefaultSkillGroupSlug: cmp.Or(ch.DefaultSkillGroupSlug, "general"),
		WelcomeMessage:        cmp.Or(strings.TrimSpace(ch.WelcomeMessage), strings.TrimSpace(wsWelcome), "您好！请问有什么可以帮您？"),
		QuickPrompts:          quickPrompts,
		PrimaryColor:          cmp.Or(strings.TrimSpace(ch.PrimaryColor), strings.TrimSpace(wsPrimary), "#4355E8"),
		WidgetPosition:        cmp.Or(strings.TrimSpace(ch.WidgetPosition), "bottom-right"),
		AllowFileUpload:       ch.AllowFileUpload,
		DefaultLocale:         ch.DefaultLocale,
		BotAvatarURL:          botAvatar,
	}
}

func dtoFromFields(
	id, wsID pgtype.UUID,
	name string,
	enabled bool,
	agentProfileID pgtype.UUID,
	defaultSkillGroupSlug, publishToken string,
	allowedOrigins json.RawMessage,
	welcomeMessage, primaryColor, pageTitle, widgetPosition string,
	rlMin, rlDay int32,
	allowFileUpload bool,
	defaultLocale, webhookURL string,
	hasWebhookSecret bool,
	createdAt, updatedAt pgtype.Timestamptz,
) DTO {
	var agentIDStr string
	if agentProfileID.Valid {
		agentIDStr = uuid.UUID(agentProfileID.Bytes).String()
	}
	origins := DecodeOrigins(allowedOrigins)
	if origins == nil {
		origins = []string{}
	}
	return DTO{
		ID:                    uuid.UUID(id.Bytes).String(),
		WorkspaceID:           uuid.UUID(wsID.Bytes).String(),
		Name:                  name,
		Enabled:               enabled,
		AgentProfileID:        agentIDStr,
		DefaultSkillGroupSlug: defaultSkillGroupSlug,
		PublishToken:          publishToken,
		AllowedOrigins:        origins,
		WelcomeMessage:        welcomeMessage,
		PrimaryColor:          primaryColor,
		PageTitle:             pageTitle,
		WidgetPosition:        widgetPosition,
		RateLimitPerMinute:    int(rlMin),
		RateLimitPerDay:       int(rlDay),
		AllowFileUpload:       allowFileUpload,
		DefaultLocale:         defaultLocale,
		WebhookURL:            webhookURL,
		HasWebhookSecret:      hasWebhookSecret,
		CreatedAt:             createdAt.Time,
		UpdatedAt:             updatedAt.Time,
	}
}
