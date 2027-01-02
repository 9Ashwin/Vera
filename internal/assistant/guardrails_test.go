package assistant

import (
	"context"
	"strings"
	"sync"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestMaskCustomerPII(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "cjk_adjacent_mobile",
			in:   "请联系手机号13812345678或微信沟通",
			want: "请联系手机号138****5678或微信沟通",
		},
		{
			name: "id_card_and_bank_card",
			in:   "身份证110101199001011234，银行卡6222021234567890123",
			want: "身份证110***********1234，银行卡6222***********0123",
		},
		{
			name: "email_masked",
			in:   "邮箱: alice.buyer@example.com 谢谢",
			want: "邮箱: a***@example.com 谢谢",
		},
		{
			name: "order_and_tracking_preserved",
			in:   "订单ORD-20260401001 物流单号SF1234567890 已发出",
			want: "订单ORD-20260401001 物流单号SF1234567890 已发出",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MaskCustomerPII(tc.in)
			if got != tc.want {
				t.Fatalf("MaskCustomerPII(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestFilterSensitiveWordsAndPrecedence(t *testing.T) {
	t.Parallel()

	rules := []SensitiveWordRule{
		{Word: "内部回扣", Action: SensitiveActionReview},
		{Word: "加私人微信", Action: SensitiveActionMask},
		{Word: "全额刷单返现", Action: SensitiveActionBlock},
	}

	// Block beats mask/review.
	out, act, hits, failClosed := FilterSensitiveWords("请加私人微信并办理全额刷单返现", rules)
	if act != SensitiveActionBlock || len(hits) == 0 || failClosed {
		t.Fatalf("got (%q, %q, %v, failClosed=%v), want block/non-failClosed", out, act, hits, failClosed)
	}

	// Mask masks matched term cleanly.
	out, act, hits, _ = FilterSensitiveWords("不要加私人微信交易", rules)
	if act != SensitiveActionMask || strings.Contains(out, "加私人微信") || !strings.Contains(out, "***") || len(hits) != 1 {
		t.Fatalf("mask got (%q, %q, %v)", out, act, hits)
	}

	// Review keeps text untouched while reporting hits.
	src := "核查内部回扣风险"
	out, act, hits, _ = FilterSensitiveWords(src, rules)
	if act != SensitiveActionReview || out != src || len(hits) != 1 {
		t.Fatalf("review got (%q, %q, %v)", out, act, hits)
	}

	// Malformed unknown action fails closed as block.
	_, act, _, failClosed = FilterSensitiveWords("包含异常动作词", []SensitiveWordRule{{Word: "异常动作词", Action: "unknown_mode"}})
	if act != SensitiveActionBlock || !failClosed {
		t.Fatalf("unknown action should fail closed as block, got (%q, failClosed=%v)", act, failClosed)
	}

	// Obfuscated sensitive words (separators & zero-width chars) are caught & masked cleanly.
	obfRules := []SensitiveWordRule{
		{Word: "特批免单", Action: SensitiveActionMask},
		{Word: "cash", Action: SensitiveActionBlock},
	}
	out, act, hits, _ = FilterSensitiveWords("可以给您特·批\u200b免·单处理", obfRules)
	if act != SensitiveActionMask || strings.Contains(out, "免") || !strings.Contains(out, "***") || len(hits) != 1 {
		t.Fatalf("obfuscated mask got (%q, %q, %v)", out, act, hits)
	}
	// Short ASCII word uses whole-token matching so substrings do not false-positive.
	_, act, hits, _ = FilterSensitiveWords("I paid via cashier desk", obfRules)
	if act != "" || len(hits) != 0 {
		t.Fatalf("short ASCII false positive on 'cashier': act=%q hits=%v", act, hits)
	}
	_, act, hits, _ = FilterSensitiveWords("send c-a-s-h now", []SensitiveWordRule{{Word: "refund", Action: SensitiveActionBlock}})
	if act != "" || len(hits) != 0 {
		t.Fatalf("unexpected hit: act=%q hits=%v", act, hits)
	}
}

func TestApplyOutboundGuardChainOrder(t *testing.T) {
	t.Parallel()

	policy := TurnGuardPolicy{
		PIIMaskingEnabled: true,
		SensitiveWords: []SensitiveWordRule{
			{Word: "加微私聊", Action: SensitiveActionMask},
		},
	}

	res := ApplyOutboundGuardChain(
		"联系手机号13812345678，请加微私聊处理，您的退款已原路退回。",
		policy,
		false,
		false,
	)

	if !res.PIIMasked {
		t.Fatal("expected PIIMasked = true")
	}
	if strings.Contains(res.Text, "13812345678") {
		t.Fatalf("raw phone must be masked before downstream steps, got %q", res.Text)
	}
	if strings.Contains(res.Text, "加微私聊") {
		t.Fatalf("sensitive word should be masked, got %q", res.Text)
	}
	if !res.PrematureRefundClaim {
		t.Fatal("expected PrematureRefundClaim = true")
	}
	if !strings.Contains(res.Text, "重要更正说明") {
		t.Fatalf("expected ZH retraction notice, got %q", res.Text)
	}
}

func TestDetectPrematureRefundClaimMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		text     string
		verified bool
		want     bool
	}{
		{"unverified_zh_claim", "您好，您的退款已原路退回到支付宝。", false, true},
		{"unverified_en_claim", "Your refund has been issued to your card.", false, true},
		{"verified_zh_allowed", "您好，系统显示您的退款已原路退回。", true, false},
		{"verified_en_allowed", "Your refund has been issued.", true, false},
		{"negated_zh_pending", "您的退款尚未完成，目前仍在等待审批。", false, false},
		{"negated_en_pending", "Your refund has not been completed yet and is pending approval.", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectPrematureRefundClaim(tc.text, tc.verified); got != tc.want {
				t.Fatalf("DetectPrematureRefundClaim(%q, %v) = %v, want %v", tc.text, tc.verified, got, tc.want)
			}
		})
	}
}

