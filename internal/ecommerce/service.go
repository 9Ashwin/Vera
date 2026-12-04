package ecommerce

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// timeoutAfterCommitError implements ledger.UncertainError without importing ledger.
type timeoutAfterCommitError struct{}

func (timeoutAfterCommitError) Error() string {
	return "upstream gateway timeout after commit (outcome uncertain)"
}
func (timeoutAfterCommitError) IsUncertainOutcome() bool { return true }

// Sentinel errors distinguishing retryable/uncertain upstream failures from business errors.
var (
	ErrOrderNotFound             = errors.New("order not found")
	ErrOrderForbidden            = errors.New("order does not belong to current buyer")
	ErrReturnWindowExpired       = errors.New("order has exceeded the 7-day no-reason return window")
	ErrAlreadyRefunded           = errors.New("order has already been refunded")
	ErrOutOfStock                = errors.New("insufficient inventory stock")
	ErrCustomerExists            = errors.New("customer handle already registered")
	ErrInvalidCredentials        = errors.New("invalid customer handle or password")
	ErrInvalidTransition         = errors.New("order cannot advance from current status")
	ErrTimeoutAfterCommit  error = timeoutAfterCommitError{}
	ErrTransientUpstream         = errors.New("upstream service temporarily unavailable")
)

// FailureMode allows tests to inject deterministic upstream failures.
type FailureMode string

const (
	FailureNone               FailureMode = ""
	FailureTimeoutAfterCommit FailureMode = "timeout_after_commit"
	FailureTransient5xx       FailureMode = "transient_5xx"
)

// Order represents an e-commerce order in the commerce domain.
type Order struct {
	OrderID         string    `json:"order_id"`
	BuyerExternalID string    `json:"buyer_external_id"`
	SKU             string    `json:"sku,omitempty"`
	ItemName        string    `json:"item_name"`
	AmountCNY       float64   `json:"amount_cny"`
	Status          string    `json:"status"` // pending_shipment | in_transit | delivered | refunded | return_requested
	DeliveredAt     time.Time `json:"delivered_at,omitzero"`
	Carrier         string    `json:"carrier"`
	TrackingNo      string    `json:"tracking_no"`
	ShippingAddress string    `json:"shipping_address,omitempty"`
	ShippingNote    string    `json:"shipping_note"`
	RefundID        string    `json:"refund_id,omitempty"`
}

// OrderCardPayload formats an Order into a structured Rich Card payload for chat timelines.
func OrderCardPayload(ord Order) map[string]any {
	return map[string]any{
		"type":             "order",
		"order_id":         ord.OrderID,
		"sku":              ord.SKU,
		"item_name":        ord.ItemName,
		"amount_cny":       ord.AmountCNY,
		"status":           ord.Status,
		"carrier":          ord.Carrier,
		"tracking_no":      ord.TrackingNo,
		"shipping_address": ord.ShippingAddress,
		"shipping_note":    ord.ShippingNote,
		"refund_id":        ord.RefundID,
	}
}

// RefundResult is returned when a refund commits upstream.
type RefundResult struct {
	RefundID  string  `json:"refund_id"`
	OrderID   string  `json:"order_id"`
	AmountCNY float64 `json:"amount_cny"`
	Reason    string  `json:"reason"`
	Status    string  `json:"status"`
}

// ReturnResult is returned when a return request commits upstream.
type ReturnResult struct {
	ReturnID      string `json:"return_id"`
	OrderID       string `json:"order_id"`
	ReturnAddress string `json:"return_address"`
	Status        string `json:"status"`
}

// Service is a thread-safe in-memory mock e-commerce backend with injectable failure modes.
type Service struct {
	mu           sync.RWMutex
	orders       map[string]*Order
	refundCounts map[string]int
	catalog      []CatalogItem
	customers    map[string]*memCustomer
	failureMode  FailureMode
}

