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
	return evaluateInvoicePolicy(ecom, buyerExternalID, toolName, args, "en", now)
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
