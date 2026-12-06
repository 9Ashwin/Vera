package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

type fakeADKStep func(req *model.LLMRequest, stream bool) ([]*model.LLMResponse, error)

type fakeADKModel struct {
	name     string
	mu       sync.Mutex
	requests []*model.LLMRequest
	steps    []fakeADKStep
}

func (f *fakeADKModel) Name() string {
	if f.name != "" {
		return f.name
	}
	return "fake-adk-model"
}

func (f *fakeADKModel) Capabilities() model.Capabilities {
	return model.Capabilities{}
}

func (f *fakeADKModel) GenerateContent(_ context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		f.mu.Lock()
		idx := len(f.requests)
		f.requests = append(f.requests, req)
		var stepFn fakeADKStep
		if idx < len(f.steps) {
			stepFn = f.steps[idx]
		}
		f.mu.Unlock()

		if stepFn == nil {
			yield(nil, errors.New("unexpected extra LLM call"))
			return
		}
		resps, err := stepFn(req, stream)
		if err != nil {
			yield(nil, err)
			return
		}
		for _, r := range resps {
			if !yield(r, nil) {
				return
			}
		}
	}
}

func mustTestRouter(t *testing.T, primary, fast, fallback model.LLM) *adkruntime.ResilientRouter {
	t.Helper()
	r, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary:  primary,
		Fast:     fast,
		Fallback: fallback,
	})
	if err != nil {
		t.Fatalf("NewResilientRouter: %v", err)
	}
	return r
}

func TestResilientRouterCircuitBreakerAndSlots(t *testing.T) {
	var failPrimary atomic.Bool
	primary := &fakeADKModel{
		name: "qwen-plus",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				if failPrimary.Load() {
					return nil, errors.New("503 unavailable")
				}
				return []*model.LLMResponse{{Content: genai.NewContentFromText("from-primary", genai.RoleModel), TurnComplete: true}}, nil
			},
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return nil, errors.New("503 unavailable")
			},
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return nil, errors.New("503 unavailable")
			},
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{Content: genai.NewContentFromText("recovered-primary", genai.RoleModel), TurnComplete: true}}, nil
			},
		},
	}
	fast := &fakeADKModel{name: "qwen-turbo"}
	fallback := &fakeADKModel{
		name: "deepseek-chat",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{Content: genai.NewContentFromText("from-fallback-1", genai.RoleModel), TurnComplete: true}}, nil
			},
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{Content: genai.NewContentFromText("from-fallback-2", genai.RoleModel), TurnComplete: true}}, nil
			},
		},
	}

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	r, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary:        primary,
		Fast:           fast,
		Fallback:       fallback,
		RetryBaseDelay: time.Millisecond,
		Cooldown:       30 * time.Second,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewResilientRouter: %v", err)
	}

	if r.ActiveSlot() != "primary" || r.ActiveModelName() != "qwen-plus" {
		t.Fatalf("initial active = (%q, %q), want (primary, qwen-plus)", r.ActiveSlot(), r.ActiveModelName())
	}
	if r.FastModel().Name() != "qwen-turbo" {
		t.Fatalf("FastModel() = %q, want qwen-turbo", r.FastModel().Name())
	}
	if r.FallbackModel().Name() != "deepseek-chat" {
		t.Fatalf("FallbackModel() = %q, want deepseek-chat", r.FallbackModel().Name())
	}

	req := &model.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
	runOnce := func() string {
		for resp, gErr := range r.GenerateContent(t.Context(), req, false) {
			if gErr != nil {
				t.Fatalf("unexpected error: %v", gErr)
			}
			if resp != nil && resp.Content != nil && len(resp.Content.Parts) > 0 {
				return resp.Content.Parts[0].Text
			}
		}
		return ""
	}

	if got := runOnce(); got != "from-primary" {
		t.Fatalf("initial run = %q", got)
	}

	// Single 503 failure fails over but keeps circuit closed.
	failPrimary.Store(true)
	if got := runOnce(); got != "from-fallback-1" {
		t.Fatalf("1st failure failover = %q", got)
	}
	if slot := r.ActiveSlot(); slot != "primary" {
		t.Fatalf("circuit should remain closed after 1 failure, got slot=%q", slot)
	}

	// Second failure opens circuit and switches ActiveSlot to fallback.
	if got := runOnce(); got != "from-fallback-2" {
		t.Fatalf("2nd failure failover = %q", got)
	}
	if slot, name := r.ActiveSlot(), r.ActiveModelName(); slot != "fallback" || name != "deepseek-chat" {
		t.Fatalf("circuit open should route to fallback, got (%q, %q)", slot, name)
	}
	if r.FastModel().Name() != "qwen-turbo" {
		t.Fatalf("fast slot should stay independent, got %q", r.FastModel().Name())
	}

	// After cooldown and primary recovery, breaker closes back to primary.
	now = now.Add(31 * time.Second)
	failPrimary.Store(false)
	if got := runOnce(); got != "recovered-primary" {
		t.Fatalf("recovery run = %q", got)
	}
	if slot, name := r.ActiveSlot(), r.ActiveModelName(); slot != "primary" || name != "qwen-plus" {
		t.Fatalf("recovery should restore primary, got (%q, %q)", slot, name)
	}
}

