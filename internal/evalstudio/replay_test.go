package evalstudio

import (
	"context"
	"iter"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type replayStubLLM struct {
	step atomic.Int32
}

func (s *replayStubLLM) Name() string                     { return "replay-stub" }
func (s *replayStubLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (s *replayStubLLM) GenerateContent(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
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

	resp, err := svc.replayOverMessages(context.Background(), wsID, uuid.New(), "buyer-sim", nil, nil, msgs, ReplayRequest{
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
