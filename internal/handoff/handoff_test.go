package handoff

import (
	"context"
	"errors"
	"testing"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/google/uuid"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/tool/functool"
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
}

func TestTerminationMiddlewareBehavior(t *testing.T) {
	escalateTool := functool.MustNew(functool.Config{
		Name:        "escalate_to_human",
		Description: "test stub",
	}, func(ctx context.Context, _ struct{}) (string, error) {
		return "ok", nil
	})
	otherTool := functool.MustNew(functool.Config{
		Name:        "query_order",
		Description: "test stub",
	}, func(ctx context.Context, _ struct{}) (string, error) {
		return "ok", nil
	})

	mw := func(
		next func(context.Context, *agent.FunctionInvocationContext) (any, error),
		ctx context.Context,
		fctx *agent.FunctionInvocationContext,
	) (any, error) {
		res, err := next(ctx, fctx)
		if fctx.Function.Name() == "escalate_to_human" && err == nil {
			fctx.Terminate = true
		}
		return res, err
	}

	// 1. Successful escalate_to_human sets Terminate=true.
	fctx := &agent.FunctionInvocationContext{Function: escalateTool}
	if _, err := mw(func(context.Context, *agent.FunctionInvocationContext) (any, error) {
		return map[string]any{"status": "handed_off"}, nil
	}, context.Background(), fctx); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fctx.Terminate {
		t.Fatalf("expected Terminate=true after successful escalate_to_human")
	}

	// 2. Failed escalate_to_human does NOT terminate early.
	fctxErr := &agent.FunctionInvocationContext{Function: escalateTool}
	if _, err := mw(func(context.Context, *agent.FunctionInvocationContext) (any, error) {
		return nil, errors.New("db write failed")
	}, context.Background(), fctxErr); err == nil {
		t.Fatalf("expected error to propagate")
	}
	if fctxErr.Terminate {
		t.Fatalf("expected Terminate=false when escalate_to_human errors")
	}

	// 3. Non-handoff tool does NOT set Terminate=true.
	fctxOther := &agent.FunctionInvocationContext{Function: otherTool}
	if _, err := mw(func(context.Context, *agent.FunctionInvocationContext) (any, error) {
		return map[string]any{"order_id": "ORD-10086"}, nil
	}, context.Background(), fctxOther); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fctxOther.Terminate {
		t.Fatalf("expected Terminate=false for non-handoff tool")
	}
}
