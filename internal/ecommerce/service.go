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
	OrderID          string             `json:"order_id"`
	BuyerExternalID  string             `json:"buyer_external_id"`
	SKU              string             `json:"sku,omitempty"`
	ItemName         string             `json:"item_name"`
	AmountCNY        float64            `json:"amount_cny"`
	PaymentBreakdown *PaymentBreakdown  `json:"payment_breakdown,omitempty"`
	RefundBreakdown  *RefundBreakdown   `json:"refund_breakdown,omitempty"`
	ItemSnapshot     *OrderItemSnapshot `json:"item_snapshot,omitempty"`
	FulfillmentState string             `json:"fulfillment_state,omitempty"`
	Parcels          []OrderParcel      `json:"parcels,omitempty"`
	InvoiceStatus    string             `json:"invoice_status,omitempty"`
	Status           string             `json:"status"` // pending_shipment | paid | in_transit | delivered | refunded | return_requested
	DeliveredAt      time.Time          `json:"delivered_at,omitzero"`
	Carrier          string             `json:"carrier"`
	TrackingNo       string             `json:"tracking_no"`
	ShippingAddress  string             `json:"shipping_address,omitempty"`
	ShippingNote     string             `json:"shipping_note"`
	RefundID         string             `json:"refund_id,omitempty"`
}

// ReturnWindowDays defines the self-service 7-day no-reason return eligibility period after delivery.
const ReturnWindowDays = 7

// WithinReturnWindow reports whether a delivered order is still inside the 7-day no-reason window.
// When DeliveredAt is unset, callers fall back to upstream return policy validation.
func (o Order) WithinReturnWindow(now time.Time) bool {
	if o.DeliveredAt.IsZero() {
		return true
	}
	return now.Sub(o.DeliveredAt) <= ReturnWindowDays*24*time.Hour
}

