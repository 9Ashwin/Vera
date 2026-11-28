package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/felinics/twilight/sdk"
	"github.com/google/uuid"
)

func TestModelRouterCircuitBreakerAndSlots(t *testing.T) {
	r := NewModelRouter(RouterConfig{
		PrimaryModel:  "qwen-plus",
		FastModel:     "qwen-turbo",
		FallbackModel: "deepseek-chat",
	})

	if slot, model := r.Resolve(SlotPrimary); slot != SlotPrimary || model != "qwen-plus" {
		t.Fatalf("Resolve(primary) = (%q, %q), want (primary, qwen-plus)", slot, model)
	}
	if slot, model := r.Resolve(SlotFast); slot != SlotFast || model != "qwen-turbo" {
		t.Fatalf("Resolve(fast) = (%q, %q), want (fast, qwen-turbo)", slot, model)
	}
	if slot, model := r.Resolve(SlotFallback); slot != SlotFallback || model != "deepseek-chat" {
		t.Fatalf("Resolve(fallback) = (%q, %q), want (fallback, deepseek-chat)", slot, model)
	}

	// Single failure keeps circuit closed.
	r.RecordPrimaryFailure()
	if slot, _ := r.Resolve(SlotPrimary); slot != SlotPrimary {
		t.Fatalf("circuit should remain closed after 1 failure, got slot=%q", slot)
	}

	// Second failure opens circuit and fails over to fallback model.
	r.RecordPrimaryFailure()
	if slot, model := r.Resolve(SlotPrimary); slot != SlotFallback || model != "deepseek-chat" {
		t.Fatalf("circuit open should route to fallback, got (%q, %q)", slot, model)
	}

	// Fast slot is unaffected by primary circuit breaker.
	if slot, model := r.Resolve(SlotFast); slot != SlotFast || model != "qwen-turbo" {
		t.Fatalf("fast slot should stay independent, got (%q, %q)", slot, model)
	}

	// Success resets circuit breaker back to primary.
	r.RecordPrimarySuccess()
	if slot, model := r.Resolve(SlotPrimary); slot != SlotPrimary || model != "qwen-plus" {
		t.Fatalf("RecordPrimarySuccess should restore primary, got (%q, %q)", slot, model)
	}

	// Without fallback configured, defaults still resolve cleanly even after failures.
	noFallback := NewModelRouter(RouterConfig{PrimaryModel: "gpt-4o-mini"})
	noFallback.RecordPrimaryFailure()
	noFallback.RecordPrimaryFailure()
	if slot, model := noFallback.Resolve(SlotPrimary); slot != SlotPrimary || model != "gpt-4o-mini" {
		t.Fatalf("no-fallback router = (%q, %q), want (primary, gpt-4o-mini)", slot, model)
	}
}