func TestGuardrailPluginReadToolDedupInEngine(t *testing.T) {
	type orderArgs struct {
		OrderID string `json:"order_id"`
	}
	var readCalls, errCalls, writeCalls atomic.Int32
	var sawDedup atomic.Bool

	queryOrder := MustNewTool("query_order", "read", func(_ context.Context, in orderArgs) (map[string]any, error) {
		if in.OrderID == "ORD-ERR" {
			errCalls.Add(1)
			return nil, errors.New("upstream timeout")
		}
		readCalls.Add(1)
		return map[string]any{"order_id": in.OrderID, "amount_cny": 199.0}, nil
	})
	createRefund := MustNewTool("create_refund", "write", func(_ context.Context, in orderArgs) (map[string]any, error) {
		writeCalls.Add(1)
		return map[string]any{"order_id": in.OrderID, "status": "ok"}, nil
	})

	primary := &fakeADKModel{
		name: "dedup-engine-llm",
		steps: []fakeADKStep{
			// 1. First query_order ORD-10086
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{
					Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
						{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "query_order", Args: map[string]any{"order_id": "ORD-10086"}}},
					}},
					TurnComplete: true,
				}}, nil
			},
			// 2. Duplicate query_order ORD-10086 + distinct ORD-10087
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{
					Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
						{FunctionCall: &genai.FunctionCall{ID: "c2", Name: "query_order", Args: map[string]any{"order_id": "ORD-10086"}}},
						{FunctionCall: &genai.FunctionCall{ID: "c3", Name: "query_order", Args: map[string]any{"order_id": "ORD-10087"}}},
					}},
					TurnComplete: true,
				}}, nil
			},
			// 3. Verify dedup response observed, plus run identical write calls (must NOT dedup)
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				for _, c := range req.Contents {
					for _, p := range c.Parts {
						if p != nil && p.FunctionResponse != nil && p.FunctionResponse.ID == "c2" {
							if already, _ := p.FunctionResponse.Response["already_fetched"].(bool); already {
								sawDedup.Store(true)
							}
						}
					}
				}
				return []*model.LLMResponse{{
					Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
						{FunctionCall: &genai.FunctionCall{ID: "w1", Name: "create_refund", Args: map[string]any{"order_id": "ORD-10086"}}},
						{FunctionCall: &genai.FunctionCall{ID: "w2", Name: "create_refund", Args: map[string]any{"order_id": "ORD-10086"}}},
					}},
					TurnComplete: true,
				}}, nil
			},
			// 4. First failing read tool call (must not be cached for subsequent retry)
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{
					Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
						{FunctionCall: &genai.FunctionCall{ID: "e1", Name: "query_order", Args: map[string]any{"order_id": "ORD-ERR"}}},
					}},
					TurnComplete: true,
				}}, nil
			},
			// 5. Retry identical failing read tool call sequentially in next step
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{
					Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
						{FunctionCall: &genai.FunctionCall{ID: "e2", Name: "query_order", Args: map[string]any{"order_id": "ORD-ERR"}}},
					}},
					TurnComplete: true,
				}}, nil
			},
			// 6. Finish
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{
					Content:      genai.NewContentFromText("done", genai.RoleModel),
					TurnComplete: true,
				}}, nil
			},
		},
	}

	engine := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
	engine.RegisterTool(queryOrder)
	engine.RegisterTool(createRefund)

	for _, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "check dedup",
	}) {
		if err != nil {
			t.Fatalf("RunStream unexpected error: %v", err)
		}
	}
	if readCalls.Load() != 2 || !sawDedup.Load() {
		t.Fatalf("readCalls=%d (want 2) sawDedup=%v (want true)", readCalls.Load(), sawDedup.Load())
	}
	if writeCalls.Load() != 2 {
		t.Fatalf("writeCalls=%d (want 2; writes must not be deduped)", writeCalls.Load())
	}
	if errCalls.Load() != 2 {
		t.Fatalf("errCalls=%d (want 2; errored calls must not be cached)", errCalls.Load())
	}
}

