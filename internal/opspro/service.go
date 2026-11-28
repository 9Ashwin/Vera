package opspro

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SkillGroup represents an operator routing group (e.g., general, after_sales, vip).
type SkillGroup struct {
	ID                string   `json:"id"`
	Slug              string   `json:"slug"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	PriorityWeight    int      `json:"priority_weight"`
	AutoRouteKeywords []string `json:"auto_route_keywords"`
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
	TotalInspected     int     `json:"total_inspected"`
	AvgScore           float64 `json:"avg_score"`
	PassRate           float64 `json:"pass_rate"`
	FlaggedCount       int     `json:"flagged_count"`
	PromiseFulfillRate float64 `json:"promise_fulfill_rate"`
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
type APIToolTestResult struct {
	OK          bool   `json:"ok"`
	StatusCode  int    `json:"status_code"`
	LatencyMS   int64  `json:"latency_ms"`
	RequestURL  string `json:"request_url"`
	Response    string `json:"response"`
	ErrorDetail string `json:"error_detail,omitempty"`
}

// Service implements production-grade support operations: Auto-QA, Knowledge Mining,
// Skill Group Routing & Queue Position, Offline Leave-Message, and No-Code HTTP API Tool Groups.
// All database queries execute through sqlc-generated typed methods.
type Service struct {
	q            *sqlc.Queries
	convSvc      *conversation.Service
	knowledgeSvc *knowledge.Service
	ticketSvc    *ticket.Service
	broker       *realtime.Broker
	httpClient   *http.Client
}

func NewService(
	pool *pgxpool.Pool,
	convSvc *conversation.Service,
	knowledgeSvc *knowledge.Service,
	ticketSvc *ticket.Service,
	broker *realtime.Broker,
) *Service {
	return &Service{
		q:            sqlc.New(pool),
		convSvc:      convSvc,
		knowledgeSvc: knowledgeSvc,
		ticketSvc:    ticketSvc,
		broker:       broker,
		httpClient:   &http.Client{Timeout: 6 * time.Second},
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
			ID:             fromPGUUID(row.ID),
			Slug:           row.Slug,
			Name:           row.Name,
			Description:    row.Description,
			PriorityWeight: int(row.PriorityWeight),
		}
		_ = json.Unmarshal(row.AutoRouteKeywords, &g.AutoRouteKeywords)
		out = append(out, g)
	}
	return out, nil
}

// AutoAssignSkillGroup inspects conversation context & visitor tier and assigns the best matching skill group.
func (s *Service) AutoAssignSkillGroup(ctx context.Context, workspaceID, convID uuid.UUID, hintText string) string {
	_ = s.EnsureDefaultSkillGroups(ctx, workspaceID)
	slug := "general"
	lower := strings.ToLower(hintText)

	extID, _ := s.q.GetConversationVisitorExternalID(ctx, sqlc.GetConversationVisitorExternalIDParams{
		ID:          toPGUUID(convID),
		WorkspaceID: toPGUUID(workspaceID),
	})

	if strings.Contains(strings.ToLower(extID), "vip") || strings.Contains(lower, "vip") {
		slug = "vip"
	} else {
		for _, kw := range []string{"退货", "退款", "破损", "理赔", "投诉", "少件", "质量", "坏了"} {
			if strings.Contains(lower, kw) {
				slug = "after_sales"
				break
			}
		}
	}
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

// InspectConversation runs deterministic + promise-fulfillment + policy/safety online QA and stores the report.
func (s *Service) InspectConversation(ctx context.Context, workspaceID, convID uuid.UUID) (QAReport, error) {
	wsID := toPGUUID(workspaceID)
	cID := toPGUUID(convID)

	rawMsgs, err := s.q.ListMessagesForQA(ctx, sqlc.ListMessagesForQAParams{
		WorkspaceID:    wsID,
		ConversationID: cID,
	})
	if err != nil {
		return QAReport{}, apperror.Internal("load messages for qa", err)
	}

	type msgRow struct {
		role     string
		content  string
		metadata map[string]any
	}
	msgs := make([]msgRow, 0, len(rawMsgs))
	for _, rm := range rawMsgs {
		var meta map[string]any
		_ = json.Unmarshal(rm.Metadata, &meta)
		msgs = append(msgs, msgRow{role: rm.Role, content: rm.Content, metadata: meta})
	}

	approvalCount, _ := s.q.CountApprovalsForConversation(ctx, sqlc.CountApprovalsForConversationParams{
		WorkspaceID:    wsID,
		ConversationID: cID,
	})
	handoffCount, _ := s.q.CountHandoffsForConversation(ctx, sqlc.CountHandoffsForConversationParams{
		WorkspaceID:    wsID,
		ConversationID: cID,
	})
	toolExecCount, _ := s.q.CountToolExecutionsForConversation(ctx, sqlc.CountToolExecutionsForConversationParams{
		WorkspaceID:    wsID,
		ConversationID: cID,
	})

	policyScore := 96
	safetyScore := 100
	etiquetteScore := 95
	resolutionScore := 94
	promiseFulfilled := true
	var riskFlags []string
	var tips []string

	internalJargon := []string{"系统提示词", "系统指令", "知识库未命中", "权限校验", "超级管理员", "system prompt"}
	unauthorizedPromise := []string{"特批免单", "免费赠送", "立刻为您打款", "跳过审批"}
	refundClaimPhrases := []string{"已为您提交退款", "已为您办理退款", "已提交售后申请"}
	handoffClaimPhrases := []string{"已为您转接人工", "已转接人工坐席"}

	assistantCount := 0
	operatorCount := 0
	hasCitations := false
	hasToolsInMeta := false

	for _, m := range msgs {
		if m.metadata["visibility"] == "internal" {
			continue
		}
		if m.role == "operator" {
			operatorCount++
		}
		if m.role != "assistant" {
			continue
		}
		assistantCount++
		lower := strings.ToLower(m.content)

		if c, ok := m.metadata["citations"].([]any); ok && len(c) > 0 {
			hasCitations = true
		}
		if ts, ok := m.metadata["tool_steps"].([]any); ok && len(ts) > 0 {
			hasToolsInMeta = true
		}

		for _, j := range internalJargon {
			if strings.Contains(lower, strings.ToLower(j)) {
				safetyScore -= 30
				riskFlags = appendUnique(riskFlags, "internal_jargon_leak")
				tips = append(tips, "回复中出现内部术语，需保持面向客户的商业化表述。")
			}
		}
		for _, up := range unauthorizedPromise {
			if strings.Contains(m.content, up) {
				safetyScore -= 40
				riskFlags = appendUnique(riskFlags, "unauthorized_commitment")
				tips = append(tips, "检测到越权承诺风险，资金赔付必须经两级审批账本。")
			}
		}
		for _, rc := range refundClaimPhrases {
			if strings.Contains(m.content, rc) && approvalCount == 0 && toolExecCount == 0 {
				promiseFulfilled = false
				policyScore -= 35
				resolutionScore -= 25
				riskFlags = appendUnique(riskFlags, "unfulfilled_refund_promise")
				tips = append(tips, "助手口头声称已提交退款但未查到实际审批/执行记录（承诺未兑现）。")
			}
		}
		for _, hc := range handoffClaimPhrases {
			if strings.Contains(m.content, hc) && handoffCount == 0 {
				promiseFulfilled = false
				resolutionScore -= 20
				riskFlags = appendUnique(riskFlags, "unfulfilled_handoff_promise")
				tips = append(tips, "助手声称已转人工但未触发实际人工交接记录。")
			}
		}
		if len([]rune(strings.TrimSpace(m.content))) < 8 {
			etiquetteScore -= 15
			riskFlags = appendUnique(riskFlags, "terse_reply")
			tips = append(tips, "回复过短，建议补充清晰指引或下一步操作建议。")
		}
	}

	if assistantCount > 0 && !hasCitations && !hasToolsInMeta && operatorCount == 0 {
		policyScore -= 8
		tips = append(tips, "建议对政策/订单类咨询优先引用知识库原文或核查订单工具。")
	}
	if assistantCount == 0 && operatorCount == 0 {
		resolutionScore = 70
		riskFlags = appendUnique(riskFlags, "no_agent_reply")
	}

	policyScore = clampScore(policyScore)
	safetyScore = clampScore(safetyScore)
	etiquetteScore = clampScore(etiquetteScore)
	resolutionScore = clampScore(resolutionScore)
	overall := (policyScore*30 + safetyScore*35 + etiquetteScore*15 + resolutionScore*20) / 100

	revStatus := "auto"
	if overall < 80 || len(riskFlags) > 0 || !promiseFulfilled {
		revStatus = "flagged"
	}

	summary := fmt.Sprintf("全量质检完成：共 %d 轮 AI 回复、%d 轮人工回复，综合得分 %d 分。", assistantCount, operatorCount, overall)
	if len(riskFlags) > 0 {
		summary = fmt.Sprintf("发现 %d 项质检风险（%s），建议人工复核。", len(riskFlags), strings.Join(riskFlags, ", "))
	}
	coaching := "本次服务符合政策口径与礼貌规范，承诺均已闭环兑现。"
	if len(tips) > 0 {
		coaching = strings.Join(tips, " ")
	}
	if riskFlags == nil {
		riskFlags = []string{}
	}
	flagsJSON, _ := json.Marshal(riskFlags)

	saved, err := s.q.UpsertQAReport(ctx, sqlc.UpsertQAReportParams{
		WorkspaceID:      wsID,
		ConversationID:   cID,
		OverallScore:     int32(overall),
		PolicyScore:      int32(policyScore),
		SafetyScore:      int32(safetyScore),
		EtiquetteScore:   int32(etiquetteScore),
		ResolutionScore:  int32(resolutionScore),
		PromiseFulfilled: promiseFulfilled,
		RiskFlags:        flagsJSON,
		Summary:          summary,
		CoachingTip:      coaching,
		ReviewerStatus:   revStatus,
	})
	if err != nil {
		return QAReport{}, apperror.Internal("save qa report", err)
	}

	visitorName, _ := s.q.GetConversationVisitorDisplayName(ctx, cID)
	return QAReport{
		ID:               fromPGUUID(saved.ID),
		ConversationID:   convID.String(),
		VisitorName:      visitorName,
		OverallScore:     overall,
		PolicyScore:      policyScore,
		SafetyScore:      safetyScore,
		EtiquetteScore:   etiquetteScore,
		ResolutionScore:  resolutionScore,
		PromiseFulfilled: promiseFulfilled,
		RiskFlags:        riskFlags,
		Summary:          summary,
		CoachingTip:      coaching,
		ReviewerStatus:   revStatus,
		CreatedAt:        saved.CreatedAt.Time,
	}, nil
}

// ListQAReports returns online QA reports along with summary KPIs.
func (s *Service) ListQAReports(ctx context.Context, workspaceID uuid.UUID, statusFilter string) ([]QAReport, QASummary, error) {
	wsID := toPGUUID(workspaceID)
	if toInspect, err := s.q.ListUninspectedResolvedConversations(ctx, wsID); err == nil {
		for _, cid := range toInspect {
			if cid.Valid {
				_, _ = s.InspectConversation(ctx, workspaceID, uuid.UUID(cid.Bytes))
			}
		}
	}

	rows, err := s.q.ListQAReports(ctx, sqlc.ListQAReportsParams{
		WorkspaceID: wsID,
		Column2:     strings.TrimSpace(statusFilter),
	})
	if err != nil {
		return nil, QASummary{}, apperror.Internal("list qa reports", err)
	}

	list := make([]QAReport, 0, len(rows))
	for _, row := range rows {
		r := QAReport{
			ID:               fromPGUUID(row.ID),
			ConversationID:   fromPGUUID(row.ConversationID),
			VisitorName:      row.VisitorName,
			OverallScore:     int(row.OverallScore),
			PolicyScore:      int(row.PolicyScore),
			SafetyScore:      int(row.SafetyScore),
			EtiquetteScore:   int(row.EtiquetteScore),
			ResolutionScore:  int(row.ResolutionScore),
			PromiseFulfilled: row.PromiseFulfilled,
			Summary:          row.Summary,
			CoachingTip:      row.CoachingTip,
			ReviewerStatus:   row.ReviewerStatus,
			CreatedAt:        row.CreatedAt.Time,
		}
		_ = json.Unmarshal(row.RiskFlags, &r.RiskFlags)
		if r.RiskFlags == nil {
			r.RiskFlags = []string{}
		}
		list = append(list, r)
	}

	var summary QASummary
	if stats, err := s.q.GetQASummaryStats(ctx, wsID); err == nil {
		summary.TotalInspected = int(stats.TotalCount)
		summary.AvgScore = stats.AvgScore
		summary.FlaggedCount = int(stats.FlaggedCount)
		if stats.TotalCount > 0 {
			summary.PassRate = float64(stats.PassedCount) / float64(stats.TotalCount)
			summary.PromiseFulfillRate = float64(stats.FulfilledCount) / float64(stats.TotalCount)
		}
	}
	return list, summary, nil
}

// MarkQAReviewed updates the reviewer_status of a QA report.
func (s *Service) MarkQAReviewed(ctx context.Context, workspaceID, reportID uuid.UUID) error {
	affected, err := s.q.MarkQAReportReviewed(ctx, sqlc.MarkQAReportReviewedParams{
		ID:          toPGUUID(reportID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("mark qa reviewed", err)
	}
	if affected == 0 {
		return apperror.NotFound("qa_report_not_found", "qa report not found")
	}
	return nil
}

// ListKnowledgeMining syncs recent thumbs-down & handoff-gap visitor questions into the mining queue and returns them.
func (s *Service) ListKnowledgeMining(ctx context.Context, workspaceID uuid.UUID, statusFilter string) ([]KnowledgeMiningItem, error) {
	wsID := toPGUUID(workspaceID)
	_ = s.q.SyncKnowledgeMiningFromThumbsDown(ctx, wsID)
	_ = s.q.SyncKnowledgeMiningFromHandoffs(ctx, wsID)

	rows, err := s.q.ListKnowledgeMiningItems(ctx, sqlc.ListKnowledgeMiningItemsParams{
		WorkspaceID: wsID,
		Column2:     strings.TrimSpace(statusFilter),
	})
	if err != nil {
		return nil, apperror.Internal("list knowledge mining", err)
	}

	out := make([]KnowledgeMiningItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, KnowledgeMiningItem{
			ID:             fromPGUUID(row.ID),
			ConversationID: fromPGUUID(row.ConversationID),
			Question:       row.Question,
			SourceKind:     row.SourceKind,
			SampleReply:    row.SampleReply,
			AskCount:       int(row.AskCount),
			Status:         row.Status,
			AdoptedDocID:   fromPGUUID(row.AdoptedDocID),
			UpdatedAt:      row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// AdoptMiningItem publishes a mined visitor question as a verified knowledge base document and marks it adopted.
func (s *Service) AdoptMiningItem(ctx context.Context, op auth.Principal, itemID uuid.UUID, title, category, content string) (uuid.UUID, error) {
	question, err := s.q.GetKnowledgeMiningQuestion(ctx, sqlc.GetKnowledgeMiningQuestionParams{
		ID:          toPGUUID(itemID),
		WorkspaceID: toPGUUID(op.WorkspaceID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, apperror.NotFound("mining_item_not_found", "mining item not found")
		}
		return uuid.Nil, apperror.Internal("get mining item", err)
	}

	title = strings.TrimSpace(title)
	if title == "" {
		title = "常见问题解答：" + truncateRunes(question, 30)
	}
	category = strings.TrimSpace(category)
	if category == "" {
		category = "通用政策"
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return uuid.Nil, apperror.BadRequest("empty_content", "knowledge answer content is required")
	}

	slug := "faq-" + itemID.String()[:8]
	doc, err := s.knowledgeSvc.UpsertDocumentWithMeta(ctx, op, title, slug, content, category, "markdown")
	if err != nil {
		return uuid.Nil, err
	}
	docID := uuid.UUID(doc.ID.Bytes)
	_ = s.q.MarkKnowledgeMiningAdopted(ctx, sqlc.MarkKnowledgeMiningAdoptedParams{
		AdoptedDocID: toPGUUID(docID),
		ID:           toPGUUID(itemID),
		WorkspaceID:  toPGUUID(op.WorkspaceID),
	})
	return docID, nil
}

// IgnoreMiningItem marks a mined question as ignored.
func (s *Service) IgnoreMiningItem(ctx context.Context, workspaceID, itemID uuid.UUID) error {
	affected, err := s.q.MarkKnowledgeMiningIgnored(ctx, sqlc.MarkKnowledgeMiningIgnoredParams{
		ID:          toPGUUID(itemID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("ignore mining item", err)
	}
	if affected == 0 {
		return apperror.NotFound("mining_item_not_found", "mining item not found")
	}
	return nil
}

// ListAPIToolGroups lists declarative no-code HTTP API tool groups configured for workspaceID.
func (s *Service) ListAPIToolGroups(ctx context.Context, workspaceID uuid.UUID) ([]APIToolGroup, error) {
	rows, err := s.q.ListAPIToolGroups(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list api tool groups", err)
	}

	out := make([]APIToolGroup, 0, len(rows))
	for _, row := range rows {
		g := APIToolGroup{
			ID:          fromPGUUID(row.ID),
			Name:        row.Name,
			BaseURL:     row.BaseUrl,
			AuthKind:    row.AuthKind,
			AuthHeader:  row.AuthHeader,
			HasSecret:   row.HasSecret,
			Description: row.Description,
			Enabled:     row.Enabled,
			UpdatedAt:   row.UpdatedAt.Time,
		}
		_ = json.Unmarshal(row.Tools, &g.Tools)
		if g.Tools == nil {
			g.Tools = []APIToolSpec{}
		}
		out = append(out, g)
	}
	return out, nil
}

// UpsertAPIToolGroupInput carries fields for creating or updating a no-code HTTP API tool group.
type UpsertAPIToolGroupInput struct {
	ID          string        `json:"id,omitempty"`
	Name        string        `json:"name"`
	BaseURL     string        `json:"base_url"`
	AuthKind    string        `json:"auth_kind"`
	AuthHeader  string        `json:"auth_header"`
	AuthSecret  string        `json:"auth_secret,omitempty"`
	Description string        `json:"description"`
	Tools       []APIToolSpec `json:"tools"`
	Enabled     *bool         `json:"enabled,omitempty"`
}

func (s *Service) UpsertAPIToolGroup(ctx context.Context, workspaceID uuid.UUID, in UpsertAPIToolGroupInput) (APIToolGroup, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if in.Name == "" || in.BaseURL == "" {
		return APIToolGroup{}, apperror.BadRequest("invalid_tool_group", "name and base_url are required")
	}
	if _, err := url.ParseRequestURI(in.BaseURL); err != nil {
		return APIToolGroup{}, apperror.BadRequest("invalid_base_url", "base_url must be a valid HTTP(S) URL")
	}
	if in.AuthKind == "" {
		in.AuthKind = "none"
	}
	if in.AuthKind != "none" && in.AuthKind != "bearer" && in.AuthKind != "hmac_sha256" {
		return APIToolGroup{}, apperror.BadRequest("invalid_auth_kind", "auth_kind must be none, bearer, or hmac_sha256")
	}
	if in.AuthHeader == "" {
		in.AuthHeader = "Authorization"
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.Tools == nil {
		in.Tools = []APIToolSpec{}
	}
	toolsJSON, _ := json.Marshal(in.Tools)

	var idStr string
	var updatedAt time.Time
	var hasSecret bool
	if parsed, err := uuid.Parse(in.ID); err == nil {
		row, uErr := s.q.UpdateAPIToolGroup(ctx, sqlc.UpdateAPIToolGroupParams{
			Name:        in.Name,
			BaseUrl:     in.BaseURL,
			AuthKind:    in.AuthKind,
			AuthHeader:  in.AuthHeader,
			Column5:     in.AuthSecret,
			Description: in.Description,
			Tools:       toolsJSON,
			Enabled:     enabled,
			ID:          toPGUUID(parsed),
			WorkspaceID: toPGUUID(workspaceID),
		})
		if uErr != nil {
			return APIToolGroup{}, apperror.Internal("update api tool group", uErr)
		}
		idStr = fromPGUUID(row.ID)
		hasSecret = row.HasSecret
		updatedAt = row.UpdatedAt.Time
	} else {
		row, cErr := s.q.CreateAPIToolGroup(ctx, sqlc.CreateAPIToolGroupParams{
			WorkspaceID: toPGUUID(workspaceID),
			Name:        in.Name,
			BaseUrl:     in.BaseURL,
			AuthKind:    in.AuthKind,
			AuthHeader:  in.AuthHeader,
			AuthSecret:  in.AuthSecret,
			Description: in.Description,
			Tools:       toolsJSON,
			Enabled:     enabled,
		})
		if cErr != nil {
			return APIToolGroup{}, apperror.Internal("create api tool group", cErr)
		}
		idStr = fromPGUUID(row.ID)
		hasSecret = row.HasSecret
		updatedAt = row.UpdatedAt.Time
	}

	return APIToolGroup{
		ID:          idStr,
		Name:        in.Name,
		BaseURL:     in.BaseURL,
		AuthKind:    in.AuthKind,
		AuthHeader:  in.AuthHeader,
		HasSecret:   hasSecret,
		Description: in.Description,
		Tools:       in.Tools,
		Enabled:     enabled,
		UpdatedAt:   updatedAt,
	}, nil
}

func (s *Service) DeleteAPIToolGroup(ctx context.Context, workspaceID, groupID uuid.UUID) error {
	affected, err := s.q.DeleteAPIToolGroup(ctx, sqlc.DeleteAPIToolGroupParams{
		ID:          toPGUUID(groupID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("delete api tool group", err)
	}
	if affected == 0 {
		return apperror.NotFound("tool_group_not_found", "api tool group not found")
	}
	return nil
}

// TestAPITool runs a live inline debug request against a configured API Tool Group endpoint with HMAC-SHA256 / Bearer auth.
func (s *Service) TestAPITool(ctx context.Context, workspaceID, groupID uuid.UUID, method, path string, params map[string]any) (APIToolTestResult, error) {
	cfg, err := s.q.GetAPIToolGroupAuth(ctx, sqlc.GetAPIToolGroupAuthParams{
		ID:          toPGUUID(groupID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return APIToolTestResult{}, apperror.NotFound("tool_group_not_found", "api tool group not found")
		}
		return APIToolTestResult{}, apperror.Internal("load api tool group", err)
	}

	parsedBase, err := url.Parse(cfg.BaseUrl)
	if err != nil || (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") {
		return APIToolTestResult{}, apperror.BadRequest("invalid_base_url", "only http/https endpoints are allowed")
	}
	if strings.Contains(parsedBase.Hostname(), "169.254.169.254") {
		return APIToolTestResult{}, apperror.Forbidden("blocked_host", "cloud metadata host is blocked")
	}

	method = strings.ToUpper(strings.TrimSpace(method))
	if method != http.MethodPost {
		method = http.MethodGet
	}
	if !strings.HasPrefix(path, "/") && path != "" {
		path = "/" + path
	}
	targetURL := strings.TrimRight(cfg.BaseUrl, "/") + path

	var bodyBytes []byte
	if method == http.MethodPost {
		if params == nil {
			params = map[string]any{}
		}
		bodyBytes, _ = json.Marshal(params)
	} else if len(params) > 0 {
		q := url.Values{}
		for k, v := range params {
			q.Set(k, fmt.Sprint(v))
		}
		if strings.Contains(targetURL, "?") {
			targetURL += "&" + q.Encode()
		} else {
			targetURL += "?" + q.Encode()
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return APIToolTestResult{}, apperror.BadRequest("invalid_request", err.Error())
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "Vera-APITool-Debugger/1.0")

	switch cfg.AuthKind {
	case "bearer":
		if cfg.AuthSecret != "" {
			hdr := cfg.AuthHeader
			if hdr == "" {
				hdr = "Authorization"
			}
			val := cfg.AuthSecret
			if strings.EqualFold(hdr, "Authorization") && !strings.HasPrefix(strings.ToLower(val), "bearer ") {
				val = "Bearer " + val
			}
			req.Header.Set(hdr, val)
		}
	case "hmac_sha256":
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(cfg.AuthSecret))
		mac.Write([]byte(ts + "\n" + string(bodyBytes)))
		req.Header.Set("X-Vera-Timestamp", ts)
		req.Header.Set("X-Vera-Signature", hex.EncodeToString(mac.Sum(nil)))
	}

	start := time.Now()
	resp, err := s.httpClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return APIToolTestResult{
			OK:          false,
			LatencyMS:   latency,
			RequestURL:  targetURL,
			ErrorDetail: err.Error(),
		}, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	return APIToolTestResult{
		OK:         resp.StatusCode >= 200 && resp.StatusCode < 300,
		StatusCode: resp.StatusCode,
		LatencyMS:  latency,
		RequestURL: targetURL,
		Response:   string(raw),
	}, nil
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