func TestPerTurnReadToolDedupMiddleware(t *testing.T) {
	mw := perTurnReadToolDedupMiddleware()
	queryTool := MustNewTool("query_order", "read", func(context.Context, struct{}) (string, error) { return "", nil })
	writeTool := MustNewTool("create_refund", "write", func(context.Context, struct{}) (string, error) { return "", nil })

	calls := 0
	next := func(context.Context, *ToolInvocationContext) (any, error) {
		calls++
		return map[string]any{"order_id": "ORD-10086", "amount_cny": 199.0}, nil
	}

	// First call executes next.
	c1 := &ToolInvocationContext{Tool: queryTool, Arguments: `{"order_id":"ORD-10086"}`}
	res1, err := mw(next, context.Background(), c1)
	if err != nil || calls != 1 {
		t.Fatalf("first read call: err=%v calls=%d", err, calls)
	}
	if _, dedup := res1.(map[string]any)["already_fetched"]; dedup {
		t.Fatalf("first call must not be marked already_fetched")
	}

	// Identical second call is deduped without invoking next.
	c2 := &ToolInvocationContext{Tool: queryTool, Arguments: ` {"order_id":"ORD-10086"} `}
	res2, err := mw(next, context.Background(), c2)
	if err != nil || calls != 1 {
		t.Fatalf("duplicate read call: err=%v calls=%d (want 1)", err, calls)
	}
	m2, _ := res2.(map[string]any)
	if already, _ := m2["already_fetched"].(bool); !already {
		t.Fatalf("expected already_fetched=true on duplicate call, got %+v", res2)
	}

	// Different arguments bypass cache.
	c3 := &ToolInvocationContext{Tool: queryTool, Arguments: `{"order_id":"ORD-10087"}`}
	if _, err := mw(next, context.Background(), c3); err != nil || calls != 2 {
		t.Fatalf("distinct args call: err=%v calls=%d (want 2)", err, calls)
	}

	// Write tool is never deduped.
	w1 := &ToolInvocationContext{Tool: writeTool, Arguments: `{"order_id":"ORD-10086"}`}
	_, _ = mw(next, context.Background(), w1)
	_, _ = mw(next, context.Background(), w1)
	if calls != 4 {
		t.Fatalf("write tool calls = %d, want 4", calls)
	}

	// Failed read tool call is not cached.
	errCalls := 0
	failNext := func(context.Context, *ToolInvocationContext) (any, error) {
		errCalls++
		return nil, errors.New("upstream timeout")
	}
	cErr := &ToolInvocationContext{Tool: queryTool, Arguments: `{"order_id":"ORD-ERR"}`}
	_, _ = mw(failNext, context.Background(), cErr)
	_, _ = mw(failNext, context.Background(), cErr)
	if errCalls != 2 {
		t.Fatalf("errored read calls = %d, want 2 (must not cache errors)", errCalls)
	}
}

type fakeTwilightProvider struct {
	mu       sync.Mutex
	requests []sdk.Request
	steps    []func(req sdk.Request) ([]sdk.StreamPart, error)
}

func (f *fakeTwilightProvider) Name() string                                    { return "fake-twilight" }
func (f *fakeTwilightProvider) ListModels(context.Context) ([]sdk.Model, error) { return nil, nil }
func (f *fakeTwilightProvider) Test(context.Context) error                      { return nil }
func (f *fakeTwilightProvider) TestModel(context.Context, string) (*sdk.ModelTestResult, error) {
	return nil, nil
}
func (f *fakeTwilightProvider) DoGenerate(context.Context, sdk.Request) (sdk.ModelResult, error) {
	return sdk.ModelResult{}, errors.New("not implemented")
}
func (f *fakeTwilightProvider) DoStream(_ context.Context, req sdk.Request) (<-chan sdk.StreamPart, error) {
	f.mu.Lock()
	idx := len(f.requests)
	f.requests = append(f.requests, req)
	var stepFn func(sdk.Request) ([]sdk.StreamPart, error)
	if idx < len(f.steps) {
		stepFn = f.steps[idx]
	}
	f.mu.Unlock()

	if stepFn == nil {
		return nil, errors.New("unexpected extra LLM call")
	}
	parts, err := stepFn(req)
	if err != nil {
		return nil, err
	}
	ch := make(chan sdk.StreamPart, len(parts))
	for _, p := range parts {
		ch <- p
	}
	close(ch)
	return ch, nil
}

