package ecommerce

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
)

const (
	budgetModeMax    = "max"
	budgetModeRange  = "range"
	budgetModeAround = "around"
)

type queryOrderInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID such as ORD-10086"`
}

type listBuyerOrdersInput struct {
	Tab string `json:"tab,omitempty" jsonschema:"Optional filter tab: all | pending_shipment | in_transit | delivered | after_sales | invoiceable"`
}

type brandPreferencesInput struct {
	Preferred []string `json:"preferred,omitempty" jsonschema:"Preferred brand names (preference only, not a hard filter)."`
	Excluded  []string `json:"excluded,omitempty" jsonschema:"Brand names to exclude deterministically from product name, description, and specs."`
}

type queryCatalogInput struct {
	MaxTotalCNY          *float64               `json:"max_total_cny,omitempty" jsonschema:"Confirmed total CNY budget for the requested quantity in min_available. Also the upper total for budget_mode range. Omit if unspecified."`
	MinTotalCNY          *float64               `json:"min_total_cny,omitempty" jsonschema:"Lower total CNY budget for the requested quantity when budget_mode range. Omit if unspecified."`
	TargetTotalCNY       *float64               `json:"target_total_cny,omitempty" jsonschema:"Approximate total CNY budget for the requested quantity when budget_mode around (normalized to 80%-105%). Omit if unspecified."`
	BudgetMode           string                 `json:"budget_mode,omitempty" jsonschema:"Budget type: max (default) | range | around. range requires min_total_cny and max_total_cny; around requires target_total_cny."`
	Recommend            bool                   `json:"recommend,omitzero" jsonschema:"Set true for purchase recommendations. Only in-stock candidates are eligible and a structured shortlist is required."`
	MaxPriceCNY          *float64               `json:"max_price_cny,omitempty" jsonschema:"Inclusive per-unit price ceiling in CNY. Omit when unspecified."`
	MinAvailable         int                    `json:"min_available,omitzero" jsonschema:"Minimum stock in units. Use 1 for recommendations and omit for unrestricted lookups."`
	Keyword              string                 `json:"keyword,omitempty" jsonschema:"Optional product name or category filter. Leave empty to return the full product catalog in a single call."`
	SKU                  string                 `json:"sku,omitempty" jsonschema:"Optional exact SKU code such as SKU-ANC-PRO. Leave empty to list all products."`
	UseCases             []string               `json:"use_cases,omitempty" jsonschema:"Confirmed shopping scenarios or use cases, e.g. office, gaming, travel."`
	BrandPreferred       []string               `json:"brand_preferred,omitempty" jsonschema:"Preferred brands as a soft preference; never hard-filters other brands."`
	BrandExcluded        []string               `json:"brand_excluded,omitempty" jsonschema:"Brands to exclude deterministically."`
	BrandPreferences     *brandPreferencesInput `json:"brand_preferences,omitempty" jsonschema:"Optional brand preferences object with preferred and excluded brand arrays."`
	HardConstraints      []string               `json:"hard_constraints,omitempty" jsonschema:"Confirmed hard requirements in natural language for ranking; Vera enforces structured filters deterministically."`
	SoftPreferences      []string               `json:"soft_preferences,omitempty" jsonschema:"Confirmed nice-to-have preferences for ranking."`
	PendingConfirmations []string               `json:"pending_confirmations,omitempty" jsonschema:"Questions or assumptions still awaiting visitor confirmation. Ask them before relaxing constraints."`
}

type refundInput struct {
	OrderID    string `json:"order_id" jsonschema:"Order ID to refund"`
	Reason     string `json:"reason" jsonschema:"Customer reason for refund"`
	RefundMode string `json:"refund_mode,omitempty" jsonschema:"Optional refund mode: full (default) or partial"`
	ParcelID   string `json:"parcel_id,omitempty" jsonschema:"Optional parcel ID when requesting a partial split-shipment refund"`
	ItemCount  int    `json:"item_count,omitempty" jsonschema:"Optional item count for partial refunds"`
}

type returnInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to return"`
	Reason  string `json:"reason" jsonschema:"Customer reason for return"`
}

type presentOptionsInput struct {
	OrderID  string               `json:"order_id" jsonschema:"Verified order ID such as ORD-10086"`
	Title    string               `json:"title,omitempty" jsonschema:"Optional card heading"`
	Subtitle string               `json:"subtitle,omitempty" jsonschema:"Optional concise subtitle"`
	Options  AfterSalesOptionList `json:"options,omitempty" jsonschema:"Optional custom list of after-sales resolution option objects; omit to use the default options"`
}

