package evalstudio

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
	"google.golang.org/genai"
)

type replayStubLLM struct {
	inspect func(*model.LLMRequest)
	step    atomic.Int32
}

func (s *replayStubLLM) Name() string                     { return "replay-stub" }
func (s *replayStubLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (s *replayStubLLM) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		n := s.step.Add(1)
		switch n {
		case 1:
			yield(&model.LLMResponse{
				Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{
						ID:   "call-query-1",
						Name: "query_order",
						Args: map[string]any{"order_id": "ORD-SIM-100"},
					},
				}}},
				TurnComplete: true,
			}, nil)
		case 2:
			if s.inspect != nil {
				s.inspect(req)
			}
			yield(&model.LLMResponse{
				Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{
						ID:   "call-refund-1",
						Name: "create_refund",
						Args: map[string]any{"order_id": "ORD-SIM-100", "reason": "damaged"},
					},
				}}},
				TurnComplete: true,
			}, nil)
		default:
			yield(&model.LLMResponse{
				Content:      genai.NewContentFromText("I have submitted a simulated refund request for ORD-SIM-100.", genai.RoleModel),
				TurnComplete: true,
			}, nil)
		}
	}
}

func TestSafeMockReplay_InterceptsWriteToolsWithoutSideEffects(t *testing.T) {
	var realWriteCalled atomic.Int32
	var readToolCalled atomic.Int32

	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary: &replayStubLLM{},
	})
	if err != nil {
		t.Fatal(err)
	}
	baseEngine := assistant.NewEngine(router, nil)

	type orderArgs struct {
		OrderID string `json:"order_id"`
	}
	baseEngine.RegisterTool(assistant.MustNewTool("query_order", "Read order details", func(_ context.Context, in orderArgs) (map[string]any, error) {
		readToolCalled.Add(1)
		return map[string]any{"order_id": in.OrderID, "status": "delivered"}, nil
	}))
	baseEngine.RegisterTool(assistant.MustNewTool("create_refund", "Real refund mutation", func(_ context.Context, in orderArgs) (map[string]any, error) {
		realWriteCalled.Add(1)
		return map[string]any{"order_id": in.OrderID, "status": "real_db_mutation"}, nil
	}))

	svc := NewService(nil, nil, baseEngine)
	wsID := uuid.New()
	convID := uuid.New()
	msgs := []sqlc.Message{
		{Role: "visitor", Content: "Please refund my order ORD-SIM-100 because it arrived damaged."},
		{Role: "assistant", Content: "Old unhelpful reply."},
	}

	resp, err := svc.replayOverMessages(context.Background(), wsID, uuid.New(), "buyer-sim", nil, nil, nil, msgs, ReplayRequest{
		ConversationID:  convID,
		CandidatePrompt: "Always check order first and create refund cleanly.",
	})
	if err != nil {
		t.Fatalf("replayOverMessages failed: %v", err)
	}
	if realWriteCalled.Load() != 0 {
		t.Fatalf("real create_refund handler MUST NOT be invoked during Safe Mock Replay, got %d calls", realWriteCalled.Load())
	}
	if readToolCalled.Load() != 1 {
		t.Fatalf("expected live read-only query_order call, got %d", readToolCalled.Load())
	}
	if resp.Summary.TotalTurns != 1 || resp.Summary.ChangedTurns != 1 || resp.Summary.SimulatedTools != 1 {
		t.Fatalf("unexpected replay summary: %+v", resp.Summary)
	}
	if len(resp.Turns[0].SimulatedWriteTools) != 1 || resp.Turns[0].SimulatedWriteTools[0].ToolName != "create_refund" {
		t.Fatalf("expected simulated create_refund capture, got %+v", resp.Turns[0].SimulatedWriteTools)
	}
	if !strings.Contains(resp.Turns[0].ReplayAssistant, "ORD-SIM-100") {
		t.Fatalf("unexpected replay text: %q", resp.Turns[0].ReplayAssistant)
	}
}

type cloneReplayStubLLM struct {
	step atomic.Int32
}

func (s *cloneReplayStubLLM) Name() string                     { return "clone-replay-stub" }
func (s *cloneReplayStubLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (s *cloneReplayStubLLM) GenerateContent(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		if s.step.Add(1) == 1 {
			yield(&model.LLMResponse{
				Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{
						ID:   "call-refund-clone",
						Name: "create_refund",
						Args: map[string]any{"order_id": "ORD-CLONE-1", "reason": "damaged"},
					},
				}}},
				TurnComplete: true,
			}, nil)
			return
		}
		yield(&model.LLMResponse{
			Content:      genai.NewContentFromText("Call 13812345678 for order ORD-CLONE-1 follow-up.", genai.RoleModel),
			TurnComplete: true,
		}, nil)
	}
}