func TestADKMultiStepLoopToolReplayAndFailover(t *testing.T) {
	primary := &fakeADKModel{
		name: "primary-m",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return nil, &openai.Error{StatusCode: http.StatusServiceUnavailable}
			},
		},
	}
	fallback := &fakeADKModel{
		name: "fallback-m",
		steps: []fakeADKStep{
			// Step 1 (fallback): emits reasoning + tool call query_order.
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{
						Content: &genai.Content{
							Role: genai.RoleModel,
							Parts: []*genai.Part{
								{Text: "checking order ORD-10086", Thought: true},
							},
						},
						Partial: true,
					},
					{
						Content: &genai.Content{
							Role: genai.RoleModel,
							Parts: []*genai.Part{
								{Text: "checking order ORD-10086", Thought: true},
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "call-1",
										Name: "query_order",
										Args: map[string]any{"order_id": "ORD-10086"},
									},
								},
							},
						},
						UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
							PromptTokenCount:     20,
							CandidatesTokenCount: 10,
						},
						TurnComplete: true,
					},
				}, nil
			},
			// Step 2 (fallback post-tool): receives replayed model tool call + tool response, streams final text.
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				var sawAssistantToolCall, sawToolResult bool
				for _, c := range req.Contents {
					if c == nil {
						continue
					}
					for _, p := range c.Parts {
						if p == nil {
							continue
						}
						if p.FunctionCall != nil && p.FunctionCall.ID == "call-1" {
							sawAssistantToolCall = true
						}
						if p.FunctionResponse != nil && p.FunctionResponse.ID == "call-1" {
							raw, _ := json.Marshal(p.FunctionResponse.Response)
							if strings.Contains(string(raw), "ORD-10086") {
								sawToolResult = true
							}
						}
					}
				}
				if !sawAssistantToolCall || !sawToolResult {
					t.Errorf("missing replayed step contents: assistantToolCall=%v toolResult=%v", sawAssistantToolCall, sawToolResult)
				}
				return []*model.LLMResponse{
					{
						Content: genai.NewContentFromText("已查到您的订单 ORD-10086，状态为已签收。", genai.RoleModel),
						Partial: true,
					},
					{
						Content: genai.NewContentFromText("已查到您的订单 ORD-10086，状态为已签收。", genai.RoleModel),
						UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
							PromptTokenCount:     35,
							CandidatesTokenCount: 15,
						},
						TurnComplete: true,
					},
				}, nil
			},
		},
	}

	router := mustTestRouter(t, primary, nil, fallback)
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
	engine.Configure(EngineOptions{
		Observer: func(_ context.Context, _ RunInput, out RunOutcome) {
			observed = out
		},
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
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			text.WriteString(tc.Delta)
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
		seenTypes[string(ev.Type())] = true
	}
	for _, want := range []string{"RUN_STARTED", "TOOL_CALL_START", "TOOL_CALL_END", "TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_END", "RUN_FINISHED"} {
		if !seenTypes[want] {
			t.Errorf("missing expected AG-UI event %q", want)
		}
	}
}

