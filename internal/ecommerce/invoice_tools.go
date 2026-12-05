package ecommerce

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
)

type queryInvoiceInput struct {
	OrderID string `json:"order_id" jsonschema:"Verified order ID such as ORD-10086"`
}

type invoiceRequestToolInput struct {
	OrderID     string `json:"order_id" jsonschema:"Verified order ID such as ORD-10086"`
	Title       string `json:"title" jsonschema:"Invoice billing title (e.g. 个人 or full company legal name)"`
	TaxID       string `json:"tax_id,omitempty" jsonschema:"Taxpayer identification number (required for corporate invoices)"`
	InvoiceType string `json:"invoice_type,omitempty" jsonschema:"personal_electronic | corporate_electronic | corporate_vat_special"`
	Email       string `json:"email,omitempty" jsonschema:"Delivery email address"`
	SaveProfile bool   `json:"save_profile,omitempty" jsonschema:"Whether to save title and tax_id to buyer's billing profiles"`
}

func buildInvoiceTools(ecom Provider) []assistant.Tool {
	queryInvoiceTool := assistant.MustNewTool(
		"query_invoice",
		"Look up the current electronic invoice status, red-flush status, and saved billing profiles for an order owned by the current Visitor.",
		func(ctx context.Context, in queryInvoiceInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID)
			if err != nil {
				return nil, err
			}
			inv, err := ecom.QueryInvoice(ctx, tc.BuyerExternalID, ord.OrderID)
			if err != nil {
				return nil, err
			}
			profiles, _ := ecom.ListInvoiceProfiles(ctx, tc.BuyerExternalID)
			if tc.RecordCard != nil {
				tc.RecordCard(InvoiceCardPayload(ord, inv, profiles))
			}
			out := map[string]any{
				"order_id":       ord.OrderID,
				"order_status":   ord.Status,
				"amount_cny":     ActualPaidCNY(ord),
				"within_30d":     IsWithinInvoiceWindow(ord, time.Now()),
				"saved_profiles": profiles,
				"has_active":     inv != nil && inv.Status != "voided",
			}
			if inv != nil {
				out["invoice"] = inv
			}
			return out, nil
		},
	)

	requestInvoiceTool := assistant.MustNewTool(
		"request_invoice",
		"Request a new electronic invoice (personal or corporate) for a delivered order. Routed through Visitor Confirmation (or Operator Approval for corporate VAT special invoices / >30-day requests).",
		func(_ context.Context, in invoiceRequestToolInput) (map[string]any, error) {
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	redFlushInvoiceTool := assistant.MustNewTool(
		"red_flush_invoice",
		"Void (red-flush) an already issued invoice and reissue with a corrected billing title, tax_id, or email. Always requires Confirmation or Operator Approval.",
		func(_ context.Context, in invoiceRequestToolInput) (map[string]any, error) {
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	return []assistant.Tool{queryInvoiceTool, requestInvoiceTool, redFlushInvoiceTool}
}

func checkInvoiceGate(ecom Provider, buyerExternalID, toolName string, args map[string]any, now time.Time) (ledger.ApprovalKind, adkruntime.ApprovalAction, string, bool) {
	orderID := strings.TrimSpace(fmt.Sprint(args["order_id"]))
	if orderID == "<nil>" || orderID == "" {
		return "", adkruntime.ApprovalActionDeny, "order_id is required", true
	}
	ord, err := ecom.QueryOrder(context.Background(), buyerExternalID, orderID)
	if err != nil {
		return "", adkruntime.ApprovalActionDeny, err.Error(), true
	}
	if ord.FulfillmentState == "fulfillment_uncertain" || ord.FulfillmentState == "fulfillment_pending" {
		return "", adkruntime.ApprovalActionDeny,
			fmt.Sprintf("order %s fulfillment state is %q (payment confirmed, warehouse receipt timed out); verify status first or escalate_to_human instead of invoicing", ord.OrderID, ord.FulfillmentState), true
	}
	if ord.Status == "refunded" {
		return "", adkruntime.ApprovalActionDeny,
			fmt.Sprintf("order %s is already refunded and cannot be invoiced", ord.OrderID), true
	}
	if !HasDeliveredParcel(ord) {
		return "", adkruntime.ApprovalActionDeny,
			fmt.Sprintf("order %s status is %q (not yet delivered); self-service invoicing requires at least one delivered parcel", ord.OrderID, ord.Status), true
	}

	title := strings.TrimSpace(fmt.Sprint(args["title"]))
	if title == "<nil>" || title == "" {
		title = "个人"
	}
	taxID := strings.TrimSpace(fmt.Sprint(args["tax_id"]))
	if taxID == "<nil>" {
		taxID = ""
	}
	invType := strings.TrimSpace(fmt.Sprint(args["invoice_type"]))
	if invType == "<nil>" || invType == "" {
		if taxID != "" || (title != "个人" && title != "" && !strings.EqualFold(title, "personal")) {
			invType = "corporate_electronic"
		} else {
			invType = "personal_electronic"
		}
	}
	email := strings.TrimSpace(fmt.Sprint(args["email"]))
	if email == "<nil>" {
		email = ""
	}

	if strings.Contains(invType, "corporate") && taxID == "" {
		return "", adkruntime.ApprovalActionDeny,
			"corporate invoice requires tax_id (纳税人识别号); check query_invoice saved profiles or search_visitor_memory, or ask the buyer to provide it", true
	}

	existing, _ := ecom.QueryInvoice(context.Background(), buyerExternalID, ord.OrderID)
	if toolName == "request_invoice" && existing != nil && existing.Status != "voided" {
		return "", adkruntime.ApprovalActionDeny,
			fmt.Sprintf("order %s already has active invoice %s (title=%q, tax_id=%q); call red_flush_invoice to modify and reissue instead", ord.OrderID, existing.InvoiceID, existing.Title, existing.TaxID), true
	}
	if toolName == "red_flush_invoice" && (existing == nil || existing.Status == "voided") {
		return "", adkruntime.ApprovalActionDeny,
			fmt.Sprintf("order %s has no active issued invoice to red-flush; call request_invoice instead", ord.OrderID), true
	}

	within30d := IsWithinInvoiceWindow(ord, now)
	if invType == "corporate_vat_special" || !within30d {
		reasonLabel := "增值税专用发票开具审核"
		if !within30d {
			reasonLabel = "超 30 天补开/换开发票人工审核"
		}
		summary := fmt.Sprintf("%s：订单 %s（抬头：%s%s，金额 ¥%.2f）",
			reasonLabel, ord.OrderID, title, formatOptionalTaxID(taxID), ActualPaidCNY(ord))
		return ledger.KindApproval, adkruntime.ApprovalActionPendingApproval, summary, false
	}

	actionLabel := "确认开具电子发票"
	if toolName == "red_flush_invoice" {
		actionLabel = "确认红冲并重开电子发票"
	}
	summary := fmt.Sprintf("%s：订单 %s（抬头：%s%s%s，开票金额 ¥%.2f）",
		actionLabel, ord.OrderID, title, formatOptionalTaxID(taxID), formatOptionalEmail(email), ActualPaidCNY(ord))
	return ledger.KindConfirmation, adkruntime.ApprovalActionConfirm, summary, false
}

func formatOptionalTaxID(taxID string) string {
	if strings.TrimSpace(taxID) == "" {
		return ""
	}
	return "，税号：" + taxID
}

func formatOptionalEmail(email string) string {
	if strings.TrimSpace(email) == "" {
		return ""
	}
	return "，邮箱：" + email
}

func strFromMap(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "<nil>" {
		return ""
	}
	return s
}

func intFromMap(m map[string]any, key string) int {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}
