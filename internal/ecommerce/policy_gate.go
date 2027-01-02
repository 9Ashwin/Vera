package ecommerce

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/policy"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
)

func resolveGateLocale(orderID, userQuery string) string {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(orderID)), "GLB-") {
		return "en"
	}
	if strings.TrimSpace(userQuery) != "" && adkruntime.IsLikelyEnglish(userQuery) {
		return "en"
	}
	return "zh"
}

func buildOrderPolicyInput(ord Order, buyerExternalID, locale, toolName string, args map[string]any, autoLimitCNY float64, now time.Time) policy.EvalInput {
	limit := autoLimitCNY
	if limit <= 0 {
		limit = ledger.AutonomousRefundLimitCNY
	}
	paidVal := ActualPaidCNY(ord)
	refundMode := strFromMap(args, "refund_mode")
	parcelID := strFromMap(args, "parcel_id")
	itemCount := intFromMap(args, "item_count")
	if strings.EqualFold(strings.TrimSpace(refundMode), "partial") {
		paidVal, _ = ComputeRefundBreakdown(ord, refundMode, parcelID, itemCount)
	}
	hoursSinceDelivery := 0.0
	deliveredDate := ""
	if !ord.DeliveredAt.IsZero() {
		hoursSinceDelivery = max(now.Sub(ord.DeliveredAt).Hours(), 0)
		deliveredDate = ord.DeliveredAt.Format("2006-01-02")
	}
	ownerID := ord.BuyerExternalID
	if strings.TrimSpace(ownerID) == "" {
		ownerID = buyerExternalID
	}
	return policy.EvalInput{
		Locale: locale,
		Principal: map[string]any{
			"external_id": buyerExternalID,
		},
		Resource: map[string]any{
			"order_id":             ord.OrderID,
			"buyer_id":             ownerID,
			"item_name":            ord.ItemName,
			"status":               ord.Status,
			"fulfillment_state":    ord.FulfillmentState,
			"refund_id":            ord.RefundID,
			"has_delivered_parcel": HasDeliveredParcel(ord),
			"hours_since_delivery": hoursSinceDelivery,
			"delivered_date":       deliveredDate,
		},
		Args: args,
		Workspace: map[string]any{
			"refund_auto_limit_cny": limit,
		},
		Computed: map[string]any{
			"tool_name":         toolName,
			"refund_amount_cny": paidVal,
		},
	}
}

func buildInvoicePolicyInput(ord Order, existing *InvoiceRecord, buyerExternalID, locale string, args map[string]any, now time.Time) policy.EvalInput {
	en := strings.EqualFold(locale, "en")
	title := strFromMap(args, "title")
	if title == "" {
		if en {
			title = "Personal"
		} else {
			title = "个人"
		}
	}
	taxID := strFromMap(args, "tax_id")
	invType := strFromMap(args, "invoice_type")
	if invType == "" {
		if taxID != "" || (title != "个人" && !strings.EqualFold(title, "personal")) {
			invType = "corporate_electronic"
		} else {
			invType = "personal_electronic"
		}
	}
	email := strFromMap(args, "email")
	taxSuffixEN, taxSuffixZH := "", ""
	if taxID != "" {
		taxSuffixEN = ", tax ID: " + taxID
		taxSuffixZH = "，税号：" + taxID
	}
	emailSuffixEN, emailSuffixZH := "", ""
	if email != "" {
		emailSuffixEN = ", email: " + email
		emailSuffixZH = "，邮箱：" + email
	}
	hasActive := existing != nil && existing.Status != "voided"
	activeInvID, activeInvTitle := "", ""
	if hasActive {
		activeInvID = existing.InvoiceID
		activeInvTitle = existing.Title
	}
	hoursSinceDelivery := 0.0
	if !ord.DeliveredAt.IsZero() {
		hoursSinceDelivery = max(now.Sub(ord.DeliveredAt).Hours(), 0)
	}
	ownerID := ord.BuyerExternalID
	if strings.TrimSpace(ownerID) == "" {
		ownerID = buyerExternalID
	}
	return policy.EvalInput{
		Locale: locale,
		Principal: map[string]any{
			"external_id": buyerExternalID,
		},
		Resource: map[string]any{
			"order_id":             ord.OrderID,
			"buyer_id":             ownerID,
			"status":               ord.Status,
			"fulfillment_state":    ord.FulfillmentState,
			"has_delivered_parcel": HasDeliveredParcel(ord),
			"has_active_invoice":   hasActive,
			"active_invoice_id":    activeInvID,
			"active_invoice_title": activeInvTitle,
			"hours_since_delivery": hoursSinceDelivery,
		},
		Args: args,
		Computed: map[string]any{
			"title":              title,
			"invoice_type":       invType,
			"tax_id_suffix_en":   taxSuffixEN,
			"tax_id_suffix_zh":   taxSuffixZH,
			"email_suffix_en":    emailSuffixEN,
			"email_suffix_zh":    emailSuffixZH,
			"invoice_amount_cny": ActualPaidCNY(ord),
		},
	}
}

