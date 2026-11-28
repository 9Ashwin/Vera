package opspro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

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