func TestTwilightMultiStepLoopToolReplayAndFailover(t *testing.T) {
	prov := &fakeTwilightProvider{
		steps: []func(req sdk.Request) ([]sdk.StreamPart, error){
			// Call 1 (primary): simulate transient 503 -> triggers automatic failover to fallback slot.
			func(req sdk.Request) ([]sdk.StreamPart, error) {
				if req.Model != "primary-m" {
					t.Errorf("step 1 model = %q, want primary-m", req.Model)
				}
				return nil, errors.New("503 overloaded")
			},
			// Call 2 (fallback): emits reasoning + tool call query_order.
			func(req sdk.Request) ([]sdk.StreamPart, error) {
				if req.Model != "fallback-m" {
					t.Errorf("step 2 model = %q, want fallback-m", req.Model)
				}
				return []sdk.StreamPart{
					&sdk.StartStepPart{},
					&sdk.ReasoningDeltaPart{Text: "checking order ORD-10086"},
					&sdk.StreamToolCallPart{
						ToolCallID: "call-1",
						ToolName:   "query_order",
						Input:      sdk.ParseToolArguments(`{"order_id":"ORD-10086"}`),
					},
					&sdk.FinishStepPart{
						FinishReason: sdk.FinishReasonToolCalls,
						Usage:        sdk.Usage{InputTokens: 20, OutputTokens: 10},
					},
				}, nil
			},
			// Call 3 (fallback post-tool): receives replayed assistant + tool messages, streams final text.
			func(req sdk.Request) ([]sdk.StreamPart, error) {
				var sawAssistantToolCall, sawToolResult bool
				for _, m := range req.Messages {
					if m.Role == sdk.MessageRoleAssistant {
						for _, p := range m.Content {
							if tc, ok := p.(sdk.ToolCallPart); ok && tc.ToolCallID == "call-1" {
								sawAssistantToolCall = true
							}
						}
					}
					if m.Role == sdk.MessageRoleTool {
						for _, p := range m.Content {
							if tr, ok := p.(sdk.ToolResultPart); ok && tr.ToolCallID == "call-1" && strings.Contains(tr.Result.String(), "ORD-10086") {
								sawToolResult = true
							}
						}
					}
				}
				if !sawAssistantToolCall || !sawToolResult {
					t.Errorf("missing replayed step messages: assistantToolCall=%v toolResult=%v", sawAssistantToolCall, sawToolResult)
				}
				return []sdk.StreamPart{
					&sdk.StartStepPart{},
					&sdk.TextDeltaPart{Text: "已查到您的订单 ORD-10086，状态为已签收。"},
					&sdk.FinishStepPart{
						FinishReason: sdk.FinishReasonStop,
						Usage:        sdk.Usage{InputTokens: 35, OutputTokens: 15},
					},
				}, nil
			},
		},
	}

	router := NewModelRouter(RouterConfig{
		PrimaryModel:  "primary-m",
		FallbackModel: "fallback-m",
		Provider:      prov,
	})
	engine := NewEngine(router, nil)
	engine.RegisterContextProvider(func(_ context.Context, _ string) (string, error) {
		return "## Official Knowledge Base Context\n7-day return policy.", nil
	})
	type orderArgs struct {
		OrderID string `json:"order_id"`
	}
	engine.RegisterTool(MustNewTool("query_order", "Query order", func(_ context.Context, in orderArgs) (map[string]any, error) {
		return map[string]any{"order_id": in.OrderID, "item_name": "无线耳机", "amount_cny": 199.0, "status": "delivered"}, nil
	}))

	var observed RunOutcome
	engine.SetObserver(func(_ context.Context, _ RunInput, out RunOutcome) {
		observed = out
	})

	var events []AGUIEvent
	var text strings.Builder
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID:     uuid.New(),
		ConversationID:  uuid.New(),
		BuyerExternalID: "buyer-alice",
		UserMessage:     "帮我查下订单 ORD-10086",
	}) {
		if err != nil {
			t.Fatalf("unexpected RunStream error: %v", err)
		}
		events = append(events, ev)
		if ev.Type == "TEXT_MESSAGE_CONTENT" {
			text.WriteString(ev.Delta)
		}
	}

	if !strings.Contains(text.String(), "ORD-10086") {
		t.Fatalf("expected streamed reply containing ORD-10086, got %q", text.String())
	}
	if observed.ModelSlot != SlotFallback || observed.ModelName != "fallback-m" {
		t.Fatalf("expected failover to fallback-m, got slot=%q model=%q", observed.ModelSlot, observed.ModelName)
	}
	if observed.ToolCalls != 1 || observed.PromptTokens != 55 || observed.CompletionTokens != 25 {
		t.Fatalf("unexpected run metrics: %+v", observed)
	}

	seenTypes := map[string]bool{}
	for _, ev := range events {
		seenTypes[ev.Type] = true
	}
	for _, want := range []string{"RUN_STARTED", "TOOL_CALL_START", "TOOL_CALL_END", "TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_END", "RUN_FINISHED"} {
		if !seenTypes[want] {
			t.Errorf("missing expected AG-UI event %q", want)
		}
	}
}

