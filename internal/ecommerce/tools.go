package ecommerce

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
)

type queryOrderInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID such as ORD-10086"`
}

type queryCatalogInput struct {
	Keyword string `json:"keyword,omitempty" jsonschema:"Optional product name, category, or keyword filter"`
	SKU     string `json:"sku,omitempty" jsonschema:"Optional exact SKU code such as SKU-ANC-PRO"`
}

type refundInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to refund"`
	Reason  string `json:"reason" jsonschema:"Customer reason for refund"`
}

type returnInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to return"`
	Reason  string `json:"reason" jsonschema:"Customer reason for return"`
}

type presentOptionsInput struct {
	OrderID  string             `json:"order_id" jsonschema:"Verified order ID such as ORD-10086"`
	Title    string             `json:"title,omitempty" jsonschema:"Optional card heading"`
	Subtitle string             `json:"subtitle,omitempty" jsonschema:"Optional concise subtitle"`
	Options  []AfterSalesOption `json:"options,omitempty" jsonschema:"Optional custom list of after-sales resolution options"`
}

// RegisterTools registers read and write e-commerce tools plus the sequencing & two-tier ADK ApprovalGate on engine.
func RegisterTools(engine *assistant.Engine, ecom Provider, approvals *ledger.ApprovalService) {
	queryOrderTool := assistant.MustNewTool(
		"query_order",
		"Look up an e-commerce order owned by the current Visitor by order_id.",
		func(ctx context.Context, in queryOrderInput) (map[string]any, error) {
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
		},
	)

	queryShippingTool := assistant.MustNewTool(
		"query_shipping",
		"Look up carrier and shipping tracking status for an order owned by the current Visitor.",
		func(ctx context.Context, in queryOrderInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			res, err := ecom.QueryShipping(ctx, tc.BuyerExternalID, in.OrderID)
			if err == nil && tc.RecordCard != nil {
				if ord, oErr := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID); oErr == nil {
					tc.RecordCard(OrderCardPayload(ord))
					tc.RecordCard(LogisticsTimelineCardPayload(ord, res))
				}
			}
			return res, err
		},
	)

	presentOptionsTool := assistant.MustNewTool(
		"present_after_sales_options",
		"Present a structured interactive after-sales resolution options card (return/refund/specialist) for a verified order so the Visitor can pick their preferred action with one tap.",
		func(ctx context.Context, in presentOptionsInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID)
			if err != nil {
				return nil, err
			}
			card := AfterSalesOptionsCardPayload(ord, in.Title, in.Subtitle, in.Options)
			if tc.RecordCard != nil {
				tc.RecordCard(card)
			}
			return map[string]any{
				"status":   "presented",
				"order_id": ord.OrderID,
				"card":     card,
			}, nil
		},
	)

	createRefundTool := assistant.MustNewTool(
		"create_refund",
		"Request a refund for a delivered order. Always requires Confirmation (<= 500 CNY) or Operator Approval (> 500 CNY).",
		func(_ context.Context, in refundInput) (map[string]any, error) {
			// Intercepted by ADK ApprovalGate BeforeToolCallback before execution.
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	createReturnTool := assistant.MustNewTool(
		"create_return",
		"Request a return shipping authorization for a delivered order. Requires Confirmation or Operator Approval.",
		func(_ context.Context, in returnInput) (map[string]any, error) {
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	queryCatalogTool := assistant.MustNewTool(
		"query_product_catalog",
		"Look up live pre-sales storefront product catalog, pricing, specs, warehouse stock availability, and warranty policies.",
		func(ctx context.Context, in queryCatalogInput) (map[string]any, error) {
			sp, ok := ecom.(StorefrontProvider)
			if !ok {
				return map[string]any{"items": []CatalogItem{}}, nil
			}
			items, err := sp.ListCatalog(ctx)
			if err != nil {
				return nil, err
			}
			sku := strings.TrimSpace(strings.ToUpper(in.SKU))
			kw := strings.TrimSpace(strings.ToLower(in.Keyword))
			filtered := make([]CatalogItem, 0, len(items))
			for _, it := range items {
				if sku != "" && !strings.EqualFold(it.SKU, sku) {
					continue
				}
				if kw != "" {
					hay := strings.ToLower(it.SKU + " " + it.ItemName + " " + it.Subtitle + " " + it.Description + " " + it.Category)
					if !strings.Contains(hay, kw) {
						continue
					}
				}
				filtered = append(filtered, it)
			}
			if len(filtered) == 0 {
				filtered = items
			}
			return map[string]any{"items": filtered, "total": len(filtered)}, nil
		},
	)

	for _, t := range []assistant.Tool{queryCatalogTool, queryOrderTool, queryShippingTool, presentOptionsTool, createRefundTool, createReturnTool} {
		engine.RegisterTool(t)
	}

	engine.SetApprovalGate(newApprovalGate(ecom, approvals))
}

func newApprovalGate(ecom Provider, approvals *ledger.ApprovalService) adkruntime.ApprovalGate {
	return func(ctx agent.Context, toolName string, args map[string]any) (adkruntime.ApprovalDecision, error) {
		if toolName != "create_refund" && toolName != "create_return" {
			return adkruntime.ApprovalDecision{Action: adkruntime.ApprovalActionAllow}, nil
		}

		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok {
			return adkruntime.ApprovalDecision{}, fmt.Errorf("missing turn context for write tool %s", toolName)
		}

		orderID := ""
		if v, exists := args["order_id"]; exists && v != nil {
			orderID = fmt.Sprint(v)
		}
		reason := ""
		if v, exists := args["reason"]; exists && v != nil {
			reason = fmt.Sprint(v)
		}

		// Sequencing guardrail: verify order exists and belongs to the current Visitor BEFORE requesting approval.
		ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, orderID)
		if err != nil {
			return adkruntime.ApprovalDecision{
				Action:  adkruntime.ApprovalActionDeny,
				Message: err.Error(),
			}, nil
		}

		kind := ledger.KindConfirmation
		action := adkruntime.ApprovalActionConfirm
		summary := fmt.Sprintf("申请退款/退货：订单 %s（%s，金额 ¥%.2f，原因：%s）", ord.OrderID, ord.ItemName, ord.AmountCNY, reason)
		if ord.AmountCNY > ledger.AutonomousRefundLimitCNY {
			kind = ledger.KindApproval
			action = adkruntime.ApprovalActionPendingApproval
			summary = fmt.Sprintf("超限额人工审批（>¥%.0f）：订单 %s（%s，金额 ¥%.2f，原因：%s）",
				ledger.AutonomousRefundLimitCNY, ord.OrderID, ord.ItemName, ord.AmountCNY, reason)
		}

		rec, err := approvals.RequestApproval(
			ctx,
			tc.WorkspaceID,
			tc.ConversationID,
			kind,
			ctx.FunctionCallID(),
			toolName,
			summary,
			args,
			tc.BuyerExternalID,
		)
		if err != nil {
			return adkruntime.ApprovalDecision{}, err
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

		return adkruntime.ApprovalDecision{
			Action:     action,
			ApprovalID: appID,
			Kind:       string(kind),
			Summary:    summary,
			Message:    summary,
		}, nil
	}
}