func NewService() *Service {
	now := time.Now()
	s := &Service{
		orders:       make(map[string]*Order),
		refundCounts: make(map[string]int),
	}
	s.orders["ORD-10086"] = &Order{
		OrderID:         "ORD-10086",
		BuyerExternalID: "buyer-alice",
		ItemName:        "无线降噪耳机 Pro",
		AmountCNY:       199.00,
		Status:          "delivered",
		DeliveredAt:     now.Add(-72 * time.Hour),
		Carrier:         "顺丰速运",
		TrackingNo:      "SF100860001",
		ShippingNote:    "已由本人签收（3天前）",
	}
	s.orders["ORD-10087"] = &Order{
		OrderID:         "ORD-10087",
		BuyerExternalID: "buyer-alice",
		ItemName:        "旗舰智能手表 Ultra",
		AmountCNY:       1299.00,
		Status:          "delivered",
		DeliveredAt:     now.Add(-48 * time.Hour),
		Carrier:         "顺丰速运",
		TrackingNo:      "SF100870002",
		ShippingNote:    "已由前台代签（2天前）",
	}
	s.orders["ORD-20001"] = &Order{
		OrderID:         "ORD-20001",
		BuyerExternalID: "buyer-bob",
		ItemName:        "客制化机械键盘 75%",
		AmountCNY:       299.00,
		Status:          "in_transit",
		Carrier:         "顺丰速运",
		TrackingNo:      "SF200010003",
		ShippingNote:    "杭州分拣中心滞留48小时，预计延迟派送",
	}
	s.orders["ORD-30001"] = &Order{
		OrderID:         "ORD-30001",
		BuyerExternalID: "buyer-chen",
		ItemName:        "Type-C 扩展坞 8合1",
		AmountCNY:       89.00,
		Status:          "delivered",
		DeliveredAt:     now.Add(-15 * 24 * time.Hour),
		Carrier:         "中通快递",
		TrackingNo:      "ZT300010004",
		ShippingNote:    "已签收（15天前）",
	}
	return s
}

// SetFailureMode injects a failure mode for subsequent write calls (testing seam).
func (s *Service) SetFailureMode(mode FailureMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failureMode = mode
}

// RefundCount returns how many times an upstream refund executed for orderID.
func (s *Service) RefundCount(orderID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.refundCounts[orderID]
}

// QueryOrder returns order details if owned by buyerExternalID.
func (s *Service) QueryOrder(_ context.Context, buyerExternalID, orderID string) (Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ord, ok := s.orders[orderID]
	if !ok {
		return Order{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return Order{}, ErrOrderForbidden
	}
	return *ord, nil
}

// ListOrdersByBuyer returns orders owned by buyerExternalID, optionally filtered by tab (all|in_transit|delivered|after_sales).
func (s *Service) ListOrdersByBuyer(buyerExternalID, tab string) []Order {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tab = strings.TrimSpace(strings.ToLower(tab))
	out := make([]Order, 0, len(s.orders))
	for _, ord := range s.orders {
		if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
			continue
		}
		switch tab {
		case "", "all":
		case "pending_shipment":
			if ord.Status != "pending_shipment" && ord.Status != "paid" {
				continue
			}
		case "in_transit":
			if ord.Status != "in_transit" {
				continue
			}
		case "delivered":
			if ord.Status != "delivered" {
				continue
			}
		case "after_sales":
			if ord.Status != "refunded" && ord.Status != "return_requested" {
				continue
			}
		}
		out = append(out, *ord)
	}
	slices.SortFunc(out, func(a, b Order) int {
		return strings.Compare(a.OrderID, b.OrderID)
	})
	return out
}

// ProactivePrompt is a contextual quick-action prompt suggested to the Visitor.
type ProactivePrompt struct {
	Label   string `json:"label"`
	Prompt  string `json:"prompt"`
	OrderID string `json:"order_id,omitempty"`
	Kind    string `json:"kind"` // order | policy | handoff
}

// ProactivePromptsResponse returns a contextual greeting and quick prompts derived from the Visitor's live orders.
type ProactivePromptsResponse struct {
	Greeting string            `json:"greeting"`
	Prompts  []ProactivePrompt `json:"prompts"`
}