func TestTwilightLoopEarlyTerminationOnApprovalMiddleware(t *testing.T) {
	prov := &fakeTwilightProvider{
		steps: []func(req sdk.Request) ([]sdk.StreamPart, error){
			func(sdk.Request) ([]sdk.StreamPart, error) {
				return []sdk.StreamPart{
					&sdk.StartStepPart{},
					&sdk.StreamToolCallPart{
						ToolCallID: "call-refund",
						ToolName:   "create_refund",
						Input:      sdk.ParseToolArguments(`{"order_id":"ORD-10087","reason":"damaged"}`),
					},
					&sdk.FinishStepPart{FinishReason: sdk.FinishReasonToolCalls},
				}, nil
			},
			// A second LLM call must NEVER happen once middleware sets call.Terminate = true.
		},
	}

	router := NewModelRouter(RouterConfig{PrimaryModel: "p1", Provider: prov})
	engine := NewEngine(router, nil)
	type refundArgs struct {
		OrderID string `json:"order_id"`
		Reason  string `json:"reason"`
	}
	engine.RegisterTool(MustNewTool("create_refund", "Refund", func(_ context.Context, _ refundArgs) (map[string]any, error) {
		return map[string]any{"status": "should_not_run"}, nil
	}))
	engine.RegisterToolMiddleware(func(next ToolHandler, ctx context.Context, call *ToolInvocationContext) (any, error) {
		if call.Tool.Name() == "create_refund" {
			tc, _ := TurnContextFrom(ctx)
			tc.SetOutcome("awaiting_approval")
			tc.EmitCustom("APPROVAL_REQUIRED", map[string]any{
				"order_id":   "ORD-10087",
				"kind":       "approval",
				"tool_name":  "create_refund",
				"amount_cny": 1299.0,
			})
			call.Terminate = true
			return map[string]any{"status": "awaiting_approval"}, nil
		}
		return next(ctx, call)
	})

	var text strings.Builder
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID:    uuid.New(),
		ConversationID: uuid.New(),
		UserMessage:    "帮我退款订单 ORD-10087",
	}) {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ev.Type == "TEXT_MESSAGE_CONTENT" {
			text.WriteString(ev.Delta)
		}
	}

	if len(prov.requests) != 1 {
		t.Fatalf("expected exactly 1 LLM call before early termination, got %d", len(prov.requests))
	}
	if !strings.Contains(text.String(), "ORD-10087") || !strings.Contains(text.String(), "500 元") {
		t.Fatalf("expected terminal approval followup summary, got %q", text.String())
	}
}