func TestADKLoopEarlyTerminationOnApprovalMiddleware(t *testing.T) {
	primary := &fakeADKModel{
		name: "p1",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{
						Content: &genai.Content{
							Role: genai.RoleModel,
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "call-refund",
										Name: "create_refund",
										Args: map[string]any{"order_id": "ORD-10087", "reason": "damaged"},
									},
								},
							},
						},
						TurnComplete: true,
					},
				}, nil
			},
			// A second LLM call must NEVER happen once middleware sets call.Terminate = true (SkipSummarization).
		},
	}

	router := mustTestRouter(t, primary, nil, nil)
	engine := NewEngine(router, nil)
	type refundArgs struct {
		OrderID string `json:"order_id"`
		Reason  string `json:"reason"`
	}
	engine.RegisterTool(MustNewTool("create_refund", "Refund", func(_ context.Context, _ refundArgs) (map[string]any, error) {
		return map[string]any{"status": "should_not_run"}, nil
	}))
	engine.SetApprovalGate(func(ctx agent.Context, toolName string, _ map[string]any) (adkruntime.ApprovalDecision, error) {
		if toolName == "create_refund" {
			tc, _ := TurnContextFrom(ctx)
			tc.SetOutcome("awaiting_approval")
			tc.EmitCustom("APPROVAL_REQUIRED", map[string]any{
				"order_id":   "ORD-10087",
				"kind":       "approval",
				"tool_name":  "create_refund",
				"amount_cny": 1299.0,
			})
			return adkruntime.ApprovalDecision{
				Action:     adkruntime.ApprovalActionPendingApproval,
				ApprovalID: "appr-unit-1",
				Kind:       "approval",
				Summary:    "Refund ORD-10087",
			}, nil
		}
		return adkruntime.ApprovalDecision{Action: adkruntime.ApprovalActionAllow}, nil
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
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			text.WriteString(tc.Delta)
		}
	}

	if len(primary.requests) != 1 {
		t.Fatalf("expected exactly 1 LLM call before early termination, got %d", len(primary.requests))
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
	for _, want := range []string{"ORD-10086", "return", "¥500", "Confirm"} {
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

	zhInvConfirm := buildTerminalFollowup(false, "awaiting_approval", map[string]any{
		"order_id":   "ORD-10086",
		"item_name":  "无线降噪耳机 Pro",
		"kind":       "confirmation",
		"tool_name":  "request_invoice",
		"amount_cny": 199.0,
	}, nil, nil)
	if strings.Contains(zhInvConfirm, "退款") || !strings.Contains(zhInvConfirm, "电子发票确认单") {
		t.Fatalf("unexpected zh request_invoice followup: %s", zhInvConfirm)
	}

	enInvApproval := buildTerminalFollowup(true, "awaiting_approval", map[string]any{
		"order_id":   "GLB-10086",
		"kind":       "approval",
		"tool_name":  "request_invoice",
		"amount_cny": 199.0,
	}, nil, nil)
	if strings.Contains(enInvApproval, "refund") || !strings.Contains(enInvApproval, "human approval") {
		t.Fatalf("unexpected en invoice approval followup: %s", enInvApproval)
	}

	zhRedFlush := buildTerminalFollowup(false, "awaiting_approval", map[string]any{
		"order_id":  "ORD-10086",
		"kind":      "confirmation",
		"tool_name": "red_flush_invoice",
	}, nil, nil)
	if strings.Contains(zhRedFlush, "退款") || !strings.Contains(zhRedFlush, "红冲重开") {
		t.Fatalf("unexpected zh red_flush_invoice followup: %s", zhRedFlush)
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

	rawSSE, err := MarshalAGUISSE(NewTextMessageContentEvent("msg-1", "hello"))
	if err != nil {
		t.Fatalf("MarshalAGUISSE: %v", err)
	}
	s := string(rawSSE)
	if !strings.HasPrefix(s, "id: ") || !strings.Contains(s, "\ndata: ") || !strings.HasSuffix(s, "\n\n") {
		t.Fatalf("malformed SSE frame: %q", s)
	}
	_, dataPart, ok := strings.Cut(s, "data: ")
	if !ok {
		t.Fatalf("missing data prefix in %q", s)
	}
	decoded, err := DecodeAGUIEvent([]byte(strings.TrimSuffix(dataPart, "\n\n")))
	if err != nil {
		t.Fatalf("DecodeAGUIEvent: %v", err)
	}
	tc, ok := decoded.(*aguievents.TextMessageContentEvent)
	if !ok || tc.Delta != "hello" {
		t.Fatalf("unexpected decoded SSE event: %+v", decoded)
	}
}

type fakeConversationStore struct {
	mu       sync.Mutex
	messages []sqlc.Message
	appended []sqlc.Message
}

func (s *fakeConversationStore) ListMessages(_ context.Context, _, _ uuid.UUID) ([]sqlc.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.Message, len(s.messages))
	copy(out, s.messages)
	return out, nil
}

func (s *fakeConversationStore) AppendMessage(_ context.Context, _, _ uuid.UUID, role, _, content string, _ map[string]any) (sqlc.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := sqlc.Message{Role: role, Content: content}
	s.messages = append(s.messages, msg)
	s.appended = append(s.appended, msg)
	return msg, nil
}

func TestEngineRunStreamMultiTurnHistoryAndPersistence(t *testing.T) {
	store := &fakeConversationStore{}
	convID := uuid.New()

	var secondTurnReqContents int
	primary := &fakeADKModel{
		name: "primary-m",
		steps: []fakeADKStep{
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{
						Content:      genai.NewContentFromText("已记录您的退货订单 ORD-7788。", genai.RoleModel),
						TurnComplete: true,
					},
				}, nil
			},
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				secondTurnReqContents = len(req.Contents)
				return []*model.LLMResponse{
					{
						Content: genai.NewContentFromText("好的，已结合您的历史记录继续跟进退货申请。", genai.RoleModel),
						Partial: true,
					},
					{
						Content: genai.NewContentFromText("好的，已结合您的历史记录继续跟进退货申请。", genai.RoleModel),
						UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
							PromptTokenCount:     30,
							CandidatesTokenCount: 15,
						},
						TurnComplete: true,
					},
				}, nil
			},
		},
	}

	router := mustTestRouter(t, primary, nil, nil)
	engine := NewEngine(router, store)
	engine.Configure(EngineOptions{
		ADKSessionService: session.InMemoryService(),
	})

	wsID := uuid.New()
	for _, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		ActiveADKSessionID: convID.String(),
		BuyerExternalID:    "buyer-multiturn",
		UserMessage:        "我的退货订单是 ORD-7788",
	}) {
		if err != nil {
			t.Fatalf("turn 1 stream error: %v", err)
		}
	}

	var finalText strings.Builder
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		ActiveADKSessionID: convID.String(),
		BuyerExternalID:    "buyer-multiturn",
		UserMessage:        "请继续跟进我的退货",
	}) {
		if err != nil {
			t.Fatalf("unexpected stream error: %v", err)
		}
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			finalText.WriteString(tc.Delta)
		}
	}

	if secondTurnReqContents < 3 {
		t.Fatalf("expected turn 2 LLM request to include persistent ADK session history (>=3 contents), got %d", secondTurnReqContents)
	}
	if finalText.String() != "好的，已结合您的历史记录继续跟进退货申请。" {
		t.Fatalf("unexpected assistant text: %q", finalText.String())
	}
	if len(store.appended) != 2 || store.appended[1].Role != "assistant" || store.appended[1].Content != finalText.String() {
		t.Fatalf("expected assistant replies persisted via ConversationStore, got %+v", store.appended)
	}
}

