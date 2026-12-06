package boot_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPlatformSuiteEndToEndIntegration(t *testing.T) {
	var llmCalls atomic.Int32
	var forceReplayRefundTool atomic.Bool

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			body := string(b)

			var reqMap struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(b, &reqMap)

			var callIdx int32
			if reqMap.Stream {
				callIdx = llmCalls.Add(1)
			}
			reply := "自签收次日起7天内商品完好即可申请无理由退货，运费险最高赔付首重15元。"

			// Optional tool-calling sequence for Safe Mock Replay verification.
			if forceReplayRefundTool.Load() && !strings.Contains(body, "sim-refund-1") {
				var resp map[string]any
				if strings.Contains(body, `"role":"tool"`) || strings.Contains(body, "tool_data_") {
					resp = map[string]any{
						"id": "chatcmpl-replay-final",
						"choices": []map[string]any{{
							"index": 0,
							"message": map[string]any{
								"role":    "assistant",
								"content": "已模拟提交订单 ORD-20260401001 的退货退款核验。",
							},
							"finish_reason": "stop",
						}},
					}
				} else {
					resp = map[string]any{
						"id": "chatcmpl-replay-tc",
						"choices": []map[string]any{{
							"index": 0,
							"message": map[string]any{
								"role": "assistant",
								"tool_calls": []map[string]any{{
									"id":   "call_replay_refund_1",
									"type": "function",
									"function": map[string]any{
										"name":      "create_refund",
										"arguments": `{"order_id":"ORD-20260401001","reason":"damaged"}`,
									},
								}},
							},
							"finish_reason": "tool_calls",
						}},
					}
				}
				return mockOpenAIHTTPResponse(reqMap.Stream, resp), nil
			}

			_ = callIdx
			return mockOpenAIHTTPResponse(reqMap.Stream, map[string]any{
				"id": "chatcmpl-suite",
				"choices": []map[string]any{{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": reply,
					},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{
					"prompt_tokens":     120,
					"completion_tokens": 45,
					"total_tokens":      165,
				},
			}), nil
		}),
	}

	app := bootTestApp(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginTestAdmin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}
	wsID := app.AuthService.DefaultWorkspaceID()
	wsPG := pgtype.UUID{Bytes: wsID, Valid: true}

	// Capture original workspace settings cleanly and restore via t.Cleanup before app.Close runs.
	origRaw, err := app.SettingsService.GetRaw(t.Context(), wsID)
	if err != nil {
		t.Fatalf("load original settings: %v", err)
	}
	t.Cleanup(func() {
		_, _ = app.Queries.UpsertWorkspaceSettings(context.Background(), sqlc.UpsertWorkspaceSettingsParams{
			WorkspaceID:            wsPG,
			BrandName:              origRaw.BrandName,
			PrimaryColor:           origRaw.PrimaryColor,
			WelcomeMessage:         origRaw.WelcomeMessage,
			QuickPrompts:           origRaw.QuickPrompts,
			RefundAutoLimitCny:     origRaw.RefundAutoLimitCny,
			SystemPrompt:           origRaw.SystemPrompt,
			PrimaryModel:           origRaw.PrimaryModel,
			VisionModel:            origRaw.VisionModel,
			EmbeddingModel:         origRaw.EmbeddingModel,
			LlmBaseUrl:             origRaw.LlmBaseUrl,
			LlmApiKey:              origRaw.LlmApiKey,
			WidgetEnabled:          origRaw.WidgetEnabled,
			WidgetPosition:         origRaw.WidgetPosition,
			McpServers:             origRaw.McpServers,
			BotAvatarUrl:           origRaw.BotAvatarUrl,
			WorkingHoursEnabled:    origRaw.WorkingHoursEnabled,
			WorkingTimezone:        origRaw.WorkingTimezone,
			WorkingHours:           origRaw.WorkingHours,
			OffHoursMessage:        origRaw.OffHoursMessage,
			AutoAssignEnabled:      origRaw.AutoAssignEnabled,
			PiiMaskingEnabled:      origRaw.PiiMaskingEnabled,
			SensitiveWords:         origRaw.SensitiveWords,
			ApprovalTimeoutMinutes: origRaw.ApprovalTimeoutMinutes,
			SemanticCacheEnabled:   origRaw.SemanticCacheEnabled,
			DailyTokenQuota:        origRaw.DailyTokenQuota,
			VisitorDailyTurnQuota:  origRaw.VisitorDailyTurnQuota,
		})
	})

	adminPrincipal := auth.Principal{
		WorkspaceID: wsID,
		SubjectID:   uuid.New(),
		Role:        auth.RoleAdmin,
		Kind:        auth.PrincipalOperator,
	}

	// --- 1. Settings Partial Update + kb_generation Bump on Prompt Change ---
	origDTO, err := app.SettingsService.Get(t.Context(), wsID)
	if err != nil {
		t.Fatalf("Get settings: %v", err)
	}
	boolTrue := true
	timeout15 := 15
	rules := []settings.SensitiveWordRule{{Word: "线下微信", Action: "mask"}}
	updatedDTO, err := app.SettingsService.Update(t.Context(), adminPrincipal, settings.UpdateInput{
		BrandName:              origDTO.BrandName,
		PrimaryColor:           origDTO.PrimaryColor,
		WelcomeMessage:         origDTO.WelcomeMessage,
		QuickPrompts:           origDTO.QuickPrompts,
		RefundAutoLimitCNY:     origDTO.RefundAutoLimitCNY,
		SystemPrompt:           origDTO.SystemPrompt + "\nStrict check enabled.",
		PrimaryModel:           origDTO.PrimaryModel,
		VisionModel:            origDTO.VisionModel,
		LLMBaseURL:             origDTO.LLMBaseURL,
		WidgetEnabled:          origDTO.WidgetEnabled,
		WidgetPosition:         origDTO.WidgetPosition,
		BotAvatarURL:           origDTO.BotAvatarURL,
		MCPServers:             origDTO.MCPServers,
		WorkingHoursEnabled:    origDTO.WorkingHoursEnabled,
		WorkingTimezone:        origDTO.WorkingTimezone,
		WorkingHours:           origDTO.WorkingHours,
		OffHoursMessage:        origDTO.OffHoursMessage,
		AutoAssignEnabled:      origDTO.AutoAssignEnabled,
		PIIMaskingEnabled:      &boolTrue,
		SensitiveWords:         &rules,
		ApprovalTimeoutMinutes: &timeout15,
		SemanticCacheEnabled:   &boolTrue,
	})
	if err != nil {
		t.Fatalf("Settings Update 1: %v", err)
	}
	if updatedDTO.KBGeneration <= origDTO.KBGeneration {
		t.Fatalf("expected kb_generation to bump on SystemPrompt change: got %d -> %d", origDTO.KBGeneration, updatedDTO.KBGeneration)
	}
	// Second partial update omitting SensitiveWords/Timeout must preserve them.
	partialDTO, err := app.SettingsService.Update(t.Context(), adminPrincipal, settings.UpdateInput{
		BrandName:          origDTO.BrandName,
		PrimaryColor:       origDTO.PrimaryColor,
		WelcomeMessage:     origDTO.WelcomeMessage,
		QuickPrompts:       origDTO.QuickPrompts,
		RefundAutoLimitCNY: origDTO.RefundAutoLimitCNY,
		SystemPrompt:       updatedDTO.SystemPrompt,
		PrimaryModel:       origDTO.PrimaryModel,
		VisionModel:        origDTO.VisionModel,
		LLMBaseURL:         origDTO.LLMBaseURL,
		WidgetEnabled:      origDTO.WidgetEnabled,
		WidgetPosition:     origDTO.WidgetPosition,
		BotAvatarURL:       origDTO.BotAvatarURL,
		MCPServers:         origDTO.MCPServers,
		WorkingHours:       origDTO.WorkingHours,
	})
	if err != nil {
		t.Fatalf("Settings Update 2: %v", err)
	}
	if len(partialDTO.SensitiveWords) != 1 || partialDTO.ApprovalTimeoutMinutes != 15 || !partialDTO.SemanticCacheEnabled {
		t.Fatalf("partial update wiped omitted guard/cache fields: %+v", partialDTO)
	}

	// --- 2. Scoped KB + FAQ Question-Only Hydration + Agentic KB Tools + Generation Bump ---
	faqSlug := "faq-p1-shipping-" + uuid.NewString()[:8]
	vipSlug := "vip-p1-secret-" + uuid.NewString()[:8]
	faqDoc, err := app.KnowledgeService.UpsertDocumentFull(t.Context(), adminPrincipal, knowledge.UpsertDocumentInput{
		Title:            "退货包运费赔付说明",
		Slug:             faqSlug,
		Content:          "确认收货前退货，运费险最高赔付首重15元。",
		Category:         "Returns & Refunds",
		DocKind:          "faq",
		SimilarQuestions: []string{"退货运费险赔多少钱"},
	})
	if err != nil {
		t.Fatalf("UpsertDocumentFull FAQ: %v", err)
	}
	vipDoc, err := app.KnowledgeService.UpsertDocumentFull(t.Context(), adminPrincipal, knowledge.UpsertDocumentInput{
		Title:    "VIP Secret Lounge Privileges",
		Slug:     vipSlug,
		Content:  "VIP members receive private concierge gifts.",
		Category: "VIP Lounge",
		DocKind:  "document",
	})
	if err != nil {
		t.Fatalf("UpsertDocumentFull VIP: %v", err)
	}
	t.Cleanup(func() {
		_ = app.KnowledgeService.DeleteDocument(context.Background(), adminPrincipal, uuid.UUID(faqDoc.ID.Bytes))
		_ = app.KnowledgeService.DeleteDocument(context.Background(), adminPrincipal, uuid.UUID(vipDoc.ID.Bytes))
	})

	scopedHits, err := app.KnowledgeService.SearchScoped(t.Context(), wsID, "退货包运费赔付", 4, []string{"Returns & Refunds"})
	if err != nil {
		t.Fatalf("SearchScoped: %v", err)
	}
	var sawFAQHydrated bool
	for _, h := range scopedHits {
		if h.Slug == vipSlug {
			t.Fatalf("SearchScoped leaked out-of-scope category VIP Lounge: %+v", h)
		}
		if h.Slug == faqSlug && strings.Contains(h.Content, "运费险最高赔付首重15元") {
			sawFAQHydrated = true
		}
	}
	if !sawFAQHydrated {
		t.Fatalf("expected hydrated FAQ answer for %q, got %+v", faqSlug, scopedHits)
	}

	// Verify read_document tool enforces TurnContext.KBCategories scope.
	var readDocTool assistant.Tool
	for _, bt := range app.AssistantEngine.BaseTools() {
		if bt.NameValue == "read_document" {
			readDocTool = bt
			break
		}
	}
	if readDocTool.NameValue == "" {
		t.Fatal("expected read_document tool registered on AssistantEngine")
	}
	scopedCtx := assistant.WithTurnContext(t.Context(), assistant.TurnContext{
		WorkspaceID:  wsID,
		KBCategories: []string{"Returns & Refunds"},
	})
	allowedRaw, err := readDocTool.Execute(scopedCtx, json.RawMessage(`{"slug":"`+faqSlug+`"}`))
	if err != nil {
		t.Fatalf("read_document allowed slug error: %v", err)
	}
	if allowedMap, _ := allowedRaw.(map[string]any); allowedMap["found"] != true {
		t.Fatalf("expected found=true for allowed slug, got %+v", allowedRaw)
	}
	deniedRaw, err := readDocTool.Execute(scopedCtx, json.RawMessage(`{"slug":"`+vipSlug+`"}`))
	if err != nil {
		t.Fatalf("read_document denied slug unexpected error: %v", err)
	}
	if deniedMap, _ := deniedRaw.(map[string]any); deniedMap["found"] != false {
		t.Fatalf("expected found=false for out-of-scope slug, got %+v", deniedRaw)
	}

	// --- 3. Semantic Cache Generation Fencing (Hit on gen N -> Miss on gen N+1) ---
	visToken := issueTestVisitor(t, app.Handler, "buyer-suite-"+uuid.NewString()[:8], "Suite Buyer")
	visHdr := map[string]string{"Authorization": "Bearer " + visToken}
	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"title": "Cache & CSAT"}, visHdr)
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create visitor conv failed: %d %s", convRec.Code, convRec.Body.String())
	}
	var convCreated struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &convCreated)
	convID := uuid.MustParse(convCreated.ID)

	beforeCalls := llmCalls.Load()
	for _, streamErr := range app.AssistantEngine.RunStream(t.Context(), assistant.RunInput{
		WorkspaceID:      wsID,
		ConversationID:   convID,
		AgentProfileSlug: "cache-test-profile",
		UserMessage:      "退货包运费最高赔付多少",
	}) {
		if streamErr != nil {
			t.Fatalf("first RunStream error: %v", streamErr)
		}
	}
	if llmCalls.Load() != beforeCalls+1 {
		t.Fatalf("expected 1 LLM call on cold cache turn, got delta=%d", llmCalls.Load()-beforeCalls)
	}

	// Second identical policy turn under same kb_generation must hit cache (0 LLM calls!).
	callsAfterCold := llmCalls.Load()
	for _, streamErr := range app.AssistantEngine.RunStream(t.Context(), assistant.RunInput{
		WorkspaceID:      wsID,
		ConversationID:   convID,
		AgentProfileSlug: "cache-test-profile",
		UserMessage:      "退货包运费最高赔付多少",
	}) {
		if streamErr != nil {
			t.Fatalf("cached RunStream error: %v", streamErr)
		}
	}
	if llmCalls.Load() != callsAfterCold {
		t.Fatalf("expected cache hit with 0 extra LLM calls, got delta=%d", llmCalls.Load()-callsAfterCold)
	}

	// Bump kb_generation -> next turn MUST miss cache and invoke LLM!
	if _, err := app.Queries.BumpWorkspaceKBGeneration(t.Context(), wsPG); err != nil {
		t.Fatalf("BumpWorkspaceKBGeneration: %v", err)
	}
	for _, streamErr := range app.AssistantEngine.RunStream(t.Context(), assistant.RunInput{
		WorkspaceID:      wsID,
		ConversationID:   convID,
		AgentProfileSlug: "cache-test-profile",
		UserMessage:      "退货包运费最高赔付多少",
	}) {
		if streamErr != nil {
			t.Fatalf("post-bump RunStream error: %v", streamErr)
		}
	}
	if llmCalls.Load() != callsAfterCold+1 {
		t.Fatalf("expected cache miss after kb_generation bump (1 LLM call), got delta=%d", llmCalls.Load()-callsAfterCold)
	}

	// Verify expired semantic_cache_entries row is purged while active row stays intact.
	expiredHash := "expired-cache-hash-" + uuid.NewString()[:8]
	freshHash := "fresh-cache-hash-" + uuid.NewString()[:8]
	_, err = app.Pool.Exec(t.Context(), `
		INSERT INTO semantic_cache_entries (
			workspace_id, profile_slug, kb_generation, query_hash, query_text,
			response_text, citations, expires_at
		) VALUES
			($1, 'cache-test-profile', $2, $3, 'q-expired', 'expired', '[]'::jsonb, NOW() - INTERVAL '10 minutes'),
			($1, 'cache-test-profile', $2, $4, 'q-fresh', 'fresh', '[]'::jsonb, NOW() + INTERVAL '2 hours')
	`, wsPG, updatedDTO.KBGeneration, expiredHash, freshHash)
	if err != nil {
		t.Fatalf("insert test semantic cache rows: %v", err)
	}
	deletedCache, err := app.Queries.DeleteExpiredSemanticCache(t.Context())
	if err != nil || deletedCache < 1 {
		t.Fatalf("expected DeleteExpiredSemanticCache >= 1, got %d err=%v", deletedCache, err)
	}
	var expiredRemaining, freshRemaining int
	_ = app.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM semantic_cache_entries WHERE workspace_id = $1 AND query_hash = $2`, wsPG, expiredHash).Scan(&expiredRemaining)
	_ = app.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM semantic_cache_entries WHERE workspace_id = $1 AND query_hash = $2`, wsPG, freshHash).Scan(&freshRemaining)
	if expiredRemaining != 0 || freshRemaining != 1 {
		t.Fatalf("expected expired=0 fresh=1 after DeleteExpiredSemanticCache, got expired=%d fresh=%d", expiredRemaining, freshRemaining)
	}

	// --- 4. CSAT Lifecycle Persistence & Metrics Cost/Cache/CSAT Summary ---
	resolveRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convCreated.ID+"/resolve", map[string]any{"note": "completed"}, authHdr)
	if resolveRec.Code != http.StatusOK {
		t.Fatalf("resolve failed: %d %s", resolveRec.Code, resolveRec.Body.String())
	}
	csatGet1 := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/conversations/"+convCreated.ID+"/csat", nil, visHdr)
	if csatGet1.Code != http.StatusOK || !strings.Contains(csatGet1.Body.String(), `"invited":true`) || !strings.Contains(csatGet1.Body.String(), `"submitted":false`) {
		t.Fatalf("expected invited=true submitted=false after resolve, got %d %s", csatGet1.Code, csatGet1.Body.String())
	}
	csatPost := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convCreated.ID+"/csat", map[string]any{"score": 5, "comment": "解决得很清楚"}, visHdr)
	if csatPost.Code != http.StatusOK {
		t.Fatalf("submit csat failed: %d %s", csatPost.Code, csatPost.Body.String())
	}
	csatGet2 := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/conversations/"+convCreated.ID+"/csat", nil, visHdr)
	if csatGet2.Code != http.StatusOK || !strings.Contains(csatGet2.Body.String(), `"submitted":true`) || !strings.Contains(csatGet2.Body.String(), `"score":5`) {
		t.Fatalf("expected persisted submitted=true score=5 on reload, got %d %s", csatGet2.Code, csatGet2.Body.String())
	}
	metricsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/metrics", nil, authHdr)
	if metricsRec.Code != http.StatusOK || !strings.Contains(metricsRec.Body.String(), `"total_cost_usd"`) || !strings.Contains(metricsRec.Body.String(), `"avg_score":5`) && !strings.Contains(metricsRec.Body.String(), `"submitted":`) {
		t.Fatalf("expected cost/cache/csat summary in metrics, got %d %s", metricsRec.Code, metricsRec.Body.String())
	}

	// --- 5. Approval SLA Expiration + Separated Execution Retry Endpoint ---
	expRec, err := app.ApprovalService.RequestApproval(t.Context(), wsID, convID, ledger.KindApproval, "tc-exp", "create_refund", "Overdue test", map[string]any{"order_id": "ORD-EXP-1"}, "buyer-exp")
	if err != nil {
		t.Fatalf("RequestApproval overdue: %v", err)
	}
	_, err = app.Pool.Exec(t.Context(), `UPDATE approvals SET expires_at = NOW() - INTERVAL '5 minutes' WHERE id = $1`, expRec.ID)
	if err != nil {
		t.Fatalf("backdate expires_at: %v", err)
	}
	swept, err := app.ApprovalService.SweepExpiredApprovals(t.Context())
	if err != nil || swept < 1 {
		t.Fatalf("expected >= 1 expired approval swept, got %d err=%v", swept, err)
	}
	lateDecide := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/approvals/"+uuid.UUID(expRec.ID.Bytes).String()+"/decide", map[string]any{"approve": true}, authHdr)
	if lateDecide.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict deciding expired approval, got %d %s", lateDecide.Code, lateDecide.Body.String())
	}

	failRec, err := app.ApprovalService.RequestApproval(t.Context(), wsID, convID, ledger.KindApproval, "tc-fail-1", "create_refund", "Failed retry test", map[string]any{"order_id": "ORD-NONEXISTENT-999", "reason": "test"}, "buyer-fail")
	if err != nil {
		t.Fatalf("RequestApproval fail test: %v", err)
	}
	failAppID := uuid.UUID(failRec.ID.Bytes).String()
	decideFail := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/approvals/"+failAppID+"/decide", map[string]any{"approve": true, "note": "try"}, authHdr)
	if decideFail.Code != http.StatusOK || !strings.Contains(decideFail.Body.String(), `"status":"approved"`) || !strings.Contains(decideFail.Body.String(), `"execution_status":"failed"`) {
		t.Fatalf("expected separated approved + execution_status=failed, got %d %s", decideFail.Code, decideFail.Body.String())
	}
	retryRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/approvals/"+failAppID+"/retry-execution", nil, authHdr)
	if retryRec.Code != http.StatusOK || !strings.Contains(retryRec.Body.String(), `"execution_attempts":2`) {
		t.Fatalf("expected retry-execution to increment execution_attempts=2, got %d %s", retryRec.Code, retryRec.Body.String())
	}

	// --- 6. Eval Studio Safe Mock Replay via HTTP Endpoint (Zero DB Side Effects) ---
	conv2Rec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"title": "Replay Target"}, visHdr)
	var conv2 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(conv2Rec.Body.Bytes(), &conv2)
	c2UUID := uuid.MustParse(conv2.ID)
	_, _ = app.ConversationService.AppendMessage(t.Context(), wsID, c2UUID, "visitor", "vis-1", "请帮我办理订单 ORD-20260401001 退款", nil)
	_, _ = app.ConversationService.AppendMessage(t.Context(), wsID, c2UUID, "assistant", "assistant", "旧回复", nil)

	var approvalsBefore, execsBefore int
	_ = app.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM approvals WHERE conversation_id = $1`, pgtype.UUID{Bytes: c2UUID, Valid: true}).Scan(&approvalsBefore)
	_ = app.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM tool_executions WHERE conversation_id = $1`, pgtype.UUID{Bytes: c2UUID, Valid: true}).Scan(&execsBefore)

	forceReplayRefundTool.Store(true)
	replayHTTP := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/evals/replay", evalstudio.ReplayRequest{
		ConversationID:  c2UUID,
		CandidatePrompt: "Review refund policy and process carefully.",
		MaxTurns:        2,
	}, authHdr)
	forceReplayRefundTool.Store(false)

	if replayHTTP.Code != http.StatusOK {
		t.Fatalf("eval replay endpoint failed: %d %s", replayHTTP.Code, replayHTTP.Body.String())
	}
	var replayOut evalstudio.ReplayResponse
	_ = json.Unmarshal(replayHTTP.Body.Bytes(), &replayOut)
	if replayOut.Summary.TotalTurns != 1 || replayOut.Summary.SimulatedTools < 1 {
		t.Fatalf("expected 1 replayed turn with >=1 simulated write tool, got %+v", replayOut)
	}
	var approvalsAfter, execsAfter int
	_ = app.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM approvals WHERE conversation_id = $1`, pgtype.UUID{Bytes: c2UUID, Valid: true}).Scan(&approvalsAfter)
	_ = app.Pool.QueryRow(t.Context(), `SELECT COUNT(*) FROM tool_executions WHERE conversation_id = $1`, pgtype.UUID{Bytes: c2UUID, Valid: true}).Scan(&execsAfter)
	if approvalsAfter != approvalsBefore || execsAfter != execsBefore {
		t.Fatalf("Safe Mock Replay must have zero DB side effects: approvals %d->%d, tool_executions %d->%d", approvalsBefore, approvalsAfter, execsBefore, execsAfter)
	}
}

func mockOpenAIHTTPResponse(stream bool, payload map[string]any) *http.Response {
	h := make(http.Header)
	if !stream {
		h.Set("Content-Type", "application/json")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     h,
			Body:       io.NopCloser(strings.NewReader(mustJSON(payload))),
		}
	}
	choices, _ := payload["choices"].([]map[string]any)
	var delta map[string]any
	if len(choices) > 0 {
		if msg, ok := choices[0]["message"].(map[string]any); ok {
			delta = msg
		}
	}
	chunk1 := mustJSON(map[string]any{
		"id":      payload["id"],
		"choices": []map[string]any{{"index": 0, "delta": delta}},
	})
	chunk2 := mustJSON(map[string]any{
		"id":      payload["id"],
		"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
		"usage":   payload["usage"],
	})
	sse := "data: " + chunk1 + "\n\ndata: " + chunk2 + "\n\ndata: [DONE]\n\n"
	h.Set("Content-Type", "text/event-stream")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(sse)),
	}
}

var _ = time.Second
