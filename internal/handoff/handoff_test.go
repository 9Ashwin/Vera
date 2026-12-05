package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

func TestIsExplicitHumanRequest(t *testing.T) {
	positives := []string{
		"转人工",
		"我要找人工客服处理这个问题",
		"帮我接人工谢谢",
		"请找客服",
		"要人工",
		"I want a human agent right now",
		"Can I talk to a human please?",
		"SPEAK TO AN AGENT",
		"  speak to a human  ",
	}
	for _, msg := range positives {
		if !IsExplicitHumanRequest(msg) {
			t.Errorf("expected IsExplicitHumanRequest(%q) == true", msg)
		}
	}

	negatives := []string{
		"",
		"   ",
		"退货运费险怎么赔付？",
		"帮我查一下订单 ORD-10086 的物流状态",
		"What is your 7-day return policy?",
		"Can you help me check order ORD-10087?",
	}
	for _, msg := range negatives {
		if IsExplicitHumanRequest(msg) {
			t.Errorf("unexpected false positive for IsExplicitHumanRequest(%q)", msg)
		}
	}
}

func TestSendOperatorReplyValidation(t *testing.T) {
	svc := NewService(nil, nil, nil, nil)
	_, err := svc.SendOperatorReply(context.Background(), auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: uuid.New(),
		SubjectID:   uuid.New(),
		Role:        auth.RoleOperator,
	}, uuid.New(), "   \n\t  ", "public")
	if err == nil {
		t.Fatalf("expected error for blank operator reply")
	}
	appErr, ok := errors.AsType[*apperror.Error](err)
	if !ok || appErr.Code != "empty_message" {
		t.Fatalf("expected apperror empty_message, got %v", err)
	}

	// Image-only operator reply passes validation and populates metadata attachments.
	att := ReplyAttachment{
		ID:        uuid.NewString(),
		Filename:  "voucher.png",
		MimeType:  "image/png",
		SizeBytes: 512,
		URL:       "/api/v1/attachments/test",
	}
	_, imgErr := svc.SendOperatorReplyWithAttachments(context.Background(), auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: uuid.New(),
		SubjectID:   uuid.New(),
		Role:        auth.RoleOperator,
	}, uuid.New(), "   ", "public", []ReplyAttachment{att})
	if appErr2, ok2 := errors.AsType[*apperror.Error](imgErr); ok2 && appErr2.Code == "empty_message" {
		t.Fatalf("expected image-only operator reply to pass empty_message validation, got %v", imgErr)
	}
	meta := buildOperatorReplyMetadata("public", "Alice", []ReplyAttachment{att})
	gotAtts, _ := meta["attachments"].([]ReplyAttachment)
	if len(gotAtts) != 1 || gotAtts[0].Filename != "voucher.png" {
		t.Fatalf("expected metadata attachments preserved, got %+v", meta)
	}
}

type scriptedHandoffLLM struct {
	calls atomic.Int32
	steps []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error)
}

func (m *scriptedHandoffLLM) Name() string                     { return "handoff-unit-llm" }
func (m *scriptedHandoffLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (m *scriptedHandoffLLM) GenerateContent(ctx context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		idx := int(m.calls.Add(1)) - 1
		if idx >= len(m.steps) {
			yield(&model.LLMResponse{Content: genai.NewContentFromText("done", genai.RoleModel), TurnComplete: true}, nil)
			return
		}
		resp, err := m.steps[idx](ctx, req)
		yield(resp, err)
	}
}

func runHandoffAgentTurn(t *testing.T, ag agent.Agent, prompt string) []*session.Event {
	t.Helper()
	sessSvc := session.InMemoryService()
	created, err := sessSvc.Create(t.Context(), &session.CreateRequest{
		AppName: adkruntime.DefaultAppName,
		UserID:  "visitor-1",
	})
	if err != nil {
		t.Fatalf("Create session: %v", err)
	}
	r, err := runner.New(runner.Config{
		AppName:        adkruntime.DefaultAppName,
		Agent:          ag,
		SessionService: sessSvc,
	})
	if err != nil {
		t.Fatalf("runner.New: %v", err)
	}
	var events []*session.Event
	for ev, rErr := range r.Run(t.Context(), "visitor-1", created.Session.ID(), genai.NewContentFromText(prompt, genai.RoleUser), agent.RunConfig{}) {
		if rErr != nil {
			t.Fatalf("runner.Run error: %v", rErr)
		}
		events = append(events, ev)
	}
	return events
}

