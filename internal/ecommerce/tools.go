package ecommerce

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/google/uuid"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/tool"
	"github.com/microsoft/agent-framework-go/tool/functool"
)

type queryOrderInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID such as ORD-10086"`
}

type refundInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to refund"`
	Reason  string `json:"reason" jsonschema:"Customer reason for refund"`
}

type returnInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to return"`
	Reason  string `json:"reason" jsonschema:"Customer reason for return"`
}

// RegisterTools registers read and write e-commerce tools plus the sequencing & two-tier approval middleware on engine.
func RegisterTools(engine *assistant.Engine, ecom Provider, approvals *ledger.ApprovalService) {
	queryOrderTool := functool.MustNew(functool.Config{
		Name:        "query_order",
		Description: "Look up an e-commerce order owned by the current Visitor by order_id.",
	}, func(ctx context.Context, in queryOrderInput) (map[string]any, error) {
		tc, _ := assistant.TurnContextFrom(ctx)
		ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID)
		if err != nil {
			return nil, err
		}
		card := OrderCardPayload(ord)
		if tc.RecordCard != nil {
			tc.RecordCard(card)
		}
		return card, nil
	})

	queryShippingTool := functool.MustNew(functool.Config{
		Name:        "query_shipping",
		Description: "Look up carrier and shipping tracking status for an order owned by the current Visitor.",
	}, func(ctx context.Context, in queryOrderInput) (map[string]any, error) {
		tc, _ := assistant.TurnContextFrom(ctx)
		res, err := ecom.QueryShipping(ctx, tc.BuyerExternalID, in.OrderID)
		if err == nil && tc.RecordCard != nil {
			if ord, oErr := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID); oErr == nil {
				tc.RecordCard(OrderCardPayload(ord))
			}
		}
		return res, err
	})

	createRefundTool := functool.MustNew(functool.Config{
		Name:        "create_refund",
		Description: "Request a refund for a delivered order. Always requires Confirmation (<= 500 CNY) or Operator Approval (> 500 CNY).",
	}, func(_ context.Context, in refundInput) (map[string]any, error) {
		// Intercepted by SequencingAndApprovalMiddleware before execution.
		return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
	})

	createReturnTool := functool.MustNew(functool.Config{
		Name:        "create_return",
		Description: "Request a return shipping authorization for a delivered order. Requires Confirmation or Operator Approval.",
	}, func(_ context.Context, in returnInput) (map[string]any, error) {
		return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
	})

	for _, t := range []tool.Tool{queryOrderTool, queryShippingTool, createRefundTool, createReturnTool} {
		engine.RegisterTool(t)
	}

	engine.RegisterFunctionMiddleware(sequencingAndApprovalMiddleware(ecom, approvals))
}

func sequencingAndApprovalMiddleware(ecom Provider, approvals *ledger.ApprovalService) agent.FunctionInvocationMiddleware {
	return func(next func(context.Context, *agent.FunctionInvocationContext) (any, error), ctx context.Context, fctx *agent.FunctionInvocationContext) (any, error) {
		toolName := fctx.Function.Name()
		if toolName != "create_refund" && toolName != "create_return" {
			return next(ctx, fctx)
		}

		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok {
			return nil, fmt.Errorf("missing turn context for write tool %s", toolName)
		}

		var args map[string]any
		if err := json.Unmarshal([]byte(fctx.Arguments), &args); err != nil {
			return nil, fmt.Errorf("parse write tool arguments: %w", err)
		}
		orderID := fmt.Sprint(args["order_id"])
		reason := fmt.Sprint(args["reason"])

		// Sequencing guardrail: verify order exists and belongs to the current Visitor BEFORE requesting approval.
		ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, orderID)
		if err != nil {
			return map[string]any{
				"blocked": true,
				"error":   err.Error(),
			}, nil
		}

		kind := ledger.KindConfirmation
		summary := fmt.Sprintf("申请退款/退货：订单 %s（%s，金额 ¥%.2f，原因：%s）", ord.OrderID, ord.ItemName, ord.AmountCNY, reason)
		if ord.AmountCNY > ledger.AutonomousRefundLimitCNY {
			kind = ledger.KindApproval
			summary = fmt.Sprintf("超限额人工审批（>¥%.0f）：订单 %s（%s，金额 ¥%.2f，原因：%s）",
				ledger.AutonomousRefundLimitCNY, ord.OrderID, ord.ItemName, ord.AmountCNY, reason)
		}

		rec, err := approvals.RequestApproval(
			ctx,
			tc.WorkspaceID,
			tc.ConversationID,
			kind,
			fctx.CallID,
			toolName,
			summary,
			args,
			tc.BuyerExternalID,
		)
		if err != nil {
			return nil, err
		}

		appID := uuid.UUID(rec.ID.Bytes).String()
		if tc.SetOutcome != nil {
			tc.SetOutcome("awaiting_approval")
		}
		if tc.EmitCustom != nil {
			tc.EmitCustom("APPROVAL_REQUIRED", map[string]any{
				"approval_id":  appID,
				"kind":         string(kind),
				"tool_name":    toolName,
				"order_id":     ord.OrderID,
				"item_name":    ord.ItemName,
				"order_status": ord.Status,
				"amount_cny":   ord.AmountCNY,
				"summary":      summary,
			})
		}

		// Pause the MAF tool loop immediately without executing the side effect yet.
		fctx.Terminate = true
		return map[string]any{
			"status":      "awaiting_approval",
			"approval_id": appID,
			"kind":        string(kind),
			"summary":     summary,
		}, nil
	}
}