func TestResilientRouterMultiProviderSelection(t *testing.T) {
	cases := []struct {
		raw  adkruntime.ProviderKind
		want adkruntime.ProviderKind
	}{
		{adkruntime.ProviderOpenAICompletions, adkruntime.ProviderOpenAICompletions},
		{adkruntime.ProviderOpenAIResponses, adkruntime.ProviderOpenAIResponses},
		{adkruntime.ProviderAnthropic, adkruntime.ProviderAnthropic},
		{adkruntime.ProviderKind("google"), adkruntime.ProviderGemini},
	}
	for _, tc := range cases {
		llm, err := adkruntime.NewProviderModel(t.Context(), adkruntime.ModelConfig{
			Provider:  tc.raw,
			APIKey:    "k-test",
			ModelName: "m-test",
		})
		if err != nil {
			t.Fatalf("NewProviderModel(%q): %v", tc.raw, err)
		}
		r, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
			Provider: tc.raw,
			Primary:  llm,
		})
		if err != nil {
			t.Fatalf("NewResilientRouter(%q): %v", tc.raw, err)
		}
		if got := r.ProviderKind(); got != tc.want {
			t.Errorf("Provider %q -> ProviderKind() = %q, want %q", tc.raw, got, tc.want)
		}
		if r.PrimaryModel() == nil || r.PrimaryModel().Name() != "m-test" {
			t.Errorf("Provider %q -> PrimaryModel() invalid: %v", tc.raw, r.PrimaryModel())
		}
	}
}