func TestBuildTerminalFollowup(t *testing.T) {
	steps := []map[string]any{
		{"name": "query_order", "target": "ORD-10087"},
	}

	zhApproval := buildTerminalFollowup(false, "awaiting_approval", map[string]any{
		"order_id":   "ORD-10087",
		"item_name":  "降噪耳机 Pro",
		"kind":       "approval",
		"tool_name":  "create_refund",
		"amount_cny": 1299.0,
	}, nil, steps)
	for _, want := range []string{"ORD-10087", "¥1299.00", "500 元", "人工坐席复核审批"} {
		if !strings.Contains(zhApproval, want) {
			t.Errorf("zh approval followup missing %q: %s", want, zhApproval)
		}
	}

	enConfirm := buildTerminalFollowup(true, "awaiting_approval", map[string]any{
		"order_id":   "ORD-10086",
		"kind":       "confirmation",
		"tool_name":  "create_return",
		"amount_cny": 199.0,
	}, nil, nil)
	for _, want := range []string{"ORD-10086", "return (RMA)", "¥500", "Confirm"} {
		if !strings.Contains(enConfirm, want) {
			t.Errorf("en confirm followup missing %q: %s", want, enConfirm)
		}
	}

	zhHandoff := buildTerminalFollowup(false, "handed_off", nil, map[string]any{
		"reason":              "policy_exception",
		"suggested_next_step": "核对拆封凭证后人工定损",
	}, steps)
	for _, want := range []string{"人工客服专员", "ORD-10087", "policy_exception", "核对拆封凭证后人工定损"} {
		if !strings.Contains(zhHandoff, want) {
			t.Errorf("zh handoff followup missing %q: %s", want, zhHandoff)
		}
	}

	enHandoff := buildTerminalFollowup(true, "handed_off", nil, map[string]any{
		"reason": "visitor_requested_human",
	}, steps)
	for _, want := range []string{"human specialist", "ORD-10087", "visitor_requested_human"} {
		if !strings.Contains(enHandoff, want) {
			t.Errorf("en handoff followup missing %q: %s", want, enHandoff)
		}
	}

	if got := buildTerminalFollowup(false, "resolved", nil, nil, nil); got != "" {
		t.Fatalf("unexpected followup for resolved status: %q", got)
	}
}

func TestToolSummariesCompactionAndSSE(t *testing.T) {
	if got := extractToolTarget(`{"order_id":" ORD-10086 "}`); got != "ORD-10086" {
		t.Fatalf("extractToolTarget order_id = %q", got)
	}
	if got := extractToolTarget(`{bad json`); got != "" {
		t.Fatalf("extractToolTarget invalid json = %q, want empty", got)
	}

	sum, dedup := summarizeToolResult("query_order", "ORD-10086", map[string]any{
		"order_id":   "ORD-10086",
		"item_name":  "陶瓷咖啡杯",
		"amount_cny": 199.0,
		"status":     "delivered",
	}, nil)
	if dedup || !strings.Contains(sum, "ORD-10086") || !strings.Contains(sum, "¥199.00") {
		t.Fatalf("summarizeToolResult query_order = (%q, %v)", sum, dedup)
	}

	_, dedupFlag := summarizeToolResult("query_order", "ORD-10086", map[string]any{"already_fetched": true}, nil)
	if !dedupFlag {
		t.Fatalf("expected dedup=true when already_fetched is set")
	}

	compacted := compactToolSteps([]map[string]any{
		{"name": "query_order", "target": "ORD-10086", "summary": "ORD-10086 · delivered", "dedup": false},
		{"name": "query_order", "target": "ORD-10086", "summary": "ORD-10086 · delivered", "dedup": false},
		{"name": "query_order", "target": "ORD-10086", "summary": "", "dedup": true},
	})
	if len(compacted) != 1 {
		t.Fatalf("compactToolSteps len = %d, want 1", len(compacted))
	}
	if _, hasDedupKey := compacted[0]["dedup"]; hasDedupKey {
		t.Fatalf("compactToolSteps should strip internal dedup key")
	}

	rawSSE, err := (AGUIEvent{
		Type:      "TEXT_MESSAGE_CONTENT",
		ThreadID:  "thread-1",
		Delta:     "hello",
		Timestamp: 1700000000,
	}).MarshalSSE()
	if err != nil {
		t.Fatalf("MarshalSSE: %v", err)
	}
	s := string(rawSSE)
	if !strings.HasPrefix(s, "data: ") || !strings.HasSuffix(s, "\n\n") {
		t.Fatalf("malformed SSE frame: %q", s)
	}
	var decoded AGUIEvent
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(s, "data: "), "\n\n")), &decoded); err != nil {
		t.Fatalf("unmarshal SSE payload: %v", err)
	}
	if decoded.Type != "TEXT_MESSAGE_CONTENT" || decoded.Delta != "hello" {
		t.Fatalf("unexpected decoded SSE event: %+v", decoded)
	}
}