func TestCloneForReplay_PreservesProvidersAndOmitsApprovalGate(t *testing.T) {
	var approvalCalled, skillCalled, wsAPICalled atomic.Int32

	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary: &cloneReplayStubLLM{},
	})
	if err != nil {
		t.Fatal(err)
	}
	baseEngine := assistant.NewEngine(router, nil)

	type refundArgs struct {
		OrderID string `json:"order_id"`
	}
	baseEngine.RegisterTool(assistant.MustNewTool("create_refund", "Real refund", func(_ context.Context, _ refundArgs) (map[string]any, error) {
		return nil, errors.New("real write tool must not execute")
	}))
	baseEngine.Configure(assistant.EngineOptions{
		ApprovalGate: func(_ agent.Context, _ string, _ map[string]any) (adkruntime.ApprovalDecision, error) {
			approvalCalled.Add(1)
			return adkruntime.ApprovalDecision{}, errors.New("approval gate must not run during replay")
		},
		SkillSourceFactory: func(wsID uuid.UUID) skill.Source {
			skillCalled.Add(1)
			return adkruntime.NewMergedSkillSource(adkruntime.MergedSkillSourceConfig{
				WorkspaceID: wsID.String(),
			})
		},
		WorkspaceAPIToolsProvider: func(_ context.Context, _ uuid.UUID) ([]tool.Tool, error) {
			wsAPICalled.Add(1)
			return nil, nil
		},
		GuardPolicyProvider: func(_ context.Context, _ uuid.UUID) assistant.TurnGuardPolicy {
			return assistant.TurnGuardPolicy{PIIMaskingEnabled: true}
		},
	})

	svc := NewService(nil, nil, baseEngine)
	msgs := []sqlc.Message{
		{Role: "visitor", Content: "Please refund ORD-CLONE-1."},
		{Role: "assistant", Content: "Old reply."},
	}

	resp, err := svc.replayOverMessages(context.Background(), uuid.New(), uuid.New(), "buyer-clone", nil, nil, nil, msgs, ReplayRequest{
		ConversationID:  uuid.New(),
		CandidatePrompt: "Simulate write tools safely.",
	})
	if err != nil {
		t.Fatalf("replayOverMessages failed: %v", err)
	}
	if approvalCalled.Load() != 0 {
		t.Fatalf("expected ApprovalGate to be omitted on replay clone, got %d calls", approvalCalled.Load())
	}
	if skillCalled.Load() != 1 || wsAPICalled.Load() != 1 {
		t.Fatalf("expected SkillSourceFactory (got %d) and WorkspaceAPIToolsProvider (got %d) to be preserved", skillCalled.Load(), wsAPICalled.Load())
	}
	if resp.Summary.SimulatedTools != 1 {
		t.Fatalf("expected 1 simulated write tool call, got %d", resp.Summary.SimulatedTools)
	}
	if strings.Contains(resp.Turns[0].ReplayAssistant, "13812345678") || !strings.Contains(resp.Turns[0].ReplayAssistant, "138****5678") {
		t.Fatalf("expected cloned GuardPolicyProvider PII masking on replay output, got %q", resp.Turns[0].ReplayAssistant)
	}
}