// BuildProactivePrompts generates contextual quick prompts for buyerExternalID.
func (s *Service) BuildProactivePrompts(buyerExternalID string) ProactivePromptsResponse {
	orders := s.ListOrdersByBuyer(buyerExternalID, "all")
	prompts := make([]ProactivePrompt, 0, 5)
	greeting := "您好！我是 Vera 智能客服助手，可以直接为您查订单、办售后或解答政策。"

	for _, ord := range orders {
		if len(prompts) >= 2 {
			break
		}
		switch ord.Status {
		case "in_transit":
			greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）正在运输中，我可以帮您实时查询物流进度。", ord.OrderID, ord.ItemName)
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("查物流 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("帮我查一下订单 %s 的最新物流进度", ord.OrderID),
				OrderID: ord.OrderID,
				Kind:    "order",
			})
		case "delivered":
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("申请退换 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("我想了解订单 %s（%s）能否申请退货退款", ord.OrderID, ord.ItemName),
				OrderID: ord.OrderID,
				Kind:    "order",
			})
		}
	}

	prompts = append(prompts,
		ProactivePrompt{Label: "运费险怎么赔付？", Prompt: "请问运费险和退货运费补贴规则是什么？", Kind: "policy"},
		ProactivePrompt{Label: "如何补开发票？", Prompt: "订单签收后怎么申请补开电子发票？", Kind: "policy"},
		ProactivePrompt{Label: "转人工客服", Prompt: "我需要转人工客服", Kind: "handoff"},
	)

	return ProactivePromptsResponse{
		Greeting: greeting,
		Prompts:  prompts,
	}
}

// QueryShipping returns shipping and carrier status for an order owned by buyerExternalID.
func (s *Service) QueryShipping(ctx context.Context, buyerExternalID, orderID string) (map[string]any, error) {
	ord, err := s.QueryOrder(ctx, buyerExternalID, orderID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"order_id":      ord.OrderID,
		"carrier":       ord.Carrier,
		"tracking_no":   ord.TrackingNo,
		"status":        ord.Status,
		"shipping_note": ord.ShippingNote,
	}, nil
}

// CreateRefund executes an upstream refund, honoring ownership, 7-day return window, and injected failure modes.
func (s *Service) CreateRefund(_ context.Context, buyerExternalID, orderID, reason, idempotencyKey string) (RefundResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ord, ok := s.orders[orderID]
	if !ok {
		return RefundResult{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return RefundResult{}, ErrOrderForbidden
	}
	if ord.Status == "refunded" {
		return RefundResult{}, ErrAlreadyRefunded
	}
	if !ord.DeliveredAt.IsZero() && time.Since(ord.DeliveredAt) > 7*24*time.Hour {
		return RefundResult{}, ErrReturnWindowExpired
	}

	if s.failureMode == FailureTransient5xx {
		return RefundResult{}, ErrTransientUpstream
	}

	// Simulate commit + timeout_after_commit so ledger marks uncertain and forbids auto-retry.
	s.refundCounts[orderID]++
	refundID := fmt.Sprintf("RF-%s-%d", orderID, s.refundCounts[orderID])
	ord.Status = "refunded"
	ord.RefundID = refundID

	if s.failureMode == FailureTimeoutAfterCommit {
		return RefundResult{}, ErrTimeoutAfterCommit
	}

	return RefundResult{
		RefundID:  refundID,
		OrderID:   ord.OrderID,
		AmountCNY: ord.AmountCNY,
		Reason:    reason,
		Status:    "refunded",
	}, nil
}

// CreateReturn registers a return shipping authorization for an order.
func (s *Service) CreateReturn(_ context.Context, buyerExternalID, orderID, reason string) (ReturnResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ord, ok := s.orders[orderID]
	if !ok {
		return ReturnResult{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return ReturnResult{}, ErrOrderForbidden
	}
	if !ord.DeliveredAt.IsZero() && time.Since(ord.DeliveredAt) > 7*24*time.Hour {
		return ReturnResult{}, ErrReturnWindowExpired
	}

	ord.Status = "return_requested"
	return ReturnResult{
		ReturnID:      "RT-" + orderID,
		OrderID:       orderID,
		ReturnAddress: "浙江省杭州市余杭区仓前售后仓 1 号门（收件人：Vera售后中心）",
		Status:        "return_requested",
	}, nil
}