func TestEncodeToolOutputTruncation(t *testing.T) {
	// encodeToolOutput preserves non-error payloads without duplicate 4000-rune truncation;
	// GuardrailPlugin enforces the single 4000-rune truncation + redaction pass in Engine runs.
	huge := strings.Repeat("订单明细信息", 1200) // 7200 runes > maxToolOutputRunes (4000)
	out, isErr := encodeToolOutput(huge, nil)
	if isErr || out["result"] != huge {
		t.Fatalf("expected non-error map normalization without double truncation, got isErr=%v", isErr)
	}

	hugeErr := errors.New(strings.Repeat("upstream error ", 80))
	errOut, isErr := encodeToolOutput(nil, hugeErr)
	rawErr, _ := json.Marshal(errOut)
	if !isErr || !strings.Contains(string(rawErr), "[truncated:") {
		t.Fatalf("expected truncated error JSON output, got (%q, %v)", string(rawErr), isErr)
	}
}

func TestTransientAPIErrorRetryAndNonRetryableAuthError(t *testing.T) {
	t.Run("retries 429 rate_limited without falling back", func(t *testing.T) {
		calls := 0
		primary := &fakeADKModel{
			name: "primary-m",
			steps: []fakeADKStep{
				func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
					calls++
					return nil, &openai.Error{
						StatusCode: http.StatusTooManyRequests,
						Message:    "slow down",
					}
				},
				func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
					calls++
					return []*model.LLMResponse{
						{
							Content:      genai.NewContentFromText("重试后成功回复", genai.RoleModel),
							TurnComplete: true,
						},
					}, nil
				},
			},
		}
		fallback := &fakeADKModel{name: "fallback-m"}
		router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
			Primary:        primary,
			Fallback:       fallback,
			RetryBaseDelay: time.Millisecond,
		})
		if err != nil {
			t.Fatalf("NewResilientRouter: %v", err)
		}
		engine := NewEngine(router, nil)

		var out string
		for ev, err := range engine.RunStream(t.Context(), RunInput{
			WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "查询政策",
		}) {
			if err != nil {
				t.Fatalf("unexpected error after transient retry: %v", err)
			}
			if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
				out += tc.Delta
			}
		}
		if calls != 2 || out != "重试后成功回复" {
			t.Fatalf("calls=%d out=%q, want 2 and 重试后成功回复", calls, out)
		}
		if len(fallback.requests) != 0 {
			t.Fatalf("fallback should not be invoked when 429 retry succeeds")
		}
	})

	t.Run("does not retry 401 authentication error", func(t *testing.T) {
		calls := 0
		primary := &fakeADKModel{
			name: "primary-m",
			steps: []fakeADKStep{
				func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
					calls++
					return nil, &openai.Error{
						StatusCode: http.StatusUnauthorized,
						Message:    "invalid key",
					}
				},
			},
		}
		router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
			Primary:        primary,
			RetryBaseDelay: time.Millisecond,
		})
		if err != nil {
			t.Fatalf("NewResilientRouter: %v", err)
		}
		engine := NewEngine(router, nil)

		var gotErr error
		for _, err := range engine.RunStream(t.Context(), RunInput{
			WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "查询政策",
		}) {
			if err != nil {
				gotErr = err
			}
		}
		if gotErr == nil || calls != 1 {
			t.Fatalf("calls=%d gotErr=%v, want 1 call and auth error", calls, gotErr)
		}
	})
}

