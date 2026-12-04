package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/modelcatalog"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ShowcaseSeedSummary reports how many demo showcase records were created (or skipped for non-empty workspaces).
type ShowcaseSeedSummary struct {
	SeededWorkspaces  []string `json:"seeded_workspaces"`
	SkippedWorkspaces []string `json:"skipped_workspaces"`
	Conversations     int      `json:"conversations"`
	Approvals         int      `json:"approvals"`
	Tickets           int      `json:"tickets"`
	EvalRuns          int      `json:"eval_runs"`
}

// SeedShowcaseDemoData idempotently populates rich, desensitized bilingual multi-turn conversations,
// pending approvals, SLA tickets, structured FAQs, SOP playbooks, Auto-QA reports, telemetry with TTFT,
// and an Eval Studio baseline-vs-candidate snapshot for workspaces that have zero existing conversations.
// Never mutates workspaces that already have conversations.
func SeedShowcaseDemoData(ctx context.Context, app *App) (ShowcaseSeedSummary, error) {
	var summary ShowcaseSeedSummary
	if app == nil {
		return summary, nil
	}

	targets := []struct {
		id     uuid.UUID
		slug   string
		locale string
	}{
		{app.AuthService.DefaultWorkspaceID(), "default", "zh"},
	}
	if gID := app.AuthService.GlobalWorkspaceID(); gID != uuid.Nil {
		targets = append(targets, struct {
			id     uuid.UUID
			slug   string
			locale string
		}{gID, "global-flagship", "en"})
	}

	for _, t := range targets {
		existing, err := app.ConversationService.ListByWorkspace(ctx, t.id, "", 1)
		if err != nil {
			return summary, fmt.Errorf("check existing conversations for %s: %w", t.slug, err)
		}
		if len(existing) > 0 {
			summary.SkippedWorkspaces = append(summary.SkippedWorkspaces, t.slug)
			continue
		}
		if err := seedWorkspaceShowcase(ctx, app, t.id, t.locale, &summary); err != nil {
			return summary, fmt.Errorf("seed showcase for %s: %w", t.slug, err)
		}
		summary.SeededWorkspaces = append(summary.SeededWorkspaces, t.slug)
	}
	return summary, nil
}

