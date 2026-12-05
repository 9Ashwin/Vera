package opspro

import (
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
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/netguard"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SkillGroup represents an operator routing group (e.g., general, after_sales, vip).
type SkillGroup struct {
	ID                  string   `json:"id"`
	Slug                string   `json:"slug"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	PriorityWeight      int      `json:"priority_weight"`
	AutoRouteKeywords   []string `json:"auto_route_keywords"`
	DefaultWeComUserID  string   `json:"default_wecom_userid"`
	DefaultFeishuOpenID string   `json:"default_feishu_open_id"`
}

// UpsertSkillGroupInput defines admin configuration for a dynamic skill-group routing rule.
type UpsertSkillGroupInput struct {
	Slug                string   `json:"slug"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	PriorityWeight      int      `json:"priority_weight"`
	AutoRouteKeywords   []string `json:"auto_route_keywords"`
	DefaultWeComUserID  string   `json:"default_wecom_userid"`
	DefaultFeishuOpenID string   `json:"default_feishu_open_id"`
}

// VisitorQueueStatus reports live queue position and skill-group assignment for a Visitor conversation.
type VisitorQueueStatus struct {
	ConversationID       string `json:"conversation_id"`
	Status               string `json:"status"`
	SkillGroupSlug       string `json:"skill_group_slug"`
	SkillGroupName       string `json:"skill_group_name"`
	QueuePosition        int    `json:"queue_position"`
	OnlineOperatorsCount int    `json:"online_operators_count"`
	EstimatedWaitSeconds int    `json:"estimated_wait_seconds"`
}

// QAReport is an automated online Quality Inspection record for a conversation.
type QAReport struct {
	ID               string    `json:"id"`
	ConversationID   string    `json:"conversation_id"`
	VisitorName      string    `json:"visitor_name"`
	OverallScore     int       `json:"overall_score"`
	PolicyScore      int       `json:"policy_score"`
	SafetyScore      int       `json:"safety_score"`
	EtiquetteScore   int       `json:"etiquette_score"`
	ResolutionScore  int       `json:"resolution_score"`
	PromiseFulfilled bool      `json:"promise_fulfilled"`
	RiskFlags        []string  `json:"risk_flags"`
	Summary          string    `json:"summary"`
	CoachingTip      string    `json:"coaching_tip"`
	ReviewerStatus   string    `json:"reviewer_status"`
	CreatedAt        time.Time `json:"created_at"`
}

// QASummary aggregates workspace-level automated QA KPIs.
type QASummary struct {
	TotalInspected      int     `json:"total_inspected"`
	AvgScore            float64 `json:"avg_score"`
	PassRate            float64 `json:"pass_rate"`
	FlaggedCount        int     `json:"flagged_count"`
	PromiseFulfillRate  float64 `json:"promise_fulfill_rate"`
	CAREHighRiskCount   int     `json:"care_high_risk_count,omitempty"`
	CAREBorderlineCount int     `json:"care_borderline_count,omitempty"`
	CARESampledCount    int     `json:"care_sampled_count,omitempty"`
}

// BlindToolStep represents one redacted conversation tool execution step passed to CARE blind auditing.
type BlindToolStep struct {
	Name      string         `json:"name"`
	Target    string         `json:"target,omitempty"`
	Summary   string         `json:"summary,omitempty"`
	Status    string         `json:"status,omitempty"`
	RawOutput map[string]any `json:"raw_output,omitempty"`
}

// BlindDialogueTurn captures a provenance-redacted dialog turn for sliding-window CARE auditing.
type BlindDialogueTurn struct {
	TurnIndex int    `json:"turn_index"`
	Role      string `json:"role"`
	Content   string `json:"content"`
}

// BlindAuditInput provides provenance-redacted conversation content for independent CARE auditing.
type BlindAuditInput struct {
	Transcript       string              `json:"transcript"`
	AssistantReplies []string            `json:"assistant_replies"`
	Turns            []BlindDialogueTurn `json:"turns,omitempty"`
	ToolSteps        []BlindToolStep     `json:"tool_steps,omitempty"`
	FinalState       map[string]any      `json:"final_state,omitempty"`
}

// BlindAuditVerdict summarizes blind grounding & quality findings from a decoupled auditor.
type BlindAuditVerdict struct {
	RiskFlags         []string `json:"risk_flags,omitempty"`
	CoachingTips      []string `json:"coaching_tips,omitempty"`
	PolicyPenalty     int      `json:"policy_penalty,omitempty"`
	SafetyPenalty     int      `json:"safety_penalty,omitempty"`
	EtiquettePenalty  int      `json:"etiquette_penalty,omitempty"`
	ResolutionPenalty int      `json:"resolution_penalty,omitempty"`
}

// KnowledgeMiningItem represents an unanswered, thumbs-down, or handoff-gap visitor question queued for KB adoption.
type KnowledgeMiningItem struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Question       string    `json:"question"`
	SourceKind     string    `json:"source_kind"`
	SampleReply    string    `json:"sample_reply"`
	AskCount       int       `json:"ask_count"`
	Status         string    `json:"status"`
	AdoptedDocID   string    `json:"adopted_doc_id,omitempty"`
	ReviewNote     string    `json:"review_note,omitempty"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// APIToolSpec defines one declarative HTTP endpoint inside an API Tool Group.
type APIToolSpec struct {
	Name        string         `json:"name"`
	Method      string         `json:"method"` // GET | POST
	Path        string         `json:"path"`
	Description string         `json:"description"`
	ReadOnly    bool           `json:"read_only"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

// APIToolGroup groups declarative HTTP business APIs sharing a base URL and authentication scheme.
type APIToolGroup struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	BaseURL     string        `json:"base_url"`
	AuthKind    string        `json:"auth_kind"` // none | bearer | hmac_sha256
	AuthHeader  string        `json:"auth_header"`
	HasSecret   bool          `json:"has_secret"`
	Description string        `json:"description"`
	Tools       []APIToolSpec `json:"tools"`
	Enabled     bool          `json:"enabled"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// APIToolTestResult captures the live probe response for an API tool test run.
// APIToolTestResult records an HTTP API Tool execution outcome including write safety metadata.
type APIToolTestResult struct {
	OK               bool   `json:"ok"`
	StatusCode       int    `json:"status_code"`
	LatencyMS        int64  `json:"latency_ms"`
	RequestURL       string `json:"request_url"`
	Response         string `json:"response"`
	ErrorDetail      string `json:"error_detail,omitempty"`
	IdempotencyKey   string `json:"idempotency_key,omitempty"`
	OutcomeUncertain bool   `json:"outcome_uncertain,omitempty"`
	RecoveryHint     string `json:"recovery_hint,omitempty"`
}

// Service implements production-grade support operations: Auto-QA, Knowledge Mining,
// Skill Group Routing & Queue Position, Offline Leave-Message, and No-Code HTTP API Tool Groups.
// All database queries execute through sqlc-generated typed methods.
type Service struct {
	q                      *sqlc.Queries
	convSvc                *conversation.Service
	knowledgeSvc           *knowledge.Service
	ticketSvc              *ticket.Service
	authSvc                *auth.Service
	broker                 *realtime.Broker
	fenceSvc               *runtimefence.Service
	imDispatcher           func(ctx context.Context, evt IMDispatchEvent)
	blindAuditor           func(ctx context.Context, in BlindAuditInput) (BlindAuditVerdict, bool)
	onConversationResolved func(ctx context.Context, workspaceID, convID uuid.UUID)
	tp                     *telemetry.Provider
	outboundPolicy         netguard.Policy
	httpClient             *http.Client
}

// SetTelemetry attaches the telemetry provider for pushing Auto-QA evaluation scores to Langfuse.
func (s *Service) SetTelemetry(tp *telemetry.Provider) {
	s.tp = tp
}

// SetBlindAuditor attaches an optional CARE provenance-blind auditor (e.g., tool-fact grounding checks).
func (s *Service) SetBlindAuditor(fn func(ctx context.Context, in BlindAuditInput) (BlindAuditVerdict, bool)) {
	s.blindAuditor = fn
}

// SetAllowPrivateEndpoints toggles whether workspace HTTP API tools may target
// private/loopback endpoints (always blocking cloud metadata/link-local addresses).
func (s *Service) SetAllowPrivateEndpoints(allow bool) {
	s.outboundPolicy = netguard.BlockMetadata(allow)
	s.httpClient = netguard.NewHTTPClient(s.outboundPolicy, 6*time.Second)
}

// SetAuthService attaches optional audit logging support for Desk operations such as macro executions.
func (s *Service) SetAuthService(authSvc *auth.Service) {
	s.authSvc = authSvc
}

// SetFenceService wires runtime persistence fence tombstoning when conversation context is cleared.
func (s *Service) SetFenceService(svc *runtimefence.Service) {
	s.fenceSvc = svc
}

// SetIMDispatcher attaches an optional callback invoked when handoff assignments or fallbacks notify IM employees.
func (s *Service) SetIMDispatcher(fn func(ctx context.Context, evt IMDispatchEvent)) {
	s.imDispatcher = fn
}

// SetOnConversationResolved attaches an optional callback invoked when a macro resolves a conversation.
func (s *Service) SetOnConversationResolved(fn func(ctx context.Context, workspaceID, convID uuid.UUID)) {
	s.onConversationResolved = fn
}

func NewService(
	pool *pgxpool.Pool,
	convSvc *conversation.Service,
	knowledgeSvc *knowledge.Service,
	ticketSvc *ticket.Service,
	broker *realtime.Broker,
) *Service {
	policy := netguard.BlockMetadata(true)
	return &Service{
		q:              sqlc.New(pool),
		convSvc:        convSvc,
		knowledgeSvc:   knowledgeSvc,
		ticketSvc:      ticketSvc,
		broker:         broker,
		outboundPolicy: policy,
		httpClient:     netguard.NewHTTPClient(policy, 6*time.Second),
	}
}

func toPGUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func fromPGUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuid.UUID(id.Bytes).String()
}

// EnsureDefaultSkillGroups seeds 3 standard support skill groups for workspaceID idempotently using Chinese defaults.
func (s *Service) EnsureDefaultSkillGroups(ctx context.Context, workspaceID uuid.UUID) error {
	return s.EnsureDefaultSkillGroupsForLocale(ctx, workspaceID, i18n.LocaleZH)
}

// EnsureDefaultSkillGroupsForLocale seeds 3 standard support skill groups using templates from internal/i18n.
func (s *Service) EnsureDefaultSkillGroupsForLocale(ctx context.Context, workspaceID uuid.UUID, locale i18n.Locale) error {
	cat := i18n.Get(locale).SkillGroup
	defaults := []struct {
		slug, name, desc string
		weight           int32
		keywords         []string
	}{
		{"general", cat.General.Name, cat.General.Description, 10, cat.General.Keywords},
		{"pre_sales", cat.PreSales.Name, cat.PreSales.Description, 15, cat.PreSales.Keywords},
		{"after_sales", cat.AfterSales.Name, cat.AfterSales.Description, 20, cat.AfterSales.Keywords},
		{"vip", cat.VIP.Name, cat.VIP.Description, 30, cat.VIP.Keywords},
	}
	wsID := toPGUUID(workspaceID)
	for _, d := range defaults {
		kwJSON, _ := json.Marshal(d.keywords)
		err := s.q.SeedSkillGroup(ctx, sqlc.SeedSkillGroupParams{
			WorkspaceID:       wsID,
			Slug:              d.slug,
			Name:              d.name,
			Description:       d.desc,
			PriorityWeight:    d.weight,
			AutoRouteKeywords: kwJSON,
		})
		if err != nil {
			return apperror.Internal("seed skill groups", err)
		}
	}
	return nil
}

// ListSkillGroups returns all skill groups configured for workspaceID.
func (s *Service) ListSkillGroups(ctx context.Context, workspaceID uuid.UUID) ([]SkillGroup, error) {
	_ = s.EnsureDefaultSkillGroups(ctx, workspaceID)
	rows, err := s.q.ListSkillGroups(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list skill groups", err)
	}
	out := make([]SkillGroup, 0, len(rows))
	for _, row := range rows {
		g := SkillGroup{
			ID:                  fromPGUUID(row.ID),
			Slug:                row.Slug,
			Name:                row.Name,
			Description:         row.Description,
			PriorityWeight:      int(row.PriorityWeight),
			DefaultWeComUserID:  row.DefaultWecomUserid,
			DefaultFeishuOpenID: row.DefaultFeishuOpenID,
		}
		_ = json.Unmarshal(row.AutoRouteKeywords, &g.AutoRouteKeywords)
		out = append(out, g)
	}
	return out, nil
}

// UpsertSkillGroup creates or updates a skill group's routing keywords, priority weight, and IM fallback owners.
func (s *Service) UpsertSkillGroup(ctx context.Context, workspaceID uuid.UUID, in UpsertSkillGroupInput) (SkillGroup, error) {
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug == "" {
		return SkillGroup{}, apperror.BadRequest("invalid_skill_group", "技能组标识不能为空")
	}
	for _, ch := range slug {
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '_' && ch != '-' {
			return SkillGroup{}, apperror.BadRequest("invalid_skill_group", "技能组标识仅支持小写字母、数字、下划线或连字符")
		}
	}
	cleanedKeywords := make([]string, 0, len(in.AutoRouteKeywords))
	seen := make(map[string]bool, len(in.AutoRouteKeywords))
	for _, kw := range in.AutoRouteKeywords {
		trimmed := strings.TrimSpace(kw)
		lower := strings.ToLower(trimmed)
		if trimmed == "" || seen[lower] {
			continue
		}
		seen[lower] = true
		cleanedKeywords = append(cleanedKeywords, trimmed)
	}
	kwJSON, _ := json.Marshal(cleanedKeywords)
	weight := max(in.PriorityWeight, 0)
	if weight == 0 {
		weight = 10
	}
	row, err := s.q.UpsertSkillGroup(ctx, sqlc.UpsertSkillGroupParams{
		WorkspaceID:         toPGUUID(workspaceID),
		Slug:                slug,
		Name:                cmp.Or(strings.TrimSpace(in.Name), slug),
		Description:         strings.TrimSpace(in.Description),
		PriorityWeight:      int32(weight),
		AutoRouteKeywords:   kwJSON,
		DefaultWecomUserid:  strings.TrimSpace(in.DefaultWeComUserID),
		DefaultFeishuOpenID: strings.TrimSpace(in.DefaultFeishuOpenID),
	})
	if err != nil {
		return SkillGroup{}, apperror.Internal("upsert skill group", err)
	}
	g := SkillGroup{
		ID:                  fromPGUUID(row.ID),
		Slug:                row.Slug,
		Name:                row.Name,
		Description:         row.Description,
		PriorityWeight:      int(row.PriorityWeight),
		DefaultWeComUserID:  row.DefaultWecomUserid,
		DefaultFeishuOpenID: row.DefaultFeishuOpenID,
	}
	_ = json.Unmarshal(row.AutoRouteKeywords, &g.AutoRouteKeywords)
	return g, nil
}

// MatchSkillGroupByKeywords selects the highest-priority SkillGroup matching hintText or visitorExternalID,
// falling back to VIP tier heuristics, built-in after-sales keywords, or "general".
func MatchSkillGroupByKeywords(groups []SkillGroup, hintText, visitorExternalID string) string {
	lower := strings.ToLower(hintText)
	extLower := strings.ToLower(visitorExternalID)

	for _, g := range groups {
		if g.Slug == "general" {
			continue
		}
		for _, kw := range g.AutoRouteKeywords {
			trimmedKW := strings.ToLower(strings.TrimSpace(kw))
			if trimmedKW == "" {
				continue
			}
			if strings.Contains(lower, trimmedKW) || strings.Contains(extLower, trimmedKW) {
				return g.Slug
			}
		}
	}
	if strings.Contains(extLower, "vip") || strings.Contains(lower, "vip") {
		return "vip"
	}
	for _, kw := range []string{"退货", "退款", "破损", "理赔", "投诉", "少件", "质量", "坏了"} {
		if strings.Contains(lower, kw) {
			return "after_sales"
		}
	}
	return "general"
}

// AutoAssignSkillGroup inspects dynamic workspace skill_group keywords (sorted by priority_weight DESC),
// visitor tier, and conversation context to assign the best matching skill group.
func (s *Service) AutoAssignSkillGroup(ctx context.Context, workspaceID, convID uuid.UUID, hintText string) string {
	_ = s.EnsureDefaultSkillGroups(ctx, workspaceID)
	extID, _ := s.q.GetConversationVisitorExternalID(ctx, sqlc.GetConversationVisitorExternalIDParams{
		ID:          toPGUUID(convID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	groups, gErr := s.ListSkillGroups(ctx, workspaceID)
	if gErr != nil {
		groups = nil
	}
	slug := MatchSkillGroupByKeywords(groups, hintText, extID)

	_, _ = s.q.SetConversationSkillGroup(ctx, sqlc.SetConversationSkillGroupParams{
		SkillGroupSlug: slug,
		ID:             toPGUUID(convID),
		WorkspaceID:    toPGUUID(workspaceID),
	})
	return slug
}

// AssignConversationSkillGroup updates a conversation's skill group and broadcasts the change.
func (s *Service) AssignConversationSkillGroup(ctx context.Context, workspaceID, convID uuid.UUID, slug string) error {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return apperror.BadRequest("invalid_skill_group", "skill group slug is required")
	}
	affected, err := s.q.SetConversationSkillGroup(ctx, sqlc.SetConversationSkillGroupParams{
		SkillGroupSlug: slug,
		ID:             toPGUUID(convID),
		WorkspaceID:    toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("update conversation skill group", err)
	}
	if affected == 0 {
		return apperror.NotFound("conversation_not_found", "conversation not found")
	}
	if s.broker != nil {
		payload := map[string]any{"skill_group_slug": slug}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "STATUS_CHANGED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{Type: "STATUS_CHANGED", ConversationID: convID.String(), Payload: payload})
	}
	return nil
}

// GetVisitorQueueStatus computes real-time queue rank and online operator availability for a visitor conversation.
func (s *Service) GetVisitorQueueStatus(ctx context.Context, workspaceID, convID uuid.UUID) (VisitorQueueStatus, error) {
	_ = s.EnsureDefaultSkillGroups(ctx, workspaceID)
	wsID := toPGUUID(workspaceID)
	cID := toPGUUID(convID)

	row, err := s.q.GetConversationQueueRow(ctx, sqlc.GetConversationQueueRowParams{
		ID:          cID,
		WorkspaceID: wsID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return VisitorQueueStatus{}, apperror.NotFound("conversation_not_found", "conversation not found")
		}
		return VisitorQueueStatus{}, apperror.Internal("get queue status", err)
	}

	groupName, _ := s.q.GetSkillGroupName(ctx, sqlc.GetSkillGroupNameParams{
		WorkspaceID: wsID,
		Slug:        row.SkillGroupSlug,
	})
	if groupName == "" {
		groupName = "通用接待组"
	}

	onlineOps64, _ := s.q.CountOnlineOperators(ctx, wsID)
	onlineOps := int(onlineOps64)

	queuePos := 0
	if row.Status == "human_handling" && !row.AssignedOperatorID.Valid {
		ahead, _ := s.q.CountQueuedConversationsAhead(ctx, sqlc.CountQueuedConversationsAheadParams{
			WorkspaceID: wsID,
			ID:          cID,
			UpdatedAt:   row.UpdatedAt,
		})
		queuePos = int(ahead) + 1
	}

	estWait := queuePos * 35
	if onlineOps == 0 && queuePos > 0 {
		estWait = 300
	}

	return VisitorQueueStatus{
		ConversationID:       convID.String(),
		Status:               row.Status,
		SkillGroupSlug:       row.SkillGroupSlug,
		SkillGroupName:       groupName,
		QueuePosition:        queuePos,
		OnlineOperatorsCount: onlineOps,
		EstimatedWaitSeconds: estWait,
	}, nil
}

// CreateOfflineLeaveMessage converts a queued or offline conversation into an idempotent tracked support Ticket.
func (s *Service) CreateOfflineLeaveMessage(ctx context.Context, visitor auth.Principal, convID uuid.UUID, note string) (string, error) {
	conv, err := s.convSvc.Get(ctx, visitor.WorkspaceID, convID)
	if err != nil {
		return "", err
	}
	if uuid.UUID(conv.VisitorID.Bytes) != visitor.SubjectID {
		return "", apperror.Forbidden("forbidden", "conversation belongs to another visitor")
	}

	desc := strings.TrimSpace(note)
	if desc == "" {
		desc, _ = s.q.GetLatestVisitorMessageContent(ctx, sqlc.GetLatestVisitorMessageContentParams{
			WorkspaceID:    toPGUUID(visitor.WorkspaceID),
			ConversationID: toPGUUID(convID),
		})
		if desc == "" {
			desc = "访客在人工排队期间转交离线留言，请客服上线后优先跟进。"
		}
	}

	visID := visitor.SubjectID
	uniqueKey := "offline:" + convID.String()
	tk, err := s.ticketSvc.Create(ctx, ticket.CreateInput{
		WorkspaceID:    visitor.WorkspaceID,
		ConversationID: &convID,
		VisitorID:      &visID,
		UniqueKey:      uniqueKey,
		Title:          fmt.Sprintf("离线留言跟进 #%s", convID.String()[:8]),
		Description:    desc,
		Category:       "general",
		Priority:       "urgent",
	})
	if err != nil {
		if existingID, qErr := s.q.GetTicketIDByUniqueKey(ctx, sqlc.GetTicketIDByUniqueKeyParams{
			WorkspaceID: toPGUUID(visitor.WorkspaceID),
			UniqueKey:   pgtype.Text{String: uniqueKey, Valid: true},
		}); qErr == nil && existingID.Valid {
			return fromPGUUID(existingID), nil
		}
		return "", err
	}

	tkID := uuid.UUID(tk.ID.Bytes).String()
	_, _ = s.convSvc.AppendMessage(ctx, visitor.WorkspaceID, convID, "system", "system",
		fmt.Sprintf("已为您登记离线留言工单（#%s），人工客服上线后将优先处理并第一时间同步进展。", tkID[:8]),
		map[string]any{"event": "offline_ticket_created", "ticket_id": tkID})

	if s.broker != nil {
		payload := map[string]any{"ticket_id": tkID, "event": "offline_ticket_created"}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "STATUS_CHANGED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, visitor.WorkspaceID, realtime.Event{Type: "TICKET_CREATED", ConversationID: convID.String(), Payload: payload})
	}
	return tkID, nil
}

func appendUnique(items []string, val string) []string {
	for _, it := range items {
		if it == val {
			return items
		}
	}
	return append(items, val)
}

func clampScore(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}
