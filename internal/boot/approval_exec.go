package boot

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/ledger"
)

func buildCommerceApprovalExecutor(commerceProv ecommerce.Provider) ledger.WriteExecutor {
	return func(ctx context.Context, toolName, buyerExternalID string, args map[string]any, idempotencyKey string) (any, error) {
		orderID := mapStr(args, "order_id")
		switch toolName {
		case "create_refund":
			opts := ecommerce.RefundOptions{
				RefundMode: mapStr(args, "refund_mode"),
				ParcelID:   mapStr(args, "parcel_id"),
				ItemCount:  mapInt(args, "item_count"),
			}
			return commerceProv.CreateRefundWithOptions(ctx, buyerExternalID, orderID, mapStr(args, "reason"), idempotencyKey, opts)
		case "create_return":
			return commerceProv.CreateReturn(ctx, buyerExternalID, orderID, mapStr(args, "reason"))
		case "request_invoice":
			return commerceProv.RequestInvoice(ctx, buyerExternalID, ecommerce.InvoiceRequestInput{
				OrderID:     orderID,
				Title:       mapStr(args, "title"),
				TaxID:       mapStr(args, "tax_id"),
				InvoiceType: mapStr(args, "invoice_type"),
				Email:       mapStr(args, "email"),
				SaveProfile: mapBool(args, "save_profile"),
			})
		case "red_flush_invoice":
			return commerceProv.RedFlushInvoice(ctx, buyerExternalID, ecommerce.RedFlushInvoiceInput{
				OrderID:     orderID,
				Title:       mapStr(args, "title"),
				TaxID:       mapStr(args, "tax_id"),
				InvoiceType: mapStr(args, "invoice_type"),
				Email:       mapStr(args, "email"),
				SaveProfile: mapBool(args, "save_profile"),
			})
		default:
			return nil, fmt.Errorf("unsupported write tool: %s", toolName)
		}
	}
}

func mapStr(m map[string]any, key string) string {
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

func mapBool(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return strings.EqualFold(fmt.Sprint(v), "true")
}

func mapInt(m map[string]any, key string) int {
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