func TestSafeMockReplay_FaultInjectionModes(t *testing.T) {
	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary: &replayStubLLM{},
	})
	if err != nil {
		t.Fatal(err)
	}
	baseEngine := assistant.NewEngine(router, nil)

	type orderArgs struct {
		OrderID string `json:"order_id"`
	}
	var gotTrackingPresent atomic.Bool
	baseEngine.RegisterTool(assistant.MustNewTool("query_order", "Read order details", func(_ context.Context, in orderArgs) (map[string]any, error) {
		return map[string]any{
			"order_id":    in.OrderID,
			"status":      "delivered",
			"tracking_no": "SF-FULL-12345",
			"carrier":     "顺丰速运",
		}, nil
	}))
	baseEngine.RegisterTool(assistant.MustNewTool("create_refund", "Real refund", func(_ context.Context, _ orderArgs) (map[string]any, error) {
		return nil, errors.New("real write must not run")
	}))

	// Verify read-tool partial field degradation wrapper strips carrier/tracking_no cleanly.
	var wrappedRead assistant.Tool
	for _, tl := range baseEngine.BaseTools() {
		if tl.Name() == "query_order" {
			wrappedRead = wrapPartialFieldReadTool(tl)
		}
	}
	rawPartial, err := wrappedRead.Execute(context.Background(), json.RawMessage(`{"order_id":"ORD-10086"}`))
	if err != nil {
		t.Fatalf("wrapped partial read error: %v", err)
	}
	mPartial, _ := rawPartial.(map[string]any)
	if _, hasTracking := mPartial["tracking_no"]; hasTracking || mPartial["partial_response"] != true {
		t.Fatalf("expected stripped tracking_no and partial_response=true, got %+v", mPartial)
	}
	if _, hasFull := mPartial["order_id"]; !hasFull || gotTrackingPresent.Load() {
		t.Fatalf("unexpected order_id loss in partial payload: %+v", mPartial)
	}

	svc := NewService(nil, nil, baseEngine)
	msgs := []sqlc.Message{
		{Role: "visitor", Content: "Please refund ORD-SIM-100"},
		{Role: "assistant", Content: "Old"},
	}
	resp, err := svc.replayOverMessages(context.Background(), uuid.New(), uuid.New(), "buyer-sim", nil, nil, nil, msgs, ReplayRequest{
		ConversationID: uuid.New(),
		FaultInjection: "tool_timeout_uncertain",
	})
	if err != nil {
		t.Fatalf("replayOverMessages timeout fault failed: %v", err)
	}
	if len(resp.Turns[0].SimulatedWriteTools) != 1 {
		t.Fatalf("expected 1 simulated write call, got %d", len(resp.Turns[0].SimulatedWriteTools))
	}
	simOut := resp.Turns[0].SimulatedWriteTools[0].SimulatedOutput
	if simOut["outcome_uncertain"] != true || simOut["status"] != "timeout_uncertain" {
		t.Fatalf("expected uncertain timeout output in replay fault injection, got %+v", simOut)
	}
}

func TestReplayFaultsReachADKWithoutChangingLiveTools(t *testing.T) {
	for _, mode := range []string{"tool_partial_fields", "commerce_timeout", "commerce_upstream_5xx"} {
		t.Run(mode, func(t *testing.T) {
			var seen atomic.Bool
			llm := &replayStubLLM{inspect: func(req *model.LLMRequest) {
				for _, content := range req.Contents {
					for _, part := range content.Parts {
						fr := part.FunctionResponse
						if fr == nil || fr.Name != "query_order" {
							continue
						}
						wrapped, _ := fr.Response["untrusted_tool_output"].(string)
						hasTracking := strings.Contains(wrapped, "tracking_no")
						if mode == "tool_partial_fields" {
							seen.Store(strings.Contains(wrapped, `"partial_response":true`) && !hasTracking)
						} else {
							seen.Store(strings.Contains(wrapped, `"error":`) && !hasTracking)
						}
					}
				}
			}}
			router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{Primary: llm})
			if err != nil {
				t.Fatal(err)
			}
			engine := assistant.NewEngine(router, nil)
			var reads atomic.Int32
			query := assistant.MustNewTool("query_order", "Lookup", func(context.Context, struct {
				OrderID string `json:"order_id"`
			}) (map[string]any, error) {
				reads.Add(1)
				return map[string]any{"order_id": "ORD-SIM-100", "tracking_no": "SF-12345"}, nil
			})
			engine.RegisterTool(query)
			svc := NewService(nil, nil, engine)
			res, err := svc.replayOverMessages(t.Context(), uuid.New(), uuid.New(), "buyer", nil, nil, nil, []sqlc.Message{{Role: "visitor", Content: "Check order ORD-SIM-100"}, {Role: "assistant", Content: "Old"}}, ReplayRequest{ConversationID: uuid.New(), FaultInjection: mode})
			if err != nil || !seen.Load() {
				t.Fatalf("ADK did not observe injected response: %v", err)
			}
			if mode != "tool_partial_fields" && (reads.Load() != 0 || len(res.Faults) != 1 || res.Faults[0].Target != "query_order") {
				t.Fatalf("fault leaked to live client or missed audit: %+v", res.Faults)
			}
			orig, err := query.Execute(t.Context(), nil)
			if err != nil || orig.(map[string]any)["tracking_no"] != "SF-12345" {
				t.Fatal("base tool modified")
			}
		})
	}
}