func TestEmptyModelResponseTriggersFallback(t *testing.T) {
	primary := &fakeADKModel{
		name: "primary-m",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{TurnComplete: true},
				}, nil
			},
		},
	}
	fallback := &fakeADKModel{
		name: "fallback-m",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{
						Content:      genai.NewContentFromText("备用模型已正常回复", genai.RoleModel),
						TurnComplete: true,
					},
				}, nil
			},
		},
	}
	router := mustTestRouter(t, primary, nil, fallback)
	engine := NewEngine(router, nil)

	var out string
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "请问运费险怎么赔",
	}) {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			out += tc.Delta
		}
	}
	if out != "备用模型已正常回复" {
		t.Fatalf("out = %q, want 备用模型已正常回复", out)
	}
}

func TestTextLoopSentinelHaltsRepetition(t *testing.T) {
	phrase := "请稍等我正在为您核实订单信息，"
	primary := &fakeADKModel{
		name: "looping-m",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				resps := make([]*model.LLMResponse, 0, 8)
				for range 8 {
					resps = append(resps, &model.LLMResponse{
						Content: genai.NewContentFromText(phrase, genai.RoleModel),
						Partial: true,
					})
				}
				return resps, nil
			},
		},
	}

	engine := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
	var contentEvents int
	var out strings.Builder
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "帮我查一下订单",
	}) {
		if err != nil {
			t.Fatalf("RunStream unexpected error: %v", err)
		}
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			contentEvents++
			out.WriteString(tc.Delta)
		}
	}
	if contentEvents != 5 || strings.Count(out.String(), phrase) != 5 {
		t.Fatalf("expected StreamHygieneModel to halt on 6th repetition after 5 emits; events=%d text=%q", contentEvents, out.String())
	}
}