func TestHandoffADKTermination(t *testing.T) {
	ctx := t.Context()

	// 1. RegisterTool registers escalate_to_human and encoded tool error must NOT set SkipSummarization.
	engine := assistant.NewEngine(nil, nil)
	RegisterTool(engine, nil)
	baseTools := engine.BaseTools()
	if len(baseTools) != 1 || baseTools[0].Name() != "escalate_to_human" {
		t.Fatalf("expected RegisterTool to register escalate_to_human, got %+v", baseTools)
	}
	registeredADKTool, err := assistant.ToADKTool(baseTools[0])
	if err != nil {
		t.Fatalf("ToADKTool(escalate_to_human): %v", err)
	}

	errFlowLLM := &scriptedHandoffLLM{
		steps: []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error){
			func(context.Context, *model.LLMRequest) (*model.LLMResponse, error) {
				return &model.LLMResponse{
					Content: &genai.Content{
						Role: genai.RoleModel,
						Parts: []*genai.Part{
							{FunctionCall: &genai.FunctionCall{ID: "fc-err", Name: "escalate_to_human", Args: map[string]any{"reason": "visitor_request"}}},
						},
					},
					TurnComplete: true,
				}, nil
			},
			func(context.Context, *model.LLMRequest) (*model.LLMResponse, error) {
				return &model.LLMResponse{
					Content:      genai.NewContentFromText("Unable to escalate right now.", genai.RoleModel),
					TurnComplete: true,
				}, nil
			},
		},
	}
	errAgent, err := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Model: errFlowLLM,
		Tools: []tool.Tool{registeredADKTool},
	})
	if err != nil {
		t.Fatalf("BuildSupportAgent(error case): %v", err)
	}
	errEvents := runHandoffAgentTurn(t, errAgent, "please connect human")
	if errFlowLLM.calls.Load() != 2 {
		t.Fatalf("expected 2 LLM calls when escalate_to_human returns error, got %d", errFlowLLM.calls.Load())
	}
	for _, ev := range errEvents {
		if ev.Actions.SkipSummarization {
			t.Fatal("expected SkipSummarization=false when escalate_to_human errors")
		}
	}

	// 2. Successful escalate_to_human triggers ADK AfterToolCallback SkipSummarization=true after 1 LLM call.
	okTool, err := assistant.ToADKTool(assistant.MustNewTool("escalate_to_human", "Transfer", func(context.Context, escalateToolInput) (map[string]any, error) {
		return map[string]any{"status": "handed_off", "handoff_package_id": "hp-1"}, nil
	}))
	if err != nil {
		t.Fatalf("ToADKTool(okTool): %v", err)
	}
	okFlowLLM := &scriptedHandoffLLM{
		steps: []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error){
			func(context.Context, *model.LLMRequest) (*model.LLMResponse, error) {
				return &model.LLMResponse{
					Content: &genai.Content{
						Role: genai.RoleModel,
						Parts: []*genai.Part{
							{FunctionCall: &genai.FunctionCall{ID: "fc-ok", Name: "escalate_to_human", Args: map[string]any{"reason": "visitor_request"}}},
						},
					},
					TurnComplete: true,
				}, nil
			},
			func(context.Context, *model.LLMRequest) (*model.LLMResponse, error) {
				t.Fatal("SkipSummarization=true should halt runner without a 2nd LLM turn")
				return nil, nil
			},
		},
	}
	okAgent, err := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Model: okFlowLLM,
		Tools: []tool.Tool{okTool},
	})
	if err != nil {
		t.Fatalf("BuildSupportAgent(success case): %v", err)
	}
	okEvents := runHandoffAgentTurn(t, okAgent, "please connect human")
	if okFlowLLM.calls.Load() != 1 {
		t.Fatalf("expected 1 LLM call on handoff success, got %d", okFlowLLM.calls.Load())
	}
	sawSkip := false
	for _, ev := range okEvents {
		if ev.Actions.SkipSummarization {
			sawSkip = true
		}
	}
	if !sawSkip {
		t.Fatal("expected SkipSummarization=true after successful escalate_to_human")
	}
}

func TestEscalateToolInput_FlexibleUnmarshal(t *testing.T) {
	t.Parallel()

	// 1. Standard JSON array actions_taken + object verified_entities.
	var std escalateToolInput
	if err := json.Unmarshal([]byte(`{
		"reason": "policy_exception",
		"intent": "expedite",
		"actions_taken": ["query_shipping", "query_order"],
		"verified_entities": {"order_id": "ORD-50001", "tracking_no": "JD500010002"},
		"suggested_next_step": "Check with JD"
	}`), &std); err != nil {
		t.Fatalf("standard unmarshal failed: %v", err)
	}
	if !slices.Equal(std.ActionsTaken, []string{"query_shipping", "query_order"}) || std.VerifiedEntities["order_id"] != "ORD-50001" {
		t.Fatalf("unexpected standard parse: %+v", std)
	}

	// 2. Model-emitted single string actions_taken and string verified_entities must not fail tool parsing.
	var coerced escalateToolInput
	if err := json.Unmarshal([]byte(`{
		"reason": "carrier_trace",
		"intent": "track ORD-50001",
		"actions_taken": "query_shipping(ORD-50001)",
		"verified_entities": "JD500010002",
		"suggested_next_step": "Follow up carrier"
	}`), &coerced); err != nil {
		t.Fatalf("coerced string unmarshal failed: %v", err)
	}
	if !slices.Equal(coerced.ActionsTaken, []string{"query_shipping(ORD-50001)"}) || coerced.VerifiedEntities["detail"] != "JD500010002" {
		t.Fatalf("unexpected coerced parse: %+v", coerced)
	}

	// 3. Mixed []any actions_taken and explicit null fields.
	var mixed escalateToolInput
	if err := json.Unmarshal([]byte(`{
		"reason": null,
		"intent": "handoff",
		"actions_taken": ["query_order", 123, null],
		"verified_entities": null,
		"suggested_next_step": null
	}`), &mixed); err != nil {
		t.Fatalf("mixed/null unmarshal failed: %v", err)
	}
	if !slices.Equal(mixed.ActionsTaken, []string{"query_order", "123"}) || mixed.Reason != "" || mixed.VerifiedEntities != nil {
		t.Fatalf("unexpected mixed/null parse: %+v", mixed)
	}

	// 4. RegisterTool builds valid schema including verified_entities without panicking.
	engine := assistant.NewEngine(nil, nil)
	RegisterTool(engine, nil)
	if _, err := assistant.ToADKTool(engine.BaseTools()[0]); err != nil {
		t.Fatalf("ToADKTool failed: %v", err)
	}
}