func newApprovalGate(ecom Provider, approvals *ledger.ApprovalService) adkruntime.ApprovalGate {
	writeGuard := newTurnOrderWriteGuard()
	ecomPack := policy.EcommerceTransactionalPack()
	return func(ctx agent.Context, toolName string, args map[string]any) (adkruntime.ApprovalDecision, error) {
		isAfterSalesWrite := toolName == "create_refund" || toolName == "create_return"
		isInvoiceWrite := toolName == "request_invoice" || toolName == "red_flush_invoice"
		if !isAfterSalesWrite && !isInvoiceWrite {
			return adkruntime.ApprovalDecision{Action: adkruntime.ApprovalActionAllow}, nil
		}

		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok {
			return adkruntime.ApprovalDecision{}, fmt.Errorf("missing turn context for write tool %s", toolName)
		}

		orderID := strFromMap(args, "order_id")
		if orderID == "" {
			return adkruntime.ApprovalDecision{
				Action:  adkruntime.ApprovalActionDeny,
				Message: "order_id is required",
			}, nil
		}

		ord, err := ecom.QueryOrder(context.Background(), tc.BuyerExternalID, orderID)
		if err != nil {
			return adkruntime.ApprovalDecision{
				Action:  adkruntime.ApprovalActionDeny,
				Message: err.Error(),
			}, nil
		}
		locale := resolveGateLocale(ord.OrderID, tc.CurrentUserQuery)

		var trace policy.EvalTrace
		claimKey := ord.OrderID
		if isInvoiceWrite {
			claimKey = "inv:" + ord.OrderID
			existing, _ := ecom.QueryInvoice(context.Background(), tc.BuyerExternalID, ord.OrderID)
			trace = policy.Evaluate(ecomPack, toolName, buildInvoicePolicyInput(ord, existing, tc.BuyerExternalID, locale, args, time.Now()))
		} else {
			trace = policy.Evaluate(ecomPack, toolName, buildOrderPolicyInput(ord, tc.BuyerExternalID, locale, toolName, args, tc.RefundAutoLimitCNY, time.Now()))
		}

		if trace.Decision == policy.DecisionDeny {
			return adkruntime.ApprovalDecision{
				Action:  adkruntime.ApprovalActionDeny,
				Message: trace.DenyMessage,
			}, nil
		}

		if prevTool, dup := writeGuard.tryClaim(ctx.InvocationID(), claimKey, toolName); dup {
			msg := fmt.Sprintf("An after-sales request (%s) for order %s was already submitted in this turn; do not call both create_return and create_refund for the same order.", prevTool, ord.OrderID)
			if isInvoiceWrite {
				msg = fmt.Sprintf("An invoice request (%s) for order %s was already submitted in this turn.", prevTool, ord.OrderID)
			}
			return adkruntime.ApprovalDecision{
				Action:  adkruntime.ApprovalActionDeny,
				Message: msg,
			}, nil
		}

		kind := ledger.KindConfirmation
		action := adkruntime.ApprovalActionConfirm
		if trace.Decision == policy.DecisionApproveOperator {
			kind = ledger.KindApproval
			action = adkruntime.ApprovalActionPendingApproval
		}

		rec, err := approvals.RequestApproval(
			ctx,
			tc.WorkspaceID,
			tc.ConversationID,
			kind,
			ctx.FunctionCallID(),
			toolName,
			trace.Summary,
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
				"approval_id":     appID,
				"kind":            string(kind),
				"tool_name":       toolName,
				"order_id":        ord.OrderID,
				"item_name":       ord.ItemName,
				"order_status":    ord.Status,
				"amount_cny":      ActualPaidCNY(ord),
				"summary":         trace.Summary,
				"policy_pack_id":  trace.PackID,
				"policy_rule_id":  trace.MatchedRuleID,
				"policy_decision": string(trace.Decision),
			})
		}

		return adkruntime.ApprovalDecision{
			Action:     action,
			ApprovalID: appID,
			Kind:       string(kind),
			Summary:    trace.Summary,
			Message:    trace.Summary,
		}, nil
	}
}

