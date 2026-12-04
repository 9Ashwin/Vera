package model

import (
	"errors"
	"time"
)

var (
	ErrOrderNotFound        = errors.New("order not found")
	ErrOrderForbidden       = errors.New("order belongs to another buyer")
	ErrOrderAlreadyRefunded = errors.New("order already refunded")
	ErrWindowExceeded       = errors.New("exceeded 7-day return window")
	ErrAddressLocked        = errors.New("cannot modify address after shipment dispatch")
	ErrOutOfStock           = errors.New("insufficient inventory stock")
	ErrCustomerExists       = errors.New("customer handle already registered")
	ErrInvalidCredentials   = errors.New("invalid customer handle or password")
	ErrInvalidTransition    = errors.New("order cannot advance from current status")
)

// Order is a persistent e-commerce order stored in the independent commerce schema.
type Order struct {
	OrderID         string     `json:"order_id"`
	BuyerExternalID string     `json:"buyer_external_id"`
	SKU             string     `json:"sku,omitempty"`
	ItemName        string     `json:"item_name"`
	AmountCNY       float64    `json:"amount_cny"`
	Status          string     `json:"status"`
	DeliveredAt     *time.Time `json:"delivered_at,omitempty"`
	Carrier         string     `json:"carrier"`
	TrackingNo      string     `json:"tracking_no"`
	ShippingAddress string     `json:"shipping_address,omitempty"`
	ShippingNote    string     `json:"shipping_note"`
	RefundID        string     `json:"refund_id,omitempty"`
}

// ShipmentEvent represents one milestone in an order's carrier tracking timeline.
type ShipmentEvent struct {
	ID         int64     `json:"id"`
	OrderID    string    `json:"order_id"`
	Location   string    `json:"location"`
	Status     string    `json:"status"`
	Detail     string    `json:"detail"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ShippingDetail is returned by GET /v1/orders/{id}/shipping.
type ShippingDetail struct {
	OrderID         string          `json:"order_id"`
	Carrier         string          `json:"carrier"`
	TrackingNo      string          `json:"tracking_no"`
	Status          string          `json:"status"`
	ShippingAddress string          `json:"shipping_address,omitempty"`
	ShippingNote    string          `json:"shipping_note"`
	Events          []ShipmentEvent `json:"events,omitempty"`
}

// RefundRecord represents a persisted refund transaction in the commerce service.
type RefundRecord struct {
	RefundID        string    `json:"refund_id"`
	OrderID         string    `json:"order_id"`
	BuyerExternalID string    `json:"buyer_external_id,omitempty"`
	AmountCNY       float64   `json:"amount_cny"`
	Reason          string    `json:"reason"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at,omitempty"`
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
	AmountCNY       float64   `json:"amount_cny"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
}