// RegisterTools registers read and write e-commerce tools plus the sequencing & two-tier ADK ApprovalGate on engine.
// An optional CatalogKnowledge provider enriches catalog responses with candidate-SKU product details.
func RegisterTools(engine *assistant.Engine, ecom Provider, approvals *ledger.ApprovalService, catalogKnowledge ...CatalogKnowledge) {
	var knowledge CatalogKnowledge
	if len(catalogKnowledge) > 0 {
		knowledge = catalogKnowledge[0]
	}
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
		"Present a structured interactive after-sales resolution options card (return/refund/specialist) for a SINGLE verified order_id that the Visitor has already explicitly identified. Leave options omitted to use standard defaults. NEVER call this during multi-order disambiguation when candidate OrderCards are already attached.",
		func(ctx context.Context, in presentOptionsInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID)
			if err != nil {
				return nil, err
			}
			card := AfterSalesOptionsCardPayload(ord, in.Title, in.Subtitle, []AfterSalesOption(in.Options))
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
		"Request a refund (including return-and-refund) for a delivered order. Always requires Confirmation (<= 500 CNY) or Operator Approval (> 500 CNY). NEVER call both create_refund and create_return for the same order.",
		func(_ context.Context, in refundInput) (map[string]any, error) {
			// Intercepted by ADK ApprovalGate BeforeToolCallback before execution.
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	createReturnTool := assistant.MustNewTool(
		"create_return",
		"Request a return-only authorization without refund for a delivered order. Requires Confirmation or Operator Approval. NEVER call together with create_refund for the same order.",
		func(_ context.Context, in returnInput) (map[string]any, error) {
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	queryCatalogTool := assistant.MustNewTool(
		"query_product_catalog",
		"Look up live storefront products, pricing, specs, warehouse stock, and warranties. All provided filters must match. Empty results mean no match.",
		func(ctx context.Context, in queryCatalogInput) (map[string]any, error) {
			queryIntent, intentArgs := prepareCatalogIntent(ctx, &in, nil)
			mode, minPrice, maxPrice, err := in.normalizeCatalogFilters()
			if err != nil {
				return nil, err
			}
			sp, ok := ecom.(StorefrontProvider)
			if !ok {
				return nil, fmt.Errorf("product catalog unavailable")
			}
			items, err := sp.ListCatalog(ctx)
			if err != nil {
				return nil, err
			}
			if queryIntent != "" && in.Recommend {
				applyCatalogKeywordIntent(&in, items, queryIntent, intentArgs)
			}
			if in.Recommend {
				in.MinAvailable = max(in.MinAvailable, 1)
			}
			sku := strings.TrimSpace(strings.ToUpper(in.SKU))
			kw := strings.TrimSpace(strings.ToLower(in.Keyword))
			filtered := make([]CatalogItem, 0, len(items))
			for _, it := range items {
				if it.Available < in.MinAvailable {
					continue
				}
				if minPrice != nil && it.PriceCNY < *minPrice {
					continue
				}
				if maxPrice != nil && it.PriceCNY > *maxPrice {
					continue
				}
				if sku != "" && !strings.EqualFold(it.SKU, sku) {
					continue
				}
				if kw != "" {
					hay := strings.ToLower(it.SKU + " " + it.ItemName + " " + it.Subtitle + " " + it.Description + " " + it.Category + " " + strings.Join(it.Specs, " "))
					if !strings.Contains(hay, kw) {
						continue
					}
				}
				if len(in.BrandExcluded) > 0 && catalogItemExcluded(it, in.BrandExcluded) {
					continue
				}
				filtered = append(filtered, it)
			}
			out := map[string]any{"items": filtered, "total": len(filtered)}
			if len(intentArgs) > 0 {
				out["normalized_args"] = intentArgs
			}
			if knowledge != nil && len(filtered) > 0 && catalogWantsProductDetails(in) {
				if tc, ok := assistant.TurnContextFrom(ctx); ok && tc.WorkspaceID != uuid.Nil {
					skus := catalogDetailSKUs(filtered)
					query := catalogDetailQuery(in, tc.RecentUserQuery)
					if hits, kErr := knowledge.SearchProductDetails(ctx, tc.WorkspaceID, query, skus, 4); kErr == nil && len(hits) > 0 {
						out["product_details"] = productDetailMaps(hits)
					}
				}
			}
			if in.Recommend {
				out["min_available"] = in.MinAvailable
				if minPrice != nil {
					out["min_price_cny"] = *minPrice
				}
				if maxPrice != nil {
					out["max_price_cny"] = *maxPrice
				}
				out["catalog_total"] = len(items)
				out["purchase_spec"] = buildCatalogPurchaseSpec(in, mode, minPrice, maxPrice)
				relaxable := catalogRelaxableConstraints(in)
				out["validation"] = map[string]any{
					"matched":               len(filtered),
					"catalog_total":         len(items),
					"relaxable_constraints": relaxable,
				}
				if len(filtered) == 0 {
					out["no_match"] = true
					out["relaxable_constraints"] = relaxable
					out["no_match_hint"] = catalogNoMatchHint(len(items), relaxable, in.PendingConfirmations)
				}
			}
			return out, nil
		},
	)

	listOrdersTool := assistant.MustNewTool(
		"list_buyer_orders",
		"List orders belonging to the current verified Visitor (safe read-only lookup when order_id is unknown or ambiguous).",
		func(ctx context.Context, in listBuyerOrdersInput) (map[string]any, error) {
			tc, ok := assistant.TurnContextFrom(ctx)
			if !ok || strings.TrimSpace(tc.BuyerExternalID) == "" {
				return map[string]any{"orders": []map[string]any{}, "total": 0}, nil
			}
			orders := ecom.ListOrdersByBuyer(tc.BuyerExternalID, in.Tab)
			now := time.Now()
			items := make([]map[string]any, 0, len(orders))
			for _, ord := range orders {
				item := map[string]any{
					"order_id":      ord.OrderID,
					"sku":           ord.SKU,
					"item_name":     ord.ItemName,
					"amount_cny":    ord.AmountCNY,
					"status":        ord.Status,
					"shipping_note": ord.ShippingNote,
				}
				if ord.FulfillmentState != "" && ord.FulfillmentState != "normal" {
					item["fulfillment_state"] = ord.FulfillmentState
				}
				if ord.PaymentBreakdown != nil {
					item["payment_breakdown"] = ord.PaymentBreakdown
				}
				if len(ord.Parcels) > 0 {
					item["parcels"] = ord.Parcels
				}
				if ord.InvoiceStatus != "" {
					item["invoice_status"] = ord.InvoiceStatus
				}
				if !ord.DeliveredAt.IsZero() {
					item["delivered_at"] = ord.DeliveredAt.Format(time.RFC3339)
					if ord.Status == "delivered" {
						item["within_7day_return_window"] = ord.WithinReturnWindow(now)
					}
				}
				items = append(items, item)
			}
			return map[string]any{"orders": items, "total": len(items)}, nil
		},
	)

	allTools := []assistant.Tool{listOrdersTool, queryCatalogTool, queryOrderTool, queryShippingTool, presentOptionsTool, createRefundTool, createReturnTool}
	allTools = append(allTools, buildInvoiceTools(ecom)...)
	for _, t := range allTools {
		engine.RegisterTool(t)
	}

	engine.RegisterContextProvider(NewOrderPrefetchContextProvider(ecom))
	engine.SetApprovalGate(newApprovalGate(ecom, approvals))
}

func normalizeCatalogList(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		cleaned := strings.Join(strings.Fields(value), " ")
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, cleaned)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func unitUpperFromTotal(total float64, qty int) float64 {
	return math.Floor(math.Round(total*100)/float64(max(qty, 1))) / 100
}

func unitLowerFromTotal(total float64, qty int) float64 {
	return math.Ceil(math.Round(total*100)/float64(max(qty, 1))) / 100
}

func aroundBudgetTotals(target float64) (minTotal, maxTotal float64) {
	minTotal = math.Floor(target*0.8*100+1e-9) / 100
	maxTotal = math.Ceil(target*1.05*100-1e-9) / 100
	return minTotal, maxTotal
}

// normalizeCatalogFilters validates structured Purchase SPEC arguments and converts
// total budgets and around/range modes into inclusive per-unit price bounds.
func (in *queryCatalogInput) normalizeCatalogFilters() (mode string, minPrice, maxPrice *float64, err error) {
	if in.MinAvailable < 0 {
		return "", nil, nil, fmt.Errorf("catalog limits must be non-negative")
	}
	for _, limit := range []*float64{in.MaxTotalCNY, in.MinTotalCNY, in.TargetTotalCNY, in.MaxPriceCNY} {
		if limit == nil {
			continue
		}
		if math.IsNaN(*limit) || math.IsInf(*limit, 0) {
			return "", nil, nil, fmt.Errorf("catalog limits must be finite numbers")
		}
		if *limit < 0 {
			return "", nil, nil, fmt.Errorf("catalog limits must be non-negative")
		}
	}
	in.BudgetMode = strings.ToLower(strings.TrimSpace(in.BudgetMode))
	switch in.BudgetMode {
	case "", budgetModeMax, budgetModeRange, budgetModeAround:
	default:
		return "", nil, nil, fmt.Errorf("invalid budget_mode %q: use max, range, or around", in.BudgetMode)
	}
	if in.BrandPreferences != nil {
		if len(in.BrandPreferred) == 0 {
			in.BrandPreferred = in.BrandPreferences.Preferred
		}
		if len(in.BrandExcluded) == 0 {
			in.BrandExcluded = in.BrandPreferences.Excluded
		}
	}
	in.Keyword = strings.TrimSpace(in.Keyword)
	in.SKU = strings.TrimSpace(in.SKU)
	in.UseCases = normalizeCatalogList(in.UseCases)
	in.BrandPreferred = normalizeCatalogList(in.BrandPreferred)
	in.BrandExcluded = normalizeCatalogList(in.BrandExcluded)
	in.HardConstraints = normalizeCatalogList(in.HardConstraints)
	in.SoftPreferences = normalizeCatalogList(in.SoftPreferences)
	in.PendingConfirmations = normalizeCatalogList(in.PendingConfirmations)

	mode = in.BudgetMode
	if mode == "" {
		switch {
		case in.TargetTotalCNY != nil:
			mode = budgetModeAround
		case in.MinTotalCNY != nil:
			mode = budgetModeRange
		default:
			mode = budgetModeMax
		}
	}
	switch mode {
	case budgetModeMax:
		if in.TargetTotalCNY != nil {
			return "", nil, nil, fmt.Errorf("target_total_cny requires budget_mode around")
		}
		if in.MinTotalCNY != nil {
			return "", nil, nil, fmt.Errorf("min_total_cny requires budget_mode range")
		}
	case budgetModeRange:
		if in.TargetTotalCNY != nil {
			return "", nil, nil, fmt.Errorf("budget_mode range cannot be combined with target_total_cny")
		}
		if in.MinTotalCNY == nil || in.MaxTotalCNY == nil {
			return "", nil, nil, fmt.Errorf("budget_mode range requires both min_total_cny and max_total_cny")
		}
		if *in.MinTotalCNY > *in.MaxTotalCNY {
			return "", nil, nil, fmt.Errorf("min_total_cny cannot exceed max_total_cny")
		}
	case budgetModeAround:
		if in.TargetTotalCNY == nil {
			return "", nil, nil, fmt.Errorf("budget_mode around requires target_total_cny")
		}
		if *in.TargetTotalCNY <= 0 {
			return "", nil, nil, fmt.Errorf("target_total_cny must be positive")
		}
		if in.MinTotalCNY != nil || in.MaxTotalCNY != nil {
			return "", nil, nil, fmt.Errorf("budget_mode around uses target_total_cny and cannot be combined with min_total_cny or max_total_cny")
		}
	}
	in.BudgetMode = mode
	if in.Recommend {
		in.MinAvailable = max(in.MinAvailable, 1)
	}
	qty := max(in.MinAvailable, 1)
	if in.MaxPriceCNY != nil {
		v := *in.MaxPriceCNY
		maxPrice = &v
	}
	tightenMax := func(v float64) {
		if maxPrice == nil || v < *maxPrice {
			maxPrice = new(v)
		}
	}
	raiseMin := func(v float64) {
		if minPrice == nil || v > *minPrice {
			minPrice = new(v)
		}
	}
	switch mode {
	case budgetModeMax:
		if in.MaxTotalCNY != nil {
			tightenMax(unitUpperFromTotal(*in.MaxTotalCNY, qty))
		}
	case budgetModeRange:
		raiseMin(unitLowerFromTotal(*in.MinTotalCNY, qty))
		tightenMax(unitUpperFromTotal(*in.MaxTotalCNY, qty))
	case budgetModeAround:
		minTotal, maxTotal := aroundBudgetTotals(*in.TargetTotalCNY)
		raiseMin(unitLowerFromTotal(minTotal, qty))
		tightenMax(unitUpperFromTotal(maxTotal, qty))
	}
	return mode, minPrice, maxPrice, nil
}

func catalogItemExcluded(it CatalogItem, excluded []string) bool {
	parts := make([]string, 0, 3+len(it.Specs))
	parts = append(parts, it.ItemName, it.Subtitle, it.Description)
	parts = append(parts, it.Specs...)
	hay := strings.ToLower(strings.Join(parts, " "))
	for _, brand := range excluded {
		needle := strings.ToLower(strings.TrimSpace(brand))
		if needle != "" && strings.Contains(hay, needle) {
			return true
		}
	}
	return false
}

func buildCatalogPurchaseSpec(in queryCatalogInput, mode string, minPrice, maxPrice *float64) map[string]any {
	spec := map[string]any{
		"budget_mode":   mode,
		"min_available": max(in.MinAvailable, 1),
	}
	if in.Keyword != "" {
		spec["keyword"] = in.Keyword
	}
	if minPrice != nil {
		spec["min_price_cny"] = *minPrice
	}
	if maxPrice != nil {
		spec["max_price_cny"] = *maxPrice
	}
	if in.MinTotalCNY != nil {
		spec["min_total_cny"] = *in.MinTotalCNY
	}
	if in.MaxTotalCNY != nil {
		spec["max_total_cny"] = *in.MaxTotalCNY
	}
	if in.TargetTotalCNY != nil {
		minTotal, maxTotal := aroundBudgetTotals(*in.TargetTotalCNY)
		spec["target_total_cny"] = *in.TargetTotalCNY
		spec["effective_min_total_cny"] = minTotal
		spec["effective_max_total_cny"] = maxTotal
	}
	if len(in.UseCases) > 0 {
		spec["use_cases"] = append([]string(nil), in.UseCases...)
	}
	if len(in.BrandPreferred) > 0 || len(in.BrandExcluded) > 0 {
		brands := map[string]any{}
		if len(in.BrandPreferred) > 0 {
			brands["preferred"] = append([]string(nil), in.BrandPreferred...)
		}
		if len(in.BrandExcluded) > 0 {
			brands["excluded"] = append([]string(nil), in.BrandExcluded...)
		}
		spec["brand_preferences"] = brands
	}
	if len(in.HardConstraints) > 0 {
		spec["hard_constraints"] = append([]string(nil), in.HardConstraints...)
	}
	if len(in.SoftPreferences) > 0 {
		spec["soft_preferences"] = append([]string(nil), in.SoftPreferences...)
	}
	if len(in.PendingConfirmations) > 0 {
		spec["pending_confirmations"] = append([]string(nil), in.PendingConfirmations...)
	}
	return spec
}

func catalogRelaxableConstraints(in queryCatalogInput) []string {
	var out []string
	if in.MaxPriceCNY != nil || in.MaxTotalCNY != nil || in.MinTotalCNY != nil || in.TargetTotalCNY != nil {
		out = append(out, "budget")
	}
	if in.MinAvailable > 0 {
		out = append(out, "min_available")
	}
	if in.Keyword != "" {
		out = append(out, "keyword")
	}
	if in.SKU != "" {
		out = append(out, "sku")
	}
	if len(in.BrandExcluded) > 0 {
		out = append(out, "excluded_brand")
	}
	if len(in.HardConstraints) > 0 {
		out = append(out, "hard_constraints")
	}
	if len(in.UseCases) > 0 {
		out = append(out, "use_cases")
	}
	return out
}

func catalogNoMatchHint(catalogTotal int, relaxable, pending []string) string {
	hint := fmt.Sprintf("No product matches all active requirements among %d catalog products.", catalogTotal)
	if len(relaxable) > 0 {
		hint += " Ask the visitor which requirement to relax or confirm first: " + strings.Join(relaxable, ", ") + "."
	}
	if len(pending) > 0 {
		hint += " Pending confirmations: " + strings.Join(pending, ", ") + "."
	}
	return hint
}

func newApprovalGate(ecom Provider, approvals *ledger.ApprovalService) adkruntime.ApprovalGate {
	writeGuard := newTurnOrderWriteGuard()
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
		var (
			kind    ledger.ApprovalKind
			action  adkruntime.ApprovalAction
			summary string
			ord     Order
		)

		if isInvoiceWrite {
			var denied bool
			kind, action, summary, denied = checkInvoiceGate(ecom, tc.BuyerExternalID, toolName, args, time.Now())
			if denied {
				return adkruntime.ApprovalDecision{
					Action:  adkruntime.ApprovalActionDeny,
					Message: summary,
				}, nil
			}
			ord, _ = ecom.QueryOrder(context.Background(), tc.BuyerExternalID, orderID)
			if prevTool, dup := writeGuard.tryClaim(ctx.InvocationID(), "inv:"+ord.OrderID, toolName); dup {
				return adkruntime.ApprovalDecision{
					Action:  adkruntime.ApprovalActionDeny,
					Message: fmt.Sprintf("An invoice request (%s) for order %s was already submitted in this turn.", prevTool, ord.OrderID),
				}, nil
			}
		} else {
			reason := strFromMap(args, "reason")
			refundMode := strFromMap(args, "refund_mode")
			parcelID := strFromMap(args, "parcel_id")
			itemCount := intFromMap(args, "item_count")

			var denyDecision adkruntime.ApprovalDecision
			var hasDeny bool
			ord, denyDecision, hasDeny = checkWritePreconditions(ecom, tc.BuyerExternalID, orderID, toolName, time.Now())
			if hasDeny {
				return denyDecision, nil
			}
			if prevTool, dup := writeGuard.tryClaim(ctx.InvocationID(), ord.OrderID, toolName); dup {
				return adkruntime.ApprovalDecision{
					Action:  adkruntime.ApprovalActionDeny,
					Message: fmt.Sprintf("An after-sales request (%s) for order %s was already submitted in this turn; do not call both create_return and create_refund for the same order.", prevTool, ord.OrderID),
				}, nil
			}
			kind, action, summary = classifyApprovalTierWithLimit(ord, toolName, reason, refundMode, parcelID, itemCount, tc.RefundAutoLimitCNY)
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
				"amount_cny":   ActualPaidCNY(ord),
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

func checkWritePreconditions(ecom Provider, buyerExternalID, orderID, toolName string, now time.Time) (Order, adkruntime.ApprovalDecision, bool) {
	ord, err := ecom.QueryOrder(context.Background(), buyerExternalID, orderID)
	if err != nil {
		return Order{}, adkruntime.ApprovalDecision{
			Action:  adkruntime.ApprovalActionDeny,
			Message: err.Error(),
		}, true
	}
	if ord.FulfillmentState == "fulfillment_uncertain" || ord.FulfillmentState == "fulfillment_pending" {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s has payment confirmed but fulfillment_state=%q (warehouse receipt timed out); inspect order/shipping first, instruct the customer NOT to pay again, and offer escalate_to_human instead of self-service %s",
				ord.OrderID, ord.FulfillmentState, toolName),
		}, true
	}
	if ord.Status == "refunded" || ord.Status == "return_requested" {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s already has active/completed after-sales status (%s, refund_id=%s); duplicate %s denied",
				ord.OrderID, ord.Status, ord.RefundID, toolName),
		}, true
	}
	canPartialDeliveredRefund := toolName == "create_refund" && ord.FulfillmentState == "partial_shipped" && HasDeliveredParcel(ord)
	if ord.Status != "delivered" && !canPartialDeliveredRefund {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s status is %q (not delivered); self-service %s only applies to delivered orders—check logistics or offer escalate_to_human instead",
				ord.OrderID, ord.Status, toolName),
		}, true
	}
	if !ord.DeliveredAt.IsZero() && !ord.WithinReturnWindow(now) {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s has exceeded the 7-day no-reason return window (delivered_at=%s); explain official policy and offer escalate_to_human only if reporting a quality defect or requesting manual review",
				ord.OrderID, ord.DeliveredAt.Format("2006-01-02")),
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
	_ = toolName
	limit := autoLimitCNY
	if limit <= 0 {
		limit = ledger.AutonomousRefundLimitCNY
	}
	paidVal := ActualPaidCNY(ord)
	if strings.EqualFold(strings.TrimSpace(refundMode), "partial") {
		paidVal, _ = ComputeRefundBreakdown(ord, refundMode, parcelID, itemCount)
	}
	if paidVal > limit {
		return ledger.KindApproval,
			adkruntime.ApprovalActionPendingApproval,
			fmt.Sprintf("超限额人工审批（>¥%.0f）：订单 %s（%s，实付计 ¥%.2f，原因：%s）",
				limit, ord.OrderID, ord.ItemName, paidVal, reason)
	}
	return ledger.KindConfirmation,
		adkruntime.ApprovalActionConfirm,
		fmt.Sprintf("申请退款/退货：订单 %s（%s，实付计 ¥%.2f，原因：%s）", ord.OrderID, ord.ItemName, paidVal, reason)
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