func TestParallelReadOnlyToolBatchPreservesOrder(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})

	type orderIn struct {
		OrderID string `json:"order_id"`
	}
	queryOrder := MustNewTool("query_order", "query order", func(_ context.Context, in orderIn) (map[string]any, error) {
		started <- "order"
		<-release
		return map[string]any{"order_id": in.OrderID, "status": "shipped"}, nil
	})
	queryShipping := MustNewTool("query_shipping", "query shipping", func(_ context.Context, in orderIn) (map[string]any, error) {
		started <- "shipping"
		<-release
		return map[string]any{"order_id": in.OrderID, "carrier": "SF"}, nil
	})

	go func() {
		// Both read-only tools MUST enter concurrently before either finishes.
		<-started
		<-started
		close(release)
	}()

	primary := &fakeADKModel{
		name: "primary-m",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{
					{
						Content: &genai.Content{
							Role: genai.RoleModel,
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "c-order",
										Name: "query_order",
										Args: map[string]any{"order_id": "ORD-1"},
									},
								},
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "c-ship",
										Name: "query_shipping",
										Args: map[string]any{"order_id": "ORD-1"},
									},
								},
							},
						},
						TurnComplete: true,
					},
				}, nil
			},
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				last := req.Contents[len(req.Contents)-1]
				if len(last.Parts) != 2 || last.Parts[0].FunctionResponse == nil || last.Parts[1].FunctionResponse == nil {
					t.Fatalf("expected 2 function response parts in order, got %+v", last)
				}
				if last.Parts[0].FunctionResponse.ID != "c-order" || last.Parts[1].FunctionResponse.ID != "c-ship" {
					t.Fatalf("tool result order broken: got %s, %s", last.Parts[0].FunctionResponse.ID, last.Parts[1].FunctionResponse.ID)
				}
				return []*model.LLMResponse{
					{
						Content:      genai.NewContentFromText("订单与物流已并行查清", genai.RoleModel),
						TurnComplete: true,
					},
				}, nil
			},
		},
	}

	router := mustTestRouter(t, primary, nil, nil)
	engine := NewEngine(router, nil)
	engine.RegisterTool(queryOrder)
	engine.RegisterTool(queryShipping)

	var endOrder []string
	var finalText strings.Builder
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "查一下 ORD-1 订单和物流",
	}) {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		switch e := ev.(type) {
		case *aguievents.ToolCallEndEvent:
			endOrder = append(endOrder, e.ToolCallID)
		case *aguievents.TextMessageContentEvent:
			finalText.WriteString(e.Delta)
		}
	}
	if len(endOrder) != 2 || endOrder[0] != "c-order" || endOrder[1] != "c-ship" {
		t.Fatalf("TOOL_CALL_END order = %v, want [c-order c-ship]", endOrder)
	}
	if finalText.String() != "订单与物流已并行查清" {
		t.Fatalf("finalText = %q", finalText.String())
	}
}

func TestLoadConversationWindowCoalescesPendingVisitorMessages(t *testing.T) {
	t.Parallel()

	wsID := uuid.New()
	convID := uuid.New()
	store := &fakeConversationStore{
		messages: []sqlc.Message{
			{Role: "visitor", Content: "早期问题"},
			{Role: "system", Content: "context cleared"},
			{Role: "visitor", Content: "P0"},
			{Role: "visitor", Content: "P1"},
			{Role: "visitor", Content: "P2"},
			{Role: "visitor", Content: "P3"},
			{Role: "visitor", Content: "P4"},
			{Role: "visitor", Content: "P4"}, // duplicate
			{Role: "visitor", Content: "P5"},
			{Role: "visitor", Content: "P6"}, // current message
		},
	}
	engine := NewEngine(nil, store)

	// 1. coalescePending=false preserves curMsg verbatim.
	effNoCoalesce, latest, recent := engine.loadConversationWindow(t.Context(), wsID, convID, "P6", false)
	if effNoCoalesce != "P6" {
		t.Fatalf("coalescePending=false eff = %q, want %q", effNoCoalesce, "P6")
	}
	if latest != "P5" || len(recent) != 3 {
		t.Fatalf("unexpected recent queries: latest=%q recent=%v", latest, recent)
	}

	// 2. coalescePending=true merges trailing visitor messages chronologically after system boundary,
	// deduplicates, avoids duplicating curMsg (including substring match), and caps prior entries at 5.
	effCoalesce, _, _ := engine.loadConversationWindow(t.Context(), wsID, convID, "P6", true)
	want := "P1\nP2\nP3\nP4\nP5\nP6"
	if effCoalesce != want {
		t.Fatalf("coalescePending=true eff = %q, want %q", effCoalesce, want)
	}

	// 3. Substring already present in attachment-enriched curMsg is not duplicated.
	effSub, _, _ := engine.loadConversationWindow(t.Context(), wsID, convID, "P6\n\n【图片解析】详情", true)
	if effSub != "P1\nP2\nP3\nP4\nP5\nP6\n\n【图片解析】详情" {
		t.Fatalf("coalescePending substring dedup eff = %q", effSub)
	}
}
