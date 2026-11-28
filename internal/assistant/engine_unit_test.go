package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/tool/functool"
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
	queryTool := functool.MustNew(functool.Config{Name: "query_order", Description: "read"}, func(context.Context, struct{}) (string, error) { return "", nil })
	writeTool := functool.MustNew(functool.Config{Name: "create_refund", Description: "write"}, func(context.Context, struct{}) (string, error) { return "", nil })

	calls := 0
	next := func(context.Context, *agent.FunctionInvocationContext) (any, error) {
		calls++
		return map[string]any{"order_id": "ORD-10086", "amount_cny": 199.0}, nil
	}

	// First call executes next.
	f1 := &agent.FunctionInvocationContext{Function: queryTool, Arguments: `{"order_id":"ORD-10086"}`}
	res1, err := mw(next, context.Background(), f1)
	if err != nil || calls != 1 {
		t.Fatalf("first read call: err=%v calls=%d", err, calls)
	}
	if _, dedup := res1.(map[string]any)["already_fetched"]; dedup {
		t.Fatalf("first call must not be marked already_fetched")
	}

	// Identical second call is deduped without invoking next.
	f2 := &agent.FunctionInvocationContext{Function: queryTool, Arguments: ` {"order_id":"ORD-10086"} `}
	res2, err := mw(next, context.Background(), f2)
	if err != nil || calls != 1 {
		t.Fatalf("duplicate read call: err=%v calls=%d (want 1)", err, calls)
	}
	m2, _ := res2.(map[string]any)
	if already, _ := m2["already_fetched"].(bool); !already {
		t.Fatalf("expected already_fetched=true on duplicate call, got %+v", res2)
	}

	// Different arguments bypass cache.
	f3 := &agent.FunctionInvocationContext{Function: queryTool, Arguments: `{"order_id":"ORD-10087"}`}
	if _, err := mw(next, context.Background(), f3); err != nil || calls != 2 {
		t.Fatalf("distinct args call: err=%v calls=%d (want 2)", err, calls)
	}

	// Write tool is never deduped.
	w1 := &agent.FunctionInvocationContext{Function: writeTool, Arguments: `{"order_id":"ORD-10086"}`}
	_, _ = mw(next, context.Background(), w1)
	_, _ = mw(next, context.Background(), w1)
	if calls != 4 {
		t.Fatalf("write tool calls = %d, want 4", calls)
	}

	// Failed read tool call is not cached.
	errCalls := 0
	failNext := func(context.Context, *agent.FunctionInvocationContext) (any, error) {
		errCalls++
		return nil, errors.New("upstream timeout")
	}
	fErr := &agent.FunctionInvocationContext{Function: queryTool, Arguments: `{"order_id":"ORD-ERR"}`}
	_, _ = mw(failNext, context.Background(), fErr)
	_, _ = mw(failNext, context.Background(), fErr)
	if errCalls != 2 {
		t.Fatalf("errored read calls = %d, want 2 (must not cache errors)", errCalls)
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