func TestEngineRunStream_PrematureRefundLiveInterception(t *testing.T) {
	wsID := uuid.New()
	convID := uuid.New()
	visitorID := uuid.New()

	primary := &fakeADKModel{
		name: "guard-test-llm",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{
						Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "您好，正在为您跟进。"}}},
						Partial: true,
					},
					{
						Content:      &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "您的退款已原路退回，请查收。"}}},
						Partial:      true,
						TurnComplete: true,
					},
				}, nil
			},
		},
	}

	eng := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
	var mu sync.Mutex
	var escalatedReason string
	var auditActions []string

	eng.Configure(EngineOptions{
		AutoEscalator: func(_ context.Context, _ RunInput, reason, _ string) map[string]any {
			mu.Lock()
			escalatedReason = reason
			mu.Unlock()
			return map[string]any{"handoff_id": "h-1", "reason": reason}
		},
		GuardAuditRecorder: func(_ context.Context, _ uuid.UUID, _, _, action, _, _ string, _ map[string]any) error {
			mu.Lock()
			auditActions = append(auditActions, action)
			mu.Unlock()
			return nil
		},
	})

	var events []AGUIEvent
	for ev, err := range eng.RunStream(context.Background(), RunInput{
		WorkspaceID:    wsID,
		ConversationID: convID,
		VisitorID:      visitorID,
		UserMessage:    "我的退款到账了吗",
	}) {
		if err != nil {
			t.Fatalf("unexpected RunStream error: %v", err)
		}
		events = append(events, ev)
	}

	var streamed strings.Builder
	var sawIntercept, sawHandoff bool
	for _, ev := range events {
		switch e := ev.(type) {
		case *aguievents.TextMessageContentEvent:
			streamed.WriteString(e.Delta)
		case *aguievents.CustomEvent:
			if e.Name == "PREMATURE_REFUND_INTERCEPTED" {
				sawIntercept = true
			}
			if e.Name == "HANDOFF_CREATED" {
				sawHandoff = true
			}
		}
	}

	if strings.Contains(streamed.String(), "退款已原路退回") {
		t.Fatalf("premature refund chunk must be intercepted before streaming, got %q", streamed.String())
	}
	if !strings.Contains(streamed.String(), "重要更正说明") {
		t.Fatalf("expected retraction notice, got %q", streamed.String())
	}
	if !sawIntercept || !sawHandoff {
		t.Fatalf("expected PREMATURE_REFUND_INTERCEPTED=%v and HANDOFF_CREATED=%v", sawIntercept, sawHandoff)
	}
	if escalatedReason != "unverified_refund_claim_guard" {
		t.Fatalf("escalatedReason = %q, want unverified_refund_claim_guard", escalatedReason)
	}
	if !containsString(auditActions, "guardrail.premature_refund_intercepted") {
		t.Fatalf("expected guardrail audit, got %v", auditActions)
	}
}

