package model

import (
	"errors"
	"time"
)

var (
	ErrOrderNotFound         = errors.New("order not found")
	ErrOrderForbidden        = errors.New("order belongs to another buyer")
	ErrOrderAlreadyRefunded  = errors.New("order already refunded")
	ErrWindowExceeded        = errors.New("exceeded 7-day return window")
	ErrAddressLocked         = errors.New("cannot modify address after shipment dispatch")
	ErrOutOfStock            = errors.New("insufficient inventory stock")
	ErrCustomerExists        = errors.New("customer handle already registered")
	ErrInvalidCredentials    = errors.New("invalid customer handle or password")
	ErrInvalidTransition     = errors.New("order cannot advance from current status")
	ErrFulfillmentUncertain  = errors.New("order payment confirmed but fulfillment state uncertain")
	ErrInvoiceAlreadyIssued  = errors.New("active invoice already exists for this order; use red-flush")
	ErrInvoiceNotFound       = errors.New("no active invoice found for this order")
	ErrInvoiceWindowExceeded = errors.New("order has exceeded the 30-day invoice issuance window")
	ErrInvoiceOrderNotReady  = errors.New("order must be delivered before self-service invoicing")
)

// PaymentBreakdown records the itemization of coupons, balance, shipping, and cash paid.
type PaymentBreakdown struct {
	SubtotalCNY        float64 `json:"subtotal_cny"`
	CouponDiscountCNY  float64 `json:"coupon_discount_cny"`
	BalanceDeductedCny float64 `json:"balance_deducted_cny"`
	ShippingFeeCNY     float64 `json:"shipping_fee_cny"`
	CashPaidCNY        float64 `json:"cash_paid_cny"`
}

// RefundBreakdown records server-calculated multi-channel refund amounts and independent settlement states.
type RefundBreakdown struct {
	RefundMode          string  `json:"refund_mode"`
	CashRefundCNY       float64 `json:"cash_refund_cny"`
	CashRefundStatus    string  `json:"cash_refund_status"`
	BalanceRefundCNY    float64 `json:"balance_refund_cny"`
	BalanceRefundStatus string  `json:"balance_refund_status"`
	CouponRestoreStatus string  `json:"coupon_restore_status"`
	ShippingRefundCNY   float64 `json:"shipping_refund_cny"`
	ParcelID            string  `json:"parcel_id,omitempty"`
}

// OrderItemSnapshot captures immutable product metadata and warranty terms at checkout time.
type OrderItemSnapshot struct {
	SKU            string   `json:"sku,omitempty"`
	ItemName       string   `json:"item_name,omitempty"`
	Specs          []string `json:"specs,omitempty"`
	UnitPriceCNY   float64  `json:"unit_price_cny,omitempty"`
	Quantity       int      `json:"quantity,omitempty"`
	ImageURL       string   `json:"image_url,omitempty"`
	WarrantyPolicy string   `json:"warranty_policy,omitempty"`
	CapturedAt     string   `json:"captured_at,omitempty"`
}

// OrderParcel represents one warehouse fulfillment parcel under a potentially split order.
type OrderParcel struct {
	ParcelID     string          `json:"parcel_id"`
	OrderID      string          `json:"order_id,omitempty"`
	Warehouse    string          `json:"warehouse,omitempty"`
	Carrier      string          `json:"carrier"`
	TrackingNo   string          `json:"tracking_no,omitempty"`
	ItemsSummary string          `json:"items_summary"`
	Status       string          `json:"status"`
	ShippingNote string          `json:"shipping_note,omitempty"`
	DeliveredAt  *time.Time      `json:"delivered_at,omitempty"`
	Events       []ShipmentEvent `json:"events,omitempty"`
}

// Order is a persistent e-commerce order stored in the independent commerce schema.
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
	Status           string             `json:"status"`
	DeliveredAt      *time.Time         `json:"delivered_at,omitempty"`
	Carrier          string             `json:"carrier"`
	TrackingNo       string             `json:"tracking_no"`
	ShippingAddress  string             `json:"shipping_address,omitempty"`
	ShippingNote     string             `json:"shipping_note"`
	RefundID         string             `json:"refund_id,omitempty"`
}

