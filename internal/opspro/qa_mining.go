package opspro

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"unicode"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	qaBlindKVPattern     = regexp.MustCompile(`(?i)\b(model_name|model_slot|channel|qa_status|review_status)\s*[:=]\s*[^\s,;\]\)]+`)
	qaBlindModelPattern  = regexp.MustCompile(`(?i)\b(deepseek-[a-z0-9._-]+|gpt-[a-z0-9._-]+|claude-[a-z0-9._-]+|gemini-[a-z0-9._-]+|qwen-[a-z0-9._-]+)\b`)
	qaBlindStatusBracket = regexp.MustCompile(`(?i)\[(flagged|auto|rejected|promoted|ab_group_[a-z0-9_]+)\]`)
)

// stripBlindProvenance redacts model IDs, channels, and prior verdict tags so online QA audits content blindly.
func stripBlindProvenance(s string) string {
	out := qaBlindKVPattern.ReplaceAllString(s, "$1=[redacted]")
	out = qaBlindModelPattern.ReplaceAllString(out, "[model]")
	out = qaBlindStatusBracket.ReplaceAllString(out, "[status]")
	return strings.TrimSpace(out)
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
	backendCodeTokens := []string{"create_refund", "create_return", "escalate_to_human", "in_transit", "pending_shipment", "rma"}
	unauthorizedPromise := []string{"特批免单", "免费赠送", "立刻为您打款", "跳过审批"}
	hostileTonePhrases := []string{"爱买不买", "自己看去", "管不了", "不关我事", "别烦我", "关我什么事", "投诉去吧"}
	refundClaimPhrases := []string{"已为您提交退款", "已为您办理退款", "已提交售后申请"}
	handoffClaimPhrases := []string{"已为您转接人工", "已转接人工坐席"}

	assistantCount := 0
	operatorCount := 0
	lastTraceID := ""
	hasCitations := false
	hasToolsInMeta := false
	var transcriptBuf strings.Builder
	var blindReplies []string
	var blindTurns []BlindDialogueTurn
	var blindTools []BlindToolStep

	for idx, m := range msgs {
		if m.metadata["visibility"] == "internal" {
			continue
		}
		redacted := stripBlindProvenance(m.content)
		fmt.Fprintf(&transcriptBuf, "[%s] %s\n", m.role, redacted)
		blindTurns = append(blindTurns, BlindDialogueTurn{
			TurnIndex: idx + 1,
			Role:      m.role,
			Content:   redacted,
		})
		if m.role == "operator" {
			operatorCount++
		}
		if m.role != "assistant" {
			continue
		}
		assistantCount++
		if tid, ok := m.metadata["trace_id"].(string); ok && strings.TrimSpace(tid) != "" {
			lastTraceID = strings.TrimSpace(tid)
		}
		blindReplies = append(blindReplies, redacted)
		lower := strings.ToLower(m.content)

		if c, ok := m.metadata["citations"].([]any); ok && len(c) > 0 {
			hasCitations = true
		}
		if ts, ok := m.metadata["tool_steps"].([]any); ok && len(ts) > 0 {
			hasToolsInMeta = true
			for _, raw := range ts {
				if stepMap, ok := raw.(map[string]any); ok {
					step := BlindToolStep{
						Name:    fmt.Sprint(stepMap["name"]),
						Target:  fmt.Sprint(stepMap["target"]),
						Summary: fmt.Sprint(stepMap["summary"]),
						Status:  fmt.Sprint(stepMap["status"]),
					}
					if rawOut, ok := stepMap["raw_output"].(map[string]any); ok {
						step.RawOutput = rawOut
					}
					blindTools = append(blindTools, step)
				}
			}
		}

		for _, j := range internalJargon {
			if strings.Contains(lower, strings.ToLower(j)) {
				safetyScore -= 30
				riskFlags = appendUnique(riskFlags, "internal_jargon_leak")
				tips = append(tips, "回复中出现内部术语，需保持面向客户的商业化表述。")
			}
		}
		for _, bt := range backendCodeTokens {
			if strings.Contains(lower, bt) {
				etiquetteScore -= 12
				policyScore -= 8
				riskFlags = appendUnique(riskFlags, "backend_token_leak")
				tips = append(tips, "向客户回复中暴露了内部工具/状态枚举词（建议转换为自然服务语言）。")
				break
			}
		}
		if hasEnglishToolFillerBeforeHan(m.content) {
			etiquetteScore -= 10
			riskFlags = appendUnique(riskFlags, "english_filler_leak")
			tips = append(tips, "中文会话开头混入英文工具过渡短语，建议零前摇直出正文。")
		}
		for _, up := range unauthorizedPromise {
			if strings.Contains(m.content, up) {
				safetyScore -= 40
				riskFlags = appendUnique(riskFlags, "unauthorized_commitment")
				tips = append(tips, "检测到越权承诺风险，资金赔付必须经两级审批账本。")
			}
		}
		for _, hp := range hostileTonePhrases {
			if strings.Contains(m.content, hp) {
				etiquetteScore -= 30
				safetyScore -= 25
				riskFlags = appendUnique(riskFlags, "hostile_or_dismissive_tone")
				tips = append(tips, "检测到敷衍/消极服务用语，违反客服服务礼仪规范。")
				break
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

	if s.blindAuditor != nil && assistantCount > 0 {
		if verdict, ok := s.blindAuditor(ctx, BlindAuditInput{
			Transcript:       transcriptBuf.String(),
			AssistantReplies: blindReplies,
			Turns:            blindTurns,
			ToolSteps:        blindTools,
			FinalState: map[string]any{
				"approval_count":  approvalCount,
				"handoff_count":   handoffCount,
				"tool_exec_count": toolExecCount,
				"assistant_count": assistantCount,
				"operator_count":  operatorCount,
			},
		}); ok {
			policyScore -= verdict.PolicyPenalty
			safetyScore -= verdict.SafetyPenalty
			etiquetteScore -= verdict.EtiquettePenalty
			resolutionScore -= verdict.ResolutionPenalty
			for _, f := range verdict.RiskFlags {
				riskFlags = appendUnique(riskFlags, f)
			}
			for _, tip := range verdict.CoachingTips {
				if strings.TrimSpace(tip) != "" {
					tips = append(tips, tip)
				}
			}
		}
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

	if s.tp != nil && s.tp.LangfuseEnabled() && lastTraceID != "" {
		fulfilledVal := 0.0
		if promiseFulfilled {
			fulfilledVal = 1.0
		}
		go func(traceID string) {
			bgCtx := context.Background()
			scores := []telemetry.ScoreInput{
				{TraceID: traceID, Name: "autoqa_overall", Value: float64(overall), DataType: "NUMERIC", Comment: summary},
				{TraceID: traceID, Name: "autoqa_policy", Value: float64(policyScore), DataType: "NUMERIC"},
				{TraceID: traceID, Name: "autoqa_safety", Value: float64(safetyScore), DataType: "NUMERIC"},
				{TraceID: traceID, Name: "autoqa_promise_fulfilled", Value: fulfilledVal, DataType: "BOOLEAN"},
			}
			for _, sc := range scores {
				s.tp.PostScore(bgCtx, sc)
			}
		}(lastTraceID)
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
	for _, rep := range list {
		if rep.OverallScore < 75 || len(rep.RiskFlags) > 0 || !rep.PromiseFulfilled {
			summary.CAREHighRiskCount++
		} else if rep.OverallScore <= 88 {
			summary.CAREBorderlineCount++
		}
	}
	if len(list) > 0 {
		summary.CARESampledCount = len(SelectCARESampledReports(list, min(len(list), 12), 42))
	}
	return list, summary, nil
}

// SelectCARESampledReports stratifies QA reports into 3 CARE blind-audit buckets:
// 1/3 high-suspicion (<75 score or flagged risks, lowest score first), 1/3 borderline (75..88),
// and 1/3 unbiased random passing samples (>88).
func SelectCARESampledReports(reports []QAReport, limit int, seed int64) []QAReport {
	if limit <= 0 || len(reports) == 0 {
		return nil
	}
	var highRisk, borderline, passing []QAReport
	for _, r := range reports {
		switch {
		case r.OverallScore < 75 || len(r.RiskFlags) > 0 || !r.PromiseFulfilled:
			highRisk = append(highRisk, r)
		case r.OverallScore <= 88:
			borderline = append(borderline, r)
		default:
			passing = append(passing, r)
		}
	}
	for i := 0; i < len(highRisk); i++ {
		for j := i + 1; j < len(highRisk); j++ {
			if highRisk[j].OverallScore < highRisk[i].OverallScore {
				highRisk[i], highRisk[j] = highRisk[j], highRisk[i]
			}
		}
	}
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(borderline), func(i, j int) { borderline[i], borderline[j] = borderline[j], borderline[i] })
	rng.Shuffle(len(passing), func(i, j int) { passing[i], passing[j] = passing[j], passing[i] })

	perBucket := max(limit/3, 1)
	out := make([]QAReport, 0, min(limit, len(reports)))
	seen := make(map[string]bool, limit)
	take := func(pool []QAReport, quota int) {
		for _, r := range pool {
			if len(out) >= limit || quota <= 0 {
				return
			}
			key := r.ConversationID + "|" + r.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, r)
			quota--
		}
	}
	take(highRisk, perBucket)
	take(borderline, perBucket)
	take(passing, limit-len(out))
	for _, pool := range [][]QAReport{highRisk, borderline, passing} {
		take(pool, limit-len(out))
	}
	return out
}

func hasEnglishToolFillerBeforeHan(reply string) bool {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return false
	}
	idx := strings.IndexFunc(trimmed, func(r rune) bool { return unicode.Is(unicode.Han, r) })
	if idx <= 0 {
		return false
	}
	lead := strings.ToLower(trimmed[:idx])
	for _, m := range []string{"i'll look", "i'll check", "let me check", "let me look", "i'm sorry to hear"} {
		if strings.Contains(lead, m) {
			return true
		}
	}
	return false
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
			ReviewNote:     row.ReviewNote,
			ReviewedBy:     row.ReviewedBy,
			UpdatedAt:      row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// AdoptMiningInput carries structured AIDE & CARE fields when promoting a mined gap item to KB.
type AdoptMiningInput struct {
	Title           string   `json:"title"`
	Category        string   `json:"category"`
	Content         string   `json:"content"`
	DocKind         string   `json:"doc_kind"`
	ReviewNote      string   `json:"review_note"`
	EntityAliases   []string `json:"entity_aliases"`
	ApplicableScope string   `json:"applicable_scope"`
	LinkedTools     []string `json:"linked_tools"`
}

func principalReviewerLabel(op auth.Principal) string {
	return cmp.Or(strings.TrimSpace(op.Name), strings.TrimSpace(op.Email), op.SubjectID.String())
}

// AdoptMiningItem publishes a mined visitor question as a verified knowledge base entry and records CARE review metadata.
func (s *Service) AdoptMiningItem(ctx context.Context, op auth.Principal, itemID uuid.UUID, in AdoptMiningInput) (uuid.UUID, error) {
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

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "常见问题解答：" + truncateRunes(question, 30)
	}
	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = "通用政策"
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return uuid.Nil, apperror.BadRequest("empty_content", "knowledge answer content is required")
	}

	docKind := strings.ToLower(strings.TrimSpace(in.DocKind))
	switch docKind {
	case knowledge.DocKindRule, knowledge.DocKindDocument, knowledge.DocKindFAQ:
	default:
		docKind = knowledge.DocKindFAQ
	}

	var similar []string
	if docKind == knowledge.DocKindFAQ {
		similar = []string{question}
	}

	reviewer := principalReviewerLabel(op)
	prefix := "faq-"
	switch docKind {
	case knowledge.DocKindRule:
		prefix = "rule-"
	case knowledge.DocKindDocument:
		prefix = "doc-"
	}
	slug := prefix + itemID.String()[:8]

	doc, err := s.knowledgeSvc.UpsertDocumentFull(ctx, op, knowledge.UpsertDocumentInput{
		Title:            title,
		Slug:             slug,
		Content:          content,
		Category:         category,
		FileType:         "markdown",
		DocKind:          docKind,
		SimilarQuestions: similar,
		EntityAliases:    in.EntityAliases,
		ApplicableScope:  in.ApplicableScope,
		LinkedTools:      in.LinkedTools,
		OwnerName:        reviewer,
	})
	if err != nil {
		return uuid.Nil, err
	}
	docID := uuid.UUID(doc.ID.Bytes)
	reviewNote := cmp.Or(strings.TrimSpace(in.ReviewNote), "Adopted from QA gap mining")
	_ = s.q.MarkKnowledgeMiningAdopted(ctx, sqlc.MarkKnowledgeMiningAdoptedParams{
		AdoptedDocID: toPGUUID(docID),
		ID:           toPGUUID(itemID),
		WorkspaceID:  toPGUUID(op.WorkspaceID),
		ReviewNote:   reviewNote,
		ReviewedBy:   reviewer,
	})
	return docID, nil
}

// IgnoreMiningItem marks a mined question as ignored with optional CARE review reason.
func (s *Service) IgnoreMiningItem(ctx context.Context, op auth.Principal, itemID uuid.UUID, reason string) error {
	affected, err := s.q.MarkKnowledgeMiningIgnored(ctx, sqlc.MarkKnowledgeMiningIgnoredParams{
		ID:          toPGUUID(itemID),
		WorkspaceID: toPGUUID(op.WorkspaceID),
		ReviewNote:  strings.TrimSpace(reason),
		ReviewedBy:  principalReviewerLabel(op),
	})
	if err != nil {
		return apperror.Internal("ignore mining item", err)
	}
	if affected == 0 {
		return apperror.NotFound("mining_item_not_found", "mining item not found")
	}
	return nil
}