func TestEngineRunStream_MaxIterationsFallbackAndAutoHandoff(t *testing.T) {
	wsID := uuid.New()
	convID := uuid.New()

	type args struct {
		OrderID string `json:"order_id"`
	}
	tool := MustNewTool("query_order", "lookup", func(_ context.Context, in args) (map[string]any, error) {
		return map[string]any{"order_id": in.OrderID, "status": "shipped"}, nil
	})

	// Return 6 consecutive unique tool calls to trigger ADK MaxLLMCalls (5) exhaustion.
	steps := make([]fakeADKStep, 6)
	for i := range steps {
		idx := i
		steps[i] = func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{
				Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{
						ID:   uuid.NewString(),
						Name: "query_order",
						Args: map[string]any{"order_id": "ORD-ITER-" + string(rune('A'+idx))},
					},
				}}},
				TurnComplete: true,
			}}, nil
		}
	}

	primary := &fakeADKModel{name: "looping-llm", steps: steps}
	eng := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
	eng.RegisterTool(tool)

	var escalatedReason string
	eng.Configure(EngineOptions{
		AutoEscalator: func(_ context.Context, _ RunInput, reason, _ string) map[string]any {
			escalatedReason = reason
			return map[string]any{"handoff_id": "h-iter", "reason": reason}
		},
	})

	var events []AGUIEvent
	for ev, err := range eng.RunStream(context.Background(), RunInput{
		WorkspaceID:    wsID,
		ConversationID: convID,
		UserMessage:    "Please keep checking all of my orders",
	}) {
		if err != nil {
			t.Fatalf("unexpected RunStream error: %v", err)
		}
		events = append(events, ev)
	}

	var text strings.Builder
	var sawHandoff bool
	for _, ev := range events {
		switch e := ev.(type) {
		case *aguievents.TextMessageContentEvent:
			text.WriteString(e.Delta)
		case *aguievents.CustomEvent:
			if e.Name == "HANDOFF_CREATED" {
				sawHandoff = true
			}
		}
	}

	if escalatedReason != "max_tool_iterations_exhausted" || !sawHandoff {
		t.Fatalf("expected max_tool_iterations_exhausted handoff, got reason=%q sawHandoff=%v", escalatedReason, sawHandoff)
	}
	if !strings.Contains(text.String(), "human support specialist") {
		t.Fatalf("expected English fallback notice, got %q", text.String())
	}
}

func TestEngineRunStream_QuotaAndInboundSensitiveFilter(t *testing.T) {
	wsID := uuid.New()
	convID := uuid.New()
	visitorID := uuid.New()

	t.Run("quota_exceeded_skips_llm", func(t *testing.T) {
		primary := &fakeADKModel{name: "should-not-run"}
		eng := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
		eng.Configure(EngineOptions{
			QuotaChecker: func(_ context.Context, _, _ uuid.UUID, _ TurnGuardPolicy) (bool, string) {
				return true, "daily_token_quota_exceeded"
			},
		})

		var events []AGUIEvent
		for ev, err := range eng.RunStream(context.Background(), RunInput{
			WorkspaceID:    wsID,
			ConversationID: convID,
			VisitorID:      visitorID,
			UserMessage:    "请问退货邮费谁出",
		}) {
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			events = append(events, ev)
		}
		if len(primary.requests) != 0 {
			t.Fatalf("expected 0 LLM calls when quota exceeded, got %d", len(primary.requests))
		}
		var sawQuota bool
		for _, ev := range events {
			if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "QUOTA_EXCEEDED" {
				sawQuota = true
			}
		}
		if !sawQuota {
			t.Fatal("expected QUOTA_EXCEEDED custom event")
		}
	})

	t.Run("inbound_mask_scrubs_prompt_before_llm", func(t *testing.T) {
		primary := &fakeADKModel{
			name: "mask-test",
			steps: []fakeADKStep{
				func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
					return []*model.LLMResponse{{
						Content:      &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "已收到您的咨询。"}}},
						TurnComplete: true,
					}}, nil
				},
			},
		}
		eng := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
		eng.Configure(EngineOptions{
			GuardPolicyProvider: func(_ context.Context, _ uuid.UUID) TurnGuardPolicy {
				return TurnGuardPolicy{
					SensitiveWords: []SensitiveWordRule{{Word: "刷单返现", Action: SensitiveActionMask}},
				}
			},
		})

		for _, err := range eng.RunStream(context.Background(), RunInput{
			WorkspaceID:    wsID,
			ConversationID: convID,
			UserMessage:    "我可以参加刷单返现活动吗",
		}) {
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if len(primary.requests) != 1 {
			t.Fatalf("expected 1 LLM call, got %d", len(primary.requests))
		}
		req := primary.requests[0]
		lastContent := req.Contents[len(req.Contents)-1]
		joined := ""
		for _, p := range lastContent.Parts {
			joined += p.Text
		}
		if strings.Contains(joined, "刷单返现") {
			t.Fatalf("inbound sensitive word must be masked before reaching LLM, got %q", joined)
		}
	})
}

func containsString(items []string, target string) bool {
	for _, s := range items {
		if s == target {
			return true
		}
	}
	return false
}