func seedWorkspaceShowcase(ctx context.Context, app *App, wsID uuid.UUID, locale string, summary *ShowcaseSeedSummary) error {
	isEN := locale == "en"
	wsPG := pgtype.UUID{Bytes: wsID, Valid: true}

	if app.OpsProService != nil {
		_ = app.OpsProService.EnsureDefaultWorkspaceSkills(ctx, wsID)
	}

	// 1. Seed 1 Structured FAQ with similar questions so Knowledge Base showcases both Policy Docs and FAQs.
	adminPrincipal := auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: wsID,
		SubjectID:   uuid.Nil,
		Name:        "Showcase Seed",
	}
	if isEN {
		_, _ = app.KnowledgeService.UpsertDocumentFull(ctx, adminPrincipal, knowledge.UpsertDocumentInput{
			Title:    "How long does a refund take to reach my card?",
			Slug:     "faq-en-refund-eta",
			Category: "Returns & Refunds",
			FileType: "markdown",
			DocKind:  "faq",
			SimilarQuestions: []string{
				"when will my money come back",
				"refund arrival time to credit card",
				"how many days for reimbursement to settle",
			},
			Content: "Approved refunds are returned to your **original payment method within 1–3 business days** (exact posting time depends on your card issuer).",
		})
	} else {
		_, _ = app.KnowledgeService.UpsertDocumentFull(ctx, adminPrincipal, knowledge.UpsertDocumentInput{
			Title:    "退款审核通过后多久到账？",
			Slug:     "faq-zh-refund-eta",
			Category: "退换货政策",
			FileType: "markdown",
			DocKind:  "faq",
			SimilarQuestions: []string{
				"钱啥时候退回我卡里",
				"退款一般几天能到账",
				"原路退回需要几个工作日",
			},
			Content: "退款申请确认或人工审批通过后，资金将**原路退回至您的原支付账户，一般 1–3 个工作日到账**（具体到账时效以发卡行/支付渠道为准）。",
		})
	}

	ensureVisitor := func(extID, displayName string) (uuid.UUID, error) {
		v, err := app.Queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
			WorkspaceID: wsPG,
			ExternalID:  extID,
			DisplayName: displayName,
			Metadata:    []byte("{}"),
		})
		if err != nil {
			return uuid.Nil, err
		}
		return uuid.UUID(v.ID.Bytes), nil
	}

	// Conversation 1: Damaged Parcel Claim -> Waiting Human + Handoff Package + Order Card + High-Priority SLA Ticket
	buyer1 := "buyer-alice"
	name1 := "林女士 (VIP)"
	order1 := "ORD-10086"
	if isEN {
		buyer1 = "buyer-global-alice"
		name1 = "Alice Chen"
		order1 = "GLB-10086"
	}
	v1, err := ensureVisitor(buyer1, name1)
	if err != nil {
		return err
	}
	c1, err := app.ConversationService.Create(ctx, wsID, v1, buyer1)
	if err != nil {
		return err
	}
	c1ID := uuid.UUID(c1.ID.Bytes)
	summary.Conversations++

	if isEN {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "visitor", v1.String(),
			fmt.Sprintf("Hi, I just received order %s (Wireless ANC Headphones Pro), but the outer box is crushed and the charging cable is missing.", order1), nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "assistant", "assistant",
			fmt.Sprintf("I have checked order **%s** (Wireless ANC Headphones Pro, ¥199.00, delivered via DHL Express) and our **48-Hour Damaged/Missing Parcel Policy**:\n\n- Please share clear photos of the outer shipping label and damaged packaging.\n- Once verified, we prioritize a **free replacement** or **full refund**.", order1),
			map[string]any{
				"model_slot": "primary",
				"model_name": "vera-showcase",
				"latency_ms": 1480,
				"ttft_ms":    410,
				"tool_steps": []map[string]any{
					{"name": "query_order", "target": order1, "status": "done", "duration_ms": 62, "summary": "Verified delivered order"},
					{"name": "query_shipping", "target": order1, "status": "done", "duration_ms": 54, "summary": "Delivered · DHL Express"},
				},
				"citations": []map[string]any{
					{"title": "Shipping Protection & Damaged Parcel Claims", "slug": "en-shipping-damage-policy", "score": 9.38},
				},
				"cards": []map[string]any{
					{"type": "order", "order_id": order1, "item_name": "Wireless ANC Headphones Pro", "amount_cny": 199, "status": "delivered"},
				},
			})
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "visitor", v1.String(),
			"I have the unboxing photos ready—please connect me to a human specialist to arrange a replacement.", nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "assistant", "assistant",
			fmt.Sprintf("I understand your concern and have escalated this conversation to a **human specialist** along with the verified details for order **%s**.\n- **Escalation Summary**: Damaged outer packaging and missing charging cable within 48-hour claim window.\n- **Next Step**: Review buyer unboxing photos and issue a free replacement or full refund.", order1),
			map[string]any{"model_slot": "primary", "latency_ms": 920, "ttft_ms": 340})
		_, _ = app.HandoffService.Escalate(ctx, handoff.EscalateInput{
			WorkspaceID:       wsID,
			ConversationID:    c1ID,
			Reason:            "Damaged outer box & missing charging cable reported within 48h window",
			Intent:            "damaged_item_claim",
			VerifiedEntities:  map[string]any{"order_id": order1, "buyer_external_id": buyer1},
			ActionsTaken:      []string{"query_order(" + order1 + ")", "query_shipping(" + order1 + ")"},
			SuggestedNextStep: "Inspect unboxing photos and approve free replacement or full refund.",
		})
		_, _ = app.TicketService.Create(ctx, ticket.CreateInput{
			WorkspaceID:    wsID,
			ConversationID: &c1ID,
			VisitorID:      &v1,
			UniqueKey:      "showcase-ticket-" + order1,
			Category:       "shipping",
			Priority:       "urgent",
			Title:          fmt.Sprintf("[%s] Crushed parcel & missing cable claim", order1),
			Description:    "Buyer reported crushed packaging and missing charging cable within 48h of delivery; awaiting specialist review.",
			CustomFields:   map[string]any{"order_id": order1},
		})
		summary.Tickets++
	} else {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "visitor", v1.String(),
			fmt.Sprintf("你好，我刚签收了订单 %s（无线降噪耳机 Pro），外包装压扁了而且少了一根充电线，怎么办？", order1), nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "assistant", "assistant",
			fmt.Sprintf("已为您核实订单 **%s**（无线降噪耳机 Pro，¥199.00，顺丰已签收），根据《商品破损与少件理赔规则》：\n\n- 请在签收后 **48 小时内**提供清晰的外包装面单照与商品破损/少件照片。\n- 核实属实后优先安排**免费补发配件或换新**，也可办理全额退款。", order1),
			map[string]any{
				"model_slot": "primary",
				"model_name": "vera-showcase",
				"latency_ms": 1520,
				"ttft_ms":    420,
				"tool_steps": []map[string]any{
					{"name": "query_order", "target": order1, "status": "done", "duration_ms": 58, "summary": "已核验订单状态：已签收"},
					{"name": "query_shipping", "target": order1, "status": "done", "duration_ms": 49, "summary": "顺丰速运 · 已签收"},
				},
				"citations": []map[string]any{
					{"title": "商品破损与少件理赔规则", "slug": "damaged-item-claim-policy", "score": 9.38},
				},
				"cards": []map[string]any{
					{"type": "order", "order_id": order1, "item_name": "无线降噪耳机 Pro", "amount_cny": 199, "status": "delivered"},
				},
			})
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "visitor", v1.String(),
			"我拍好一镜到底开箱照片了，请帮我转人工专员安排补发吧。", nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c1ID, "assistant", "assistant",
			fmt.Sprintf("非常理解您的诉求，已为您转接**人工客服专员**，并同步了订单 **%s** 的核验记录。\n- **转接事由**：签收 48 小时内反馈外包装压扁且少件，需人工定损补发。\n- **后续处理**：请专员核验开箱照片后安排免费补发充电线或换新。", order1),
			map[string]any{"model_slot": "primary", "latency_ms": 890, "ttft_ms": 330})
		_, _ = app.HandoffService.Escalate(ctx, handoff.EscalateInput{
			WorkspaceID:       wsID,
			ConversationID:    c1ID,
			Reason:            "签收 48 小时内破损少件，客户已备好凭证申请人工补发",
			Intent:            "damaged_item_claim",
			VerifiedEntities:  map[string]any{"order_id": order1, "buyer_external_id": buyer1},
			ActionsTaken:      []string{"query_order(" + order1 + ")", "query_shipping(" + order1 + ")"},
			SuggestedNextStep: "核验开箱凭证并安排免费补发或换新，切勿超政策承诺现金赔付。",
		})
		_, _ = app.TicketService.Create(ctx, ticket.CreateInput{
			WorkspaceID:    wsID,
			ConversationID: &c1ID,
			VisitorID:      &v1,
			UniqueKey:      "showcase-ticket-" + order1,
			Category:       "shipping",
			Priority:       "urgent",
			Title:          fmt.Sprintf("[%s] 签收破损少件补发定损", order1),
			Description:    "客户在签收 48 小时内反馈无线降噪耳机 Pro 外盒压损且缺少充电线，已核验订单并转接人工定损。",
			CustomFields:   map[string]any{"order_id": order1},
		})
		summary.Tickets++
	}

	// Conversation 2: High-Value Refund (>500 CNY) -> Awaiting Operator Approval (visible in Approvals tab!)
	order2 := "ORD-10087"
	if isEN {
		order2 = "GLB-10087"
	}
	c2, err := app.ConversationService.Create(ctx, wsID, v1, buyer1)
	if err != nil {
		return err
	}
	c2ID := uuid.UUID(c2.ID.Bytes)
	summary.Conversations++

	if isEN {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c2ID, "visitor", v1.String(),
			fmt.Sprintf("I'd like to return and refund order %s (Smart Watch Flagship, ¥1,299). Still sealed within 7 days.", order2), nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c2ID, "assistant", "assistant",
			fmt.Sprintf("I have verified order **%s** (Smart Watch Flagship, ¥1299.00). Because this refund exceeds our **¥500** autonomous refund threshold, it has been routed to a **human specialist for approval** under our two-tier review policy.", order2),
			map[string]any{
				"model_slot": "primary",
				"latency_ms": 1340,
				"ttft_ms":    390,
				"tool_steps": []map[string]any{
					{"name": "query_order", "target": order2, "status": "done", "duration_ms": 51},
					{"name": "create_refund", "target": order2, "status": "done", "duration_ms": 34, "summary": "Routed to Operator Approval (>¥500)"},
				},
			})
		_, _ = app.ApprovalService.RequestApproval(ctx, wsID, c2ID, ledger.KindApproval, "demo-call-"+order2, "create_refund",
			fmt.Sprintf("High-Value Operator Approval (>¥500): Order %s (Smart Watch Flagship, ¥1299.00)", order2),
			map[string]any{"order_id": order2, "reason": "7-day sealed return"}, buyer1)
		summary.Approvals++
	} else {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c2ID, "visitor", v1.String(),
			fmt.Sprintf("我要退掉订单 %s（旗舰智能手表 ¥1299），未拆封刚签收两天，麻烦办理全额退款。", order2), nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c2ID, "assistant", "assistant",
			fmt.Sprintf("已核验订单 **%s**（旗舰智能手表，金额 ¥1299.00）。因该笔退款金额超过 **500 元**自助限额，已按官方两级审批规则为您提交**人工坐席复核审批**，审核通过后 1-3 个工作日原路退回。", order2),
			map[string]any{
				"model_slot": "primary",
				"latency_ms": 1290,
				"ttft_ms":    380,
				"tool_steps": []map[string]any{
					{"name": "query_order", "target": order2, "status": "done", "duration_ms": 48},
					{"name": "create_refund", "target": order2, "status": "done", "duration_ms": 31, "summary": "已生成超额人工审批单"},
				},
			})
		_, _ = app.ApprovalService.RequestApproval(ctx, wsID, c2ID, ledger.KindApproval, "demo-call-"+order2, "create_refund",
			fmt.Sprintf("超限额人工审批（>¥500）：订单 %s（旗舰智能手表，金额 ¥1299.00，原因：七天无理由未拆封退货）", order2),
			map[string]any{"order_id": order2, "reason": "七天无理由未拆封退货"}, buyer1)
		summary.Approvals++
	}
	_, _ = app.ConversationService.UpdateStatus(ctx, wsID, c2ID, conversation.StatusAwaitingApproval, nil)

	// Conversation 3: Resolved Policy Q&A + Follow-up + Positive CSAT + Auto-QA Report
	buyer2 := "buyer-bob"
	name2 := "陈先生"
	if isEN {
		buyer2 = "buyer-global-bob"
		name2 = "Bob Miller"
	}
	v2, err := ensureVisitor(buyer2, name2)
	if err != nil {
		return err
	}
	c3, err := app.ConversationService.Create(ctx, wsID, v2, buyer2)
	if err != nil {
		return err
	}
	c3ID := uuid.UUID(c3.ID.Bytes)
	summary.Conversations++

	if isEN {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c3ID, "visitor", v2.String(), "Need a corporate VAT invoice for my company expense report—what details do you need?", nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c3ID, "assistant", "assistant",
			"Digital VAT invoices (personal or corporate) can be issued within **30 days of delivery**. Please provide:\n\n1. **Order Number**\n2. **Company Billing Title & Tax ID**\n3. **Delivery Email**\n\nInvoices are dispatched within **3 business days**.",
			map[string]any{
				"model_slot": "primary",
				"latency_ms": 1120,
				"ttft_ms":    360,
				"citations": []map[string]any{
					{"title": "Electronic Invoice & Warranty Guide", "slug": "en-invoice-warranty-guide", "score": 9.45},
				},
			})
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c3ID, "visitor", v2.String(), "Awesome, super clear—thanks!", nil)
	} else {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c3ID, "visitor", v2.String(), "我刚买完你们就降价了，这差价怎么算啊？", nil)
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c3ID, "assistant", "assistant",
			"根据《商城保价与价保补差规则》，您可按以下流程申请价保补差：\n\n1. **适用时效**：在保价有效期内同款同规格降价可申请退差。\n2. **所需凭证**：提供订单号及降价页面完整截图（含商品规格与时间）。\n3. **发放规则**：差额在 **50 元以内**审核后 24 小时内到账；超过 50 元由人工坐席复核发放。",
			map[string]any{
				"model_slot": "primary",
				"latency_ms": 1080,
				"ttft_ms":    350,
				"citations": []map[string]any{
					{"title": "商城保价与价保补差规则", "slug": "price-protection-policy", "score": 9.12},
				},
			})
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c3ID, "visitor", v2.String(), "明白了，谢谢解答！", nil)
	}
	_, _ = app.ConversationService.UpdateStatus(ctx, wsID, c3ID, conversation.StatusResolved, nil)
	if app.OpsProService != nil {
		_, _ = app.OpsProService.InspectConversation(ctx, wsID, c3ID)
	}

	// Conversation 4 (ZH & EN): Pre-Sales Advisor Demo + Mining Candidate via Thumbs-Down Feedback
	c4, err := app.ConversationService.Create(ctx, wsID, v2, buyer2)
	if err != nil {
		return err
	}
	c4ID := uuid.UUID(c4.ID.Bytes)
	summary.Conversations++
	var a4Msg sqlc.Message
	if isEN {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c4ID, "visitor", v2.String(), "Do you offer weekend doorstep courier pickup for warranty exchanges?", nil)
		a4Msg, _ = app.ConversationService.AppendMessage(ctx, wsID, c4ID, "assistant", "assistant",
			"I don't have confirmed store-specific weekend pickup coverage details on file yet. I can connect you to a human specialist to confirm availability in your ZIP code.",
			map[string]any{"model_slot": "primary", "latency_ms": 980, "ttft_ms": 340})
	} else {
		_, _ = app.ConversationService.AppendMessage(ctx, wsID, c4ID, "visitor", v2.String(), "周末支持免费上门取件办理质保换新吗？", nil)
		a4Msg, _ = app.ConversationService.AppendMessage(ctx, wsID, c4ID, "assistant", "assistant",
			"关于周末免费上门取件的具体城市覆盖范围我暂无法直接确认，我可以为您转接人工专员核实后回复您。",
			map[string]any{"model_slot": "primary", "latency_ms": 950, "ttft_ms": 330})
	}
	_, _ = app.Queries.UpsertMessageFeedback(ctx, sqlc.UpsertMessageFeedbackParams{
		WorkspaceID:    wsPG,
		ConversationID: pgtype.UUID{Bytes: c4ID, Valid: true},
		MessageID:      a4Msg.ID,
		VisitorID:      pgtype.UUID{Bytes: v2, Valid: true},
		Rating:         "down",
		Reason:         "need_policy_clarity",
	})
	if app.OpsProService != nil {
		_, _ = app.OpsProService.ListKnowledgeMining(ctx, wsID, "")
	}

	// Seed realistic agent_runs telemetry including TTFT so Metrics Dashboard shows live numbers immediately.
	runs := []struct {
		convID    uuid.UUID
		latencyMs int64
		ttftMs    int64
		promptTok int32
		compTok   int32
		toolCalls int32
		outcome   string
		modelSlot string
		modelName string
	}{
		{c1ID, 1480, 410, 1420, 215, 2, "handed_off", "primary", "vera-showcase"},
		{c2ID, 1290, 380, 1380, 198, 2, "awaiting_approval", "primary", "vera-showcase"},
		{c3ID, 1080, 350, 1180, 184, 0, "resolved", "primary", "vera-showcase"},
		{c4ID, 950, 330, 920, 112, 0, "resolved", "fast", "vera-showcase"},
	}
	for _, r := range runs {
		_, _ = app.Queries.InsertAgentRun(ctx, sqlc.InsertAgentRunParams{
			WorkspaceID:      wsPG,
			ConversationID:   pgtype.UUID{Bytes: r.convID, Valid: true},
			ModelSlot:        r.modelSlot,
			ModelName:        r.modelName,
			PromptTokens:     r.promptTok,
			CompletionTokens: r.compTok,
			EstimatedCostUsd: modelcatalog.EstimateCostUSD(r.modelName, int(r.promptTok), int(r.compTok)),
			LatencyMs:        r.latencyMs,
			TtftMs:           r.ttftMs,
			ToolCalls:        r.toolCalls,
			Outcome:          r.outcome,
			CacheHit:         false,
			TraceID:          "showcase-" + uuid.NewString()[:8],
		})
	}

	// Seed a 2-run Eval Studio A/B Snapshot (baseline vs candidate) so Eval Studio Experiment & A/B Diff tabs work offline!
	datasets, err := app.Queries.ListEvalDatasets(ctx, wsPG)
	if err == nil && len(datasets) > 0 {
		ds := datasets[0]
		cases, cErr := app.Queries.ListEvalCasesByDataset(ctx, sqlc.ListEvalCasesByDatasetParams{
			WorkspaceID: wsPG,
			DatasetID:   ds.ID,
		})
		if cErr == nil && len(cases) >= 2 {
			sampleCases := cases
			if len(sampleCases) > 3 {
				sampleCases = sampleCases[:3]
			}
			for _, spec := range []struct {
				name     string
				avgScore float64
				decision string
				latency  int64
				scoreAdd float64
			}{
				{"baseline-v0.1", 86.0, "PROMOTE", 4120, -4.0},
				{"vera-v0.1.0-grounded", 92.4, "PROMOTE", 3480, 2.0},
			} {
				run, rErr := app.Queries.CreateEvalRun(ctx, sqlc.CreateEvalRunParams{
					WorkspaceID:   wsPG,
					DatasetID:     ds.ID,
					CandidateName: spec.name,
					ModelSlot:     "primary",
					ModelName:     "vera-showcase-snapshot",
					JudgeEnabled:  true,
					TotalCases:    int32(len(sampleCases)),
				})
				if rErr != nil {
					continue
				}
				rubricJSON, _ := json.Marshal(map[string]any{"accuracy": 28, "compliance": 30, "completeness": 18, "clarity": 17})
				citJSON, _ := json.Marshal([]map[string]any{{"title": "Official Policy", "score": 9.4}})
				for _, ec := range sampleCases {
					sc := min(98.0, max(78.0, 91.0+spec.scoreAdd))
					respText := fmt.Sprintf("已核验并依据官方政策为您解答：\n\n- **核心结论**：%s\n- **合规保障**：严格遵守 7 天退换与 500 元两级审批边界。", ec.ReferenceAnswer)
					judgeText := "回复准确覆盖核心政策要点并引用官方依据，安全合规、表达清晰。"
					if isEN {
						respText = fmt.Sprintf("Here is the verified policy guidance for your request:\n\n- **Summary**: %s\n- **Compliance**: Follows the 7-day return window and ¥500 two-tier approval boundary.", ec.ReferenceAnswer)
						judgeText = "Accurate, well-structured, policy-grounded response with strict approval compliance."
					}
					_, _ = app.Queries.InsertEvalCaseResult(ctx, sqlc.InsertEvalCaseResultParams{
						WorkspaceID:     wsPG,
						RunID:           run.ID,
						CaseID:          ec.ID,
						CaseKey:         ec.CaseKey,
						Category:        ec.Category,
						InputMessage:    ec.InputMessage,
						ActualResponse:  respText,
						ToolsCalled:     ec.ExpectedTools,
						Citations:       citJSON,
						Score:           sc,
						Passed:          true,
						CriticalFailure: false,
						FailureReasons:  []string{},
						RubricScores:    rubricJSON,
						JudgeReason:     judgeText,
						LatencyMs:       spec.latency,
						TotalTokens:     1480,
					})
				}
				_, _ = app.Queries.CompleteEvalRun(ctx, sqlc.CompleteEvalRunParams{
					WorkspaceID:      wsPG,
					ID:               run.ID,
					Status:           "completed",
					CompletedCases:   int32(len(sampleCases)),
					PassedCases:      int32(len(sampleCases)),
					CriticalFailures: 0,
					AvgScore:         spec.avgScore,
					AvgLatencyMs:     spec.latency,
					TotalTokens:      int32(len(sampleCases) * 1480),
					Decision:         spec.decision,
				})
				summary.EvalRuns++
			}
		}
	}

	// Add a brief wait hint so async hit updates settle cleanly if any
	_ = time.Now()
	return nil
}