// ShipmentEvent represents one milestone in an order's carrier tracking timeline.
type ShipmentEvent struct {
	ID         int64     `json:"id"`
	OrderID    string    `json:"order_id"`
	ParcelID   string    `json:"parcel_id,omitempty"`
	Location   string    `json:"location"`
	Status     string    `json:"status"`
	Detail     string    `json:"detail"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ShippingDetail is returned by GET /v1/orders/{id}/shipping.
type ShippingDetail struct {
	OrderID          string          `json:"order_id"`
	Carrier          string          `json:"carrier"`
	TrackingNo       string          `json:"tracking_no"`
	Status           string          `json:"status"`
	FulfillmentState string          `json:"fulfillment_state,omitempty"`
	ShippingAddress  string          `json:"shipping_address,omitempty"`
	ShippingNote     string          `json:"shipping_note"`
	Parcels          []OrderParcel   `json:"parcels,omitempty"`
	Events           []ShipmentEvent `json:"events,omitempty"`
}

// RefundRecord represents a persisted refund transaction in the commerce service.
type RefundRecord struct {
	RefundID        string           `json:"refund_id"`
	OrderID         string           `json:"order_id"`
	BuyerExternalID string           `json:"buyer_external_id,omitempty"`
	AmountCNY       float64          `json:"amount_cny"`
	RefundBreakdown *RefundBreakdown `json:"refund_breakdown,omitempty"`
	Reason          string           `json:"reason"`
	Status          string           `json:"status"`
	CreatedAt       time.Time        `json:"created_at,omitempty"`
}

// ReturnRecord represents a persisted return merchandise authorization (RMA).
type ReturnRecord struct {
	ReturnID        string    `json:"return_id"`
	OrderID         string    `json:"order_id"`
	BuyerExternalID string    `json:"buyer_external_id,omitempty"`
	Reason          string    `json:"reason"`
	ReturnAddress   string    `json:"return_address"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at,omitempty"`
}

// InventoryItem represents SKU stock availability and catalog metadata.
type InventoryItem struct {
	SKU            string    `json:"sku"`
	ItemName       string    `json:"item_name"`
	PriceCNY       float64   `json:"price_cny"`
	Available      int       `json:"available"`
	Warehouse      string    `json:"warehouse"`
	Subtitle       string    `json:"subtitle,omitempty"`
	Description    string    `json:"description,omitempty"`
	Category       string    `json:"category,omitempty"`
	ImageURL       string    `json:"image_url,omitempty"`
	Specs          []string  `json:"specs,omitempty"`
	WarrantyPolicy string    `json:"warranty_policy,omitempty"`
	UpdatedAt      time.Time `json:"updated_at,omitzero"`
}

// Customer represents a registered storefront customer account (excluding password_hash).
type Customer struct {
	CustomerID     string    `json:"customer_id"`
	Handle         string    `json:"handle"`
	DisplayName    string    `json:"display_name"`
	Phone          string    `json:"phone,omitempty"`
	DefaultAddress string    `json:"default_address,omitempty"`
	CreatedAt      time.Time `json:"created_at,omitzero"`
}

// InvoiceRecord represents an electronic invoice tied to an order.
type InvoiceRecord struct {
	InvoiceID       string    `json:"invoice_id"`
	OrderID         string    `json:"order_id"`
	BuyerExternalID string    `json:"buyer_external_id"`
	Title           string    `json:"title"`
	TaxID           string    `json:"tax_id,omitempty"`
	InvoiceType     string    `json:"invoice_type"`
	Email           string    `json:"email,omitempty"`
	AmountCNY       float64   `json:"amount_cny"`
	Status          string    `json:"status"`
	RedStatus       string    `json:"red_status"`
	PDFURL          string    `json:"pdf_url,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at,omitzero"`
}

// InvoiceProfile represents a saved billing title & tax ID profile.
type InvoiceProfile struct {
	ProfileID       string    `json:"profile_id"`
	BuyerExternalID string    `json:"buyer_external_id"`
	TitleType       string    `json:"title_type"`
	Title           string    `json:"title"`
	TaxID           string    `json:"tax_id,omitempty"`
	Email           string    `json:"email,omitempty"`
	IsDefault       bool      `json:"is_default"`
	CreatedAt       time.Time `json:"created_at,omitzero"`
}