func checkWritePreconditions(ecom Provider, buyerExternalID, orderID, toolName string, now time.Time) (Order, adkruntime.ApprovalDecision, bool) {
	ord, err := ecom.QueryOrder(context.Background(), buyerExternalID, orderID)
	if err != nil {
		return Order{}, adkruntime.ApprovalDecision{
			Action:  adkruntime.ApprovalActionDeny,
			Message: err.Error(),
		}, true
	}
	trace := policy.Evaluate(
		policy.EcommerceTransactionalPack(),
		toolName,
		buildOrderPolicyInput(ord, buyerExternalID, "en", toolName, nil, ledger.AutonomousRefundLimitCNY, now),
	)
	if trace.Decision == policy.DecisionDeny {
		return Order{}, adkruntime.ApprovalDecision{
			Action:  adkruntime.ApprovalActionDeny,
			Message: trace.DenyMessage,
		}, true
	}
	return ord, adkruntime.ApprovalDecision{}, false
}

func classifyApprovalTier(ord Order, toolName, reason string) (ledger.ApprovalKind, adkruntime.ApprovalAction, string) {
	return classifyApprovalTierWithLimit(ord, toolName, reason, "", "", 0, 0)
}

func classifyApprovalTierWithMode(ord Order, toolName, reason, refundMode, parcelID string, itemCount int) (ledger.ApprovalKind, adkruntime.ApprovalAction, string) {
	return classifyApprovalTierWithLimit(ord, toolName, reason, refundMode, parcelID, itemCount, 0)
}

func classifyApprovalTierWithLimit(ord Order, toolName, reason, refundMode, parcelID string, itemCount int, autoLimitCNY float64) (ledger.ApprovalKind, adkruntime.ApprovalAction, string) {
	args := map[string]any{
		"reason":      reason,
		"refund_mode": refundMode,
		"parcel_id":   parcelID,
		"item_count":  itemCount,
	}
	locale := resolveGateLocale(ord.OrderID, reason)
	trace := policy.Evaluate(
		policy.EcommerceTransactionalPack(),
		toolName,
		buildOrderPolicyInput(ord, ord.BuyerExternalID, locale, toolName, args, autoLimitCNY, time.Now()),
	)
	if trace.Decision == policy.DecisionApproveOperator {
		return ledger.KindApproval, adkruntime.ApprovalActionPendingApproval, trace.Summary
	}
	return ledger.KindConfirmation, adkruntime.ApprovalActionConfirm, trace.Summary
}

func evaluateInvoicePolicy(ecom Provider, buyerExternalID, toolName string, args map[string]any, locale string, now time.Time) (ledger.ApprovalKind, adkruntime.ApprovalAction, string, bool) {
	orderID := strFromMap(args, "order_id")
	if orderID == "" {
		return "", adkruntime.ApprovalActionDeny, "order_id is required", true
	}
	ord, err := ecom.QueryOrder(context.Background(), buyerExternalID, orderID)
	if err != nil {
		return "", adkruntime.ApprovalActionDeny, err.Error(), true
	}
	existing, _ := ecom.QueryInvoice(context.Background(), buyerExternalID, ord.OrderID)
	trace := policy.Evaluate(
		policy.EcommerceTransactionalPack(),
		toolName,
		buildInvoicePolicyInput(ord, existing, buyerExternalID, locale, args, now),
	)
	if trace.Decision == policy.DecisionDeny {
		return "", adkruntime.ApprovalActionDeny, trace.DenyMessage, true
	}
	if trace.Decision == policy.DecisionApproveOperator {
		return ledger.KindApproval, adkruntime.ApprovalActionPendingApproval, trace.Summary, false
	}
	return ledger.KindConfirmation, adkruntime.ApprovalActionConfirm, trace.Summary, false
}

type turnOrderWriteGuard struct {
	mu   sync.Mutex
	seen map[string]string
}

func newTurnOrderWriteGuard() *turnOrderWriteGuard {
	return &turnOrderWriteGuard{seen: make(map[string]string)}
}

func (g *turnOrderWriteGuard) tryClaim(invID, orderID, toolName string) (string, bool) {
	inv := strings.TrimSpace(invID)
	ord := strings.ToUpper(strings.TrimSpace(orderID))
	if inv == "" || ord == "" {
		return "", false
	}
	key := inv + ":" + ord
	g.mu.Lock()
	defer g.mu.Unlock()
	if prev, ok := g.seen[key]; ok {
		return prev, true
	}
	if len(g.seen) > 256 {
		clear(g.seen)
	}
	g.seen[key] = toolName
	return "", false
}