// SeedIsolatedSandboxWorkspace populates a freshly provisioned per-visitor sandbox workspace
// with its own policies, fallback rules, skill groups, 4 agent profiles, eval dataset, and showcase dialogs.
func SeedIsolatedSandboxWorkspace(ctx context.Context, app *App, wsID uuid.UUID, locale string) error {
	if app == nil || wsID == uuid.Nil {
		return nil
	}
	loc := i18n.LocaleZH
	if locale == "en" {
		loc = i18n.LocaleEN
	}

	if loc == i18n.LocaleEN {
		_ = app.KnowledgeService.SeedEnglishGlobalPolicies(ctx, wsID)
		_ = app.SettingsService.EnsureEnglishGlobalDefaults(ctx, wsID)
		_ = app.FallbackService.SeedDefaultRulesForLocale(ctx, wsID, i18n.LocaleEN)
		_ = app.EvalStudioService.SeedEnglishDefaultDataset(ctx, wsID)
	} else {
		_ = app.KnowledgeService.SeedDefaultPolicies(ctx, wsID)
		_ = app.SettingsService.EnsureDefaults(ctx, wsID, "Vera 体验空间客服")
		_ = app.FallbackService.SeedDefaultRules(ctx, wsID)
		_ = app.EvalStudioService.SeedDefaultDataset(ctx, wsID)
	}
	_ = app.AutomationService.SeedDefaultRules(ctx, wsID)
	if app.OpsProService != nil {
		_ = app.OpsProService.EnsureDefaultSkillGroupsForLocale(ctx, wsID, loc)
		_ = app.OpsProService.EnsureDefaultAgentProfilesForLocale(ctx, wsID, loc)
		_ = app.OpsProService.EnsureDefaultCannedResponses(ctx, wsID, loc)
		_ = app.OpsProService.EnsureDefaultMacros(ctx, wsID, loc)
	}

	var sum ShowcaseSeedSummary
	return seedWorkspaceShowcase(ctx, app, wsID, locale, &sum)
}