// OrderCardPayload formats an Order into a structured Rich Card payload for chat timelines.
func OrderCardPayload(ord Order) map[string]any {
	payload := map[string]any{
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
	if ord.PaymentBreakdown != nil {
		payload["payment_breakdown"] = ord.PaymentBreakdown
	}
	if ord.RefundBreakdown != nil {
		payload["refund_breakdown"] = ord.RefundBreakdown
	}
	if ord.ItemSnapshot != nil {
		payload["item_snapshot"] = ord.ItemSnapshot
	}
	if ord.FulfillmentState != "" && ord.FulfillmentState != "normal" {
		payload["fulfillment_state"] = ord.FulfillmentState
	}
	if len(ord.Parcels) > 0 {
		payload["parcels"] = ord.Parcels
	}
	if ord.InvoiceStatus != "" {
		payload["invoice_status"] = ord.InvoiceStatus
	}
	if !ord.DeliveredAt.IsZero() {
		payload["delivered_at"] = ord.DeliveredAt.Format(time.RFC3339)
		if ord.Status == "delivered" {
			payload["within_7day_return_window"] = ord.WithinReturnWindow(time.Now())
		}
	}
	return payload
}

// RefundResult is returned when a refund commits upstream.
type RefundResult struct {
	RefundID        string           `json:"refund_id"`
	OrderID         string           `json:"order_id"`
	AmountCNY       float64          `json:"amount_cny"`
	RefundBreakdown *RefundBreakdown `json:"refund_breakdown,omitempty"`
	Reason          string           `json:"reason"`
	Status          string           `json:"status"`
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
	mu              sync.RWMutex
	orders          map[string]*Order
	refundCounts    map[string]int
	invoices        map[string]*InvoiceRecord
	invoiceSeq      int
	invoiceProfiles map[string][]InvoiceProfile
	catalog         []CatalogItem
	customers       map[string]*memCustomer
	failureMode     FailureMode
}

func NewService() *Service {
	now := time.Now()
	orders := CanonicalDemoOrders(now)
	orderMap := make(map[string]*Order, len(orders))
	for i := range orders {
		ord := orders[i]
		orderMap[ord.OrderID] = &ord
	}
	return &Service{
		orders:          orderMap,
		refundCounts:    make(map[string]int),
		invoices:        make(map[string]*InvoiceRecord),
		invoiceProfiles: make(map[string][]InvoiceProfile),
	}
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

// ListOrdersByBuyer returns orders owned by buyerExternalID, optionally filtered by tab.
func (s *Service) ListOrdersByBuyer(buyerExternalID, tab string) []Order {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tab = strings.TrimSpace(strings.ToLower(tab))
	out := make([]Order, 0, len(s.orders))
	for _, ord := range s.orders {
		if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
			continue
		}
		copyOrd := *ord
		if inv, ok := s.invoices[ord.OrderID]; ok && inv.Status != "voided" {
			copyOrd.InvoiceStatus = inv.Status
		}
		switch tab {
		case "", "all":
		case "pending_shipment":
			if copyOrd.Status != "pending_shipment" && copyOrd.Status != "paid" && copyOrd.FulfillmentState != "fulfillment_uncertain" {
				continue
			}
		case "in_transit":
			if copyOrd.Status != "in_transit" {
				continue
			}
		case "delivered":
			if copyOrd.Status != "delivered" {
				continue
			}
		case "after_sales":
			if copyOrd.Status != "refunded" && copyOrd.Status != "return_requested" {
				continue
			}
		case "invoiceable":
			if copyOrd.Status == "refunded" || copyOrd.FulfillmentState == "fulfillment_uncertain" || (!HasDeliveredParcel(copyOrd) && copyOrd.InvoiceStatus == "") {
				continue
			}
		}
		out = append(out, copyOrd)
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
	return BuildProactivePromptsFromOrders(s.ListOrdersByBuyer(buyerExternalID, "all"))
}

// QueryShipping returns shipping and carrier status for an order owned by buyerExternalID.
func (s *Service) QueryShipping(ctx context.Context, buyerExternalID, orderID string) (map[string]any, error) {
	ord, err := s.QueryOrder(ctx, buyerExternalID, orderID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"order_id":          ord.OrderID,
		"carrier":           ord.Carrier,
		"tracking_no":       ord.TrackingNo,
		"status":            ord.Status,
		"fulfillment_state": ord.FulfillmentState,
		"shipping_note":     ord.ShippingNote,
	}
	if len(ord.Parcels) > 0 {
		out["parcels"] = ord.Parcels
	}
	return out, nil
}

// CreateRefund executes an upstream refund, honoring ownership, 7-day return window, and injected failure modes.
func (s *Service) CreateRefund(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string) (RefundResult, error) {
	return s.CreateRefundWithOptions(ctx, buyerExternalID, orderID, reason, idempotencyKey, RefundOptions{})
}

// CreateRefundWithOptions executes an upstream full or partial refund and records server-computed breakdown channels.
func (s *Service) CreateRefundWithOptions(_ context.Context, buyerExternalID, orderID, reason, idempotencyKey string, opts RefundOptions) (RefundResult, error) {
	_ = idempotencyKey
	s.mu.Lock()
	defer s.mu.Unlock()

	ord, ok := s.orders[orderID]
	if !ok {
		return RefundResult{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return RefundResult{}, ErrOrderForbidden
	}
	if ord.FulfillmentState == "fulfillment_uncertain" || ord.FulfillmentState == "fulfillment_pending" {
		return RefundResult{}, ErrFulfillmentUncertain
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
	amt, bd := ComputeRefundBreakdown(*ord, opts.RefundMode, opts.ParcelID, opts.ItemCount)
	ord.RefundBreakdown = &bd
	ord.Status = "refunded"
	ord.RefundID = refundID

	if s.failureMode == FailureTimeoutAfterCommit {
		return RefundResult{}, ErrTimeoutAfterCommit
	}

	return RefundResult{
		RefundID:        refundID,
		OrderID:         ord.OrderID,
		AmountCNY:       amt,
		RefundBreakdown: &bd,
		Reason:          reason,
		Status:          "refunded",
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
