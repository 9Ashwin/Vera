package ecommerce

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

var (
	ErrFulfillmentUncertain  = errors.New("order payment confirmed but fulfillment state uncertain; check status before retrying or escalating")
	ErrInvoiceAlreadyIssued  = errors.New("an active invoice already exists for this order; use red_flush_invoice to modify and reissue")
	ErrInvoiceNotFound       = errors.New("no active invoice found for this order")
	ErrInvoiceWindowExceeded = errors.New("order has exceeded the 30-day self-service invoice window")
	ErrInvoiceOrderNotReady  = errors.New("order must be delivered and not refunded before issuing an invoice")
)

// PaymentBreakdown records the itemization of coupons, balance, shipping, and cash paid.
type PaymentBreakdown struct {
	SubtotalCNY        float64 `json:"subtotal_cny"`
	CouponDiscountCNY  float64 `json:"coupon_discount_cny"`
	BalanceDeductedCNY float64 `json:"balance_deducted_cny"`
	ShippingFeeCNY     float64 `json:"shipping_fee_cny"`
	CashPaidCNY        float64 `json:"cash_paid_cny"`
}

// RefundBreakdown records server-calculated multi-channel refund amounts and independent settlement states.
type RefundBreakdown struct {
	RefundMode          string  `json:"refund_mode"` // full | partial
	CashRefundCNY       float64 `json:"cash_refund_cny"`
	CashRefundStatus    string  `json:"cash_refund_status"` // none | pending | settled | failed
	BalanceRefundCNY    float64 `json:"balance_refund_cny"`
	BalanceRefundStatus string  `json:"balance_refund_status"` // none | settled
	CouponRestoreStatus string  `json:"coupon_restore_status"` // none | unlocked | restored | forfeited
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

// ShipmentEvent represents one milestone in an order or parcel carrier tracking timeline.
type ShipmentEvent struct {
	ID         int64     `json:"id,omitempty"`
	OrderID    string    `json:"order_id,omitempty"`
	ParcelID   string    `json:"parcel_id,omitempty"`
	Location   string    `json:"location"`
	Status     string    `json:"status"`
	Detail     string    `json:"detail"`
	OccurredAt time.Time `json:"occurred_at"`
}

// OrderParcel represents one warehouse fulfillment parcel under a potentially split order.
type OrderParcel struct {
	ParcelID     string          `json:"parcel_id"`
	OrderID      string          `json:"order_id,omitempty"`
	Warehouse    string          `json:"warehouse,omitempty"`
	Carrier      string          `json:"carrier"`
	TrackingNo   string          `json:"tracking_no,omitempty"`
	ItemsSummary string          `json:"items_summary"`
	Status       string          `json:"status"` // pending_shipment | in_transit | delivered | exception
	ShippingNote string          `json:"shipping_note,omitempty"`
	DeliveredAt  *time.Time      `json:"delivered_at,omitempty"`
	Events       []ShipmentEvent `json:"events,omitempty"`
}

// InvoiceRecord represents an electronic invoice with dual status and red-flush tracking.
type InvoiceRecord struct {
	InvoiceID       string    `json:"invoice_id"`
	OrderID         string    `json:"order_id"`
	BuyerExternalID string    `json:"buyer_external_id"`
	Title           string    `json:"title"`
	TaxID           string    `json:"tax_id,omitempty"`
	InvoiceType     string    `json:"invoice_type"` // personal_electronic | corporate_electronic | corporate_vat_special
	Email           string    `json:"email,omitempty"`
	AmountCNY       float64   `json:"amount_cny"`
	Status          string    `json:"status"`     // pending | issuing | issued | failed | voided
	RedStatus       string    `json:"red_status"` // none | red_pending | red_issued | red_failed
	PDFURL          string    `json:"pdf_url,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at,omitzero"`
}

// InvoiceProfile represents a buyer's saved reusable billing title and tax ID profile.
type InvoiceProfile struct {
	ProfileID       string    `json:"profile_id"`
	BuyerExternalID string    `json:"buyer_external_id"`
	TitleType       string    `json:"title_type"` // personal | corporate
	Title           string    `json:"title"`
	TaxID           string    `json:"tax_id,omitempty"`
	Email           string    `json:"email,omitempty"`
	IsDefault       bool      `json:"is_default"`
	CreatedAt       time.Time `json:"created_at,omitzero"`
}

// RefundOptions customizes partial/parcel refunds on CreateRefundWithOptions.
type RefundOptions struct {
	RefundMode string `json:"refund_mode,omitempty"` // full | partial
	ParcelID   string `json:"parcel_id,omitempty"`
	ItemCount  int    `json:"item_count,omitempty"`
}

// InvoiceRequestInput carries parameters to issue an electronic invoice.
type InvoiceRequestInput struct {
	OrderID     string `json:"order_id"`
	Title       string `json:"title"`
	TaxID       string `json:"tax_id,omitempty"`
	InvoiceType string `json:"invoice_type,omitempty"`
	Email       string `json:"email,omitempty"`
	SaveProfile bool   `json:"save_profile,omitempty"`
}

// RedFlushInvoiceInput carries updated billing details to void and reissue an existing invoice.
type RedFlushInvoiceInput struct {
	OrderID     string `json:"order_id"`
	Title       string `json:"title"`
	TaxID       string `json:"tax_id,omitempty"`
	InvoiceType string `json:"invoice_type,omitempty"`
	Email       string `json:"email,omitempty"`
	SaveProfile bool   `json:"save_profile,omitempty"`
}

func roundCNY(v float64) float64 {
	return math.Round(v*100) / 100
}

// NormalizedPaymentBreakdown returns PaymentBreakdown with legacy single-scalar AmountCNY fallback.
func NormalizedPaymentBreakdown(ord Order) PaymentBreakdown {
	var pb PaymentBreakdown
	if ord.PaymentBreakdown != nil {
		pb = *ord.PaymentBreakdown
	}
	if pb.SubtotalCNY == 0 && pb.CashPaidCNY == 0 && pb.BalanceDeductedCNY == 0 && ord.AmountCNY > 0 {
		pb.SubtotalCNY = ord.AmountCNY
		pb.CashPaidCNY = ord.AmountCNY
	}
	return pb
}

// ActualPaidCNY returns actual paid value (cash + store balance), falling back to AmountCNY.
func ActualPaidCNY(ord Order) float64 {
	pb := NormalizedPaymentBreakdown(ord)
	if pb.CashPaidCNY > 0 || pb.BalanceDeductedCNY > 0 {
		return roundCNY(pb.CashPaidCNY + pb.BalanceDeductedCNY)
	}
	return ord.AmountCNY
}

// ComputeRefundBreakdown deterministically computes channel-split refunds on the server.
// Full refunds unlock eligible coupons; partial refunds pro-rate paid cash and balance and mark coupons forfeited when threshold breaks.
func ComputeRefundBreakdown(ord Order, mode, parcelID string, itemCount int) (float64, RefundBreakdown) {
	pb := NormalizedPaymentBreakdown(ord)
	cleanMode := strings.ToLower(strings.TrimSpace(mode))
	if cleanMode != "partial" {
		cleanMode = "full"
	}

	if cleanMode == "full" {
		cashRef := roundCNY(pb.CashPaidCNY)
		balRef := roundCNY(pb.BalanceDeductedCNY)
		cashSt := "none"
		if cashRef > 0 {
			cashSt = "settled"
		}
		balSt := "none"
		if balRef > 0 {
			balSt = "settled"
		}
		couponSt := "none"
		if pb.CouponDiscountCNY > 0 {
			couponSt = "unlocked"
		}
		total := roundCNY(cashRef + balRef)
		if total == 0 {
			total = ord.AmountCNY
		}
		return total, RefundBreakdown{
			RefundMode:          "full",
			CashRefundCNY:       cashRef,
			CashRefundStatus:    cashSt,
			BalanceRefundCNY:    balRef,
			BalanceRefundStatus: balSt,
			CouponRestoreStatus: couponSt,
			ShippingRefundCNY:   roundCNY(pb.ShippingFeeCNY),
			ParcelID:            strings.TrimSpace(parcelID),
		}
	}

	ratio := 0.5
	if n := len(ord.Parcels); n > 1 {
		ratio = 1.0 / float64(n)
	} else if itemCount > 0 && ord.ItemSnapshot != nil && ord.ItemSnapshot.Quantity > 1 && itemCount < ord.ItemSnapshot.Quantity {
		ratio = float64(itemCount) / float64(ord.ItemSnapshot.Quantity)
	}
	cashRef := roundCNY(pb.CashPaidCNY * ratio)
	balRef := roundCNY(pb.BalanceDeductedCNY * ratio)
	cashSt := "none"
	if cashRef > 0 {
		cashSt = "settled"
	}
	balSt := "none"
	if balRef > 0 {
		balSt = "settled"
	}
	couponSt := "none"
	if pb.CouponDiscountCNY > 0 {
		couponSt = "forfeited"
	}
	total := roundCNY(cashRef + balRef)
	return total, RefundBreakdown{
		RefundMode:          "partial",
		CashRefundCNY:       cashRef,
		CashRefundStatus:    cashSt,
		BalanceRefundCNY:    balRef,
		BalanceRefundStatus: balSt,
		CouponRestoreStatus: couponSt,
		ShippingRefundCNY:   0,
		ParcelID:            strings.TrimSpace(parcelID),
	}
}

// HasDeliveredParcel reports whether a partially-shipped order has at least one delivered parcel.
func HasDeliveredParcel(ord Order) bool {
	if ord.Status == "delivered" {
		return true
	}
	for _, p := range ord.Parcels {
		if p.Status == "delivered" {
			return true
		}
	}
	return false
}

// IsWithinInvoiceWindow reports whether an order is within the 30-day self-service electronic invoice window.
func IsWithinInvoiceWindow(ord Order, now time.Time) bool {
	if ord.DeliveredAt.IsZero() {
		for _, p := range ord.Parcels {
			if p.DeliveredAt != nil && !p.DeliveredAt.IsZero() {
				return now.Sub(*p.DeliveredAt) <= 30*24*time.Hour
			}
		}
		return true
	}
	return now.Sub(ord.DeliveredAt) <= 30*24*time.Hour
}

// InvoiceCardPayload formats an invoice status & saved profile lookup into a rich UI card.
func InvoiceCardPayload(ord Order, inv *InvoiceRecord, profiles []InvoiceProfile) map[string]any {
	payload := map[string]any{
		"type":           "invoice_card",
		"order_id":       ord.OrderID,
		"item_name":      ord.ItemName,
		"amount_cny":     ActualPaidCNY(ord),
		"order_status":   ord.Status,
		"saved_profiles": profiles,
	}
	if inv != nil {
		payload["invoice_id"] = inv.InvoiceID
		payload["title"] = inv.Title
		payload["tax_id"] = inv.TaxID
		payload["invoice_type"] = inv.InvoiceType
		payload["email"] = inv.Email
		payload["status"] = inv.Status
		payload["red_status"] = inv.RedStatus
		payload["pdf_url"] = inv.PDFURL
	} else {
		payload["status"] = "unissued"
		payload["red_status"] = "none"
	}
	return payload
}

// --- In-Memory Service implementations for invoices, profiles & customers ---

func (s *Service) QueryInvoice(_ context.Context, buyerExternalID, orderID string) (*InvoiceRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ord, ok := s.orders[strings.TrimSpace(orderID)]
	if !ok {
		return nil, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return nil, ErrOrderForbidden
	}
	inv, ok := s.invoices[ord.OrderID]
	if !ok {
		return nil, nil
	}
	copyInv := *inv
	return &copyInv, nil
}

func (s *Service) ListInvoiceProfiles(_ context.Context, buyerExternalID string) ([]InvoiceProfile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	raw := s.invoiceProfiles[strings.TrimSpace(buyerExternalID)]
	out := make([]InvoiceProfile, len(raw))
	copy(out, raw)
	return out, nil
}

func (s *Service) RequestInvoice(_ context.Context, buyerExternalID string, in InvoiceRequestInput) (InvoiceRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ord, ok := s.orders[strings.TrimSpace(in.OrderID)]
	if !ok {
		return InvoiceRecord{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return InvoiceRecord{}, ErrOrderForbidden
	}
	if ord.FulfillmentState == "fulfillment_uncertain" || ord.FulfillmentState == "fulfillment_pending" {
		return InvoiceRecord{}, ErrFulfillmentUncertain
	}
	if ord.Status == "refunded" {
		return InvoiceRecord{}, ErrAlreadyRefunded
	}
	if !HasDeliveredParcel(*ord) {
		return InvoiceRecord{}, ErrInvoiceOrderNotReady
	}
	if !IsWithinInvoiceWindow(*ord, time.Now()) {
		return InvoiceRecord{}, ErrInvoiceWindowExceeded
	}
	if existing, exists := s.invoices[ord.OrderID]; exists && existing.Status != "voided" {
		return InvoiceRecord{}, ErrInvoiceAlreadyIssued
	}

	title := cmp.Or(strings.TrimSpace(in.Title), "个人")
	invType := cmp.Or(strings.TrimSpace(in.InvoiceType), "personal_electronic")
	status := "issued"
	if invType == "corporate_vat_special" {
		status = "pending"
	}
	s.invoiceSeq++
	now := time.Now().UTC()
	invID := fmt.Sprintf("INV-%s-%d", ord.OrderID, s.invoiceSeq)
	rec := &InvoiceRecord{
		InvoiceID:       invID,
		OrderID:         ord.OrderID,
		BuyerExternalID: ord.BuyerExternalID,
		Title:           title,
		TaxID:           strings.TrimSpace(in.TaxID),
		InvoiceType:     invType,
		Email:           strings.TrimSpace(in.Email),
		AmountCNY:       ActualPaidCNY(*ord),
		Status:          status,
		RedStatus:       "none",
		PDFURL:          fmt.Sprintf("/api/v1/commerce/invoices/%s.pdf", invID),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	s.invoices[ord.OrderID] = rec
	ord.InvoiceStatus = status
	if in.SaveProfile {
		s.upsertMemInvoiceProfileLocked(ord.BuyerExternalID, title, rec.TaxID, invType, rec.Email)
	}
	return *rec, nil
}

func (s *Service) RedFlushInvoice(_ context.Context, buyerExternalID string, in RedFlushInvoiceInput) (InvoiceRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ord, ok := s.orders[strings.TrimSpace(in.OrderID)]
	if !ok {
		return InvoiceRecord{}, ErrOrderNotFound
	}
	if buyerExternalID != "" && ord.BuyerExternalID != buyerExternalID {
		return InvoiceRecord{}, ErrOrderForbidden
	}
	prev, exists := s.invoices[ord.OrderID]
	if !exists || prev.Status == "voided" {
		return InvoiceRecord{}, ErrInvoiceNotFound
	}

	title := cmp.Or(strings.TrimSpace(in.Title), prev.Title)
	invType := cmp.Or(strings.TrimSpace(in.InvoiceType), prev.InvoiceType)
	taxID := cmp.Or(strings.TrimSpace(in.TaxID), prev.TaxID)
	email := cmp.Or(strings.TrimSpace(in.Email), prev.Email)
	status := "issued"
	if invType == "corporate_vat_special" {
		status = "pending"
	}
	s.invoiceSeq++
	now := time.Now().UTC()
	invID := fmt.Sprintf("INV-%s-%d", ord.OrderID, s.invoiceSeq)
	rec := &InvoiceRecord{
		InvoiceID:       invID,
		OrderID:         ord.OrderID,
		BuyerExternalID: ord.BuyerExternalID,
		Title:           title,
		TaxID:           taxID,
		InvoiceType:     invType,
		Email:           email,
		AmountCNY:       ActualPaidCNY(*ord),
		Status:          status,
		RedStatus:       "red_issued",
		PDFURL:          fmt.Sprintf("/api/v1/commerce/invoices/%s.pdf", invID),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	s.invoices[ord.OrderID] = rec
	ord.InvoiceStatus = status
	if in.SaveProfile {
		s.upsertMemInvoiceProfileLocked(ord.BuyerExternalID, title, taxID, invType, email)
	}
	return *rec, nil
}

func (s *Service) upsertMemInvoiceProfileLocked(buyerID, title, taxID, invType, email string) {
	if s.invoiceProfiles == nil {
		s.invoiceProfiles = make(map[string][]InvoiceProfile)
	}
	titleType := "personal"
	if strings.Contains(invType, "corporate") || strings.TrimSpace(taxID) != "" {
		titleType = "corporate"
	}
	profs := s.invoiceProfiles[buyerID]
	for i := range profs {
		profs[i].IsDefault = false
	}
	prof := InvoiceProfile{
		ProfileID:       fmt.Sprintf("PROF-%s-%d", buyerID, len(profs)+1),
		BuyerExternalID: buyerID,
		TitleType:       titleType,
		Title:           title,
		TaxID:           taxID,
		Email:           email,
		IsDefault:       true,
		CreatedAt:       time.Now().UTC(),
	}
	s.invoiceProfiles[buyerID] = append([]InvoiceProfile{prof}, profs...)
}

func (s *Service) GetCustomer(_ context.Context, customerID string) (StorefrontCustomer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureStorefrontSeedLocked()
	cid := strings.TrimSpace(customerID)
	for _, rec := range s.customers {
		if rec.dto.CustomerID == cid || rec.dto.Handle == cid {
			return rec.dto, nil
		}
	}
	return StorefrontCustomer{}, ErrOrderNotFound
}

// --- HTTPClient implementations for invoices, profiles & customers ---

func decodeCommerceSpecificError(status int, raw []byte, fallback error) error {
	msg := strings.ToLower(strings.TrimSpace(string(raw)))
	switch {
	case strings.Contains(msg, "uncertain"):
		return ErrFulfillmentUncertain
	case strings.Contains(msg, "already exists") || strings.Contains(msg, "red_flush"):
		return ErrInvoiceAlreadyIssued
	case strings.Contains(msg, "invoice not found") || strings.Contains(msg, "no active invoice"):
		return ErrInvoiceNotFound
	case strings.Contains(msg, "30-day") || strings.Contains(msg, "30 day"):
		return ErrInvoiceWindowExceeded
	case strings.Contains(msg, "must be delivered"):
		return ErrInvoiceOrderNotReady
	case status == http.StatusNotFound:
		return ErrOrderNotFound
	case status == http.StatusForbidden:
		return ErrOrderForbidden
	case status == http.StatusConflict:
		return ErrAlreadyRefunded
	case status == http.StatusUnprocessableEntity:
		return ErrReturnWindowExpired
	default:
		if fallback != nil {
			return fallback
		}
		return ErrTransientUpstream
	}
}

func (c *HTTPClient) QueryInvoice(ctx context.Context, buyerExternalID, orderID string) (*InvoiceRecord, error) {
	q := url.Values{}
	if buyerExternalID != "" {
		q.Set("buyer_id", buyerExternalID)
	}
	path := "/v1/invoices/" + url.PathEscape(strings.TrimSpace(orderID))
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, status, err := c.doSigned(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, ErrTransientUpstream
	}
	if status == http.StatusNotFound && strings.Contains(strings.ToLower(string(raw)), "invoice") {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, decodeCommerceSpecificError(status, raw, nil)
	}
	var inv InvoiceRecord
	if err := json.Unmarshal(raw, &inv); err != nil {
		return nil, fmt.Errorf("decode invoice: %w", err)
	}
	return &inv, nil
}

func (c *HTTPClient) ListInvoiceProfiles(ctx context.Context, buyerExternalID string) ([]InvoiceProfile, error) {
	q := url.Values{}
	q.Set("buyer_id", strings.TrimSpace(buyerExternalID))
	raw, status, err := c.doSigned(ctx, http.MethodGet, "/v1/invoice-profiles?"+q.Encode(), nil, "")
	if err != nil {
		return nil, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return nil, decodeCommerceSpecificError(status, raw, nil)
	}
	var resp struct {
		Profiles []InvoiceProfile `json:"profiles"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode invoice profiles: %w", err)
	}
	slices.SortStableFunc(resp.Profiles, func(a, b InvoiceProfile) int {
		if a.IsDefault != b.IsDefault {
			if a.IsDefault {
				return -1
			}
			return 1
		}
		return 0
	})
	return resp.Profiles, nil
}

func (c *HTTPClient) RequestInvoice(ctx context.Context, buyerExternalID string, in InvoiceRequestInput) (InvoiceRecord, error) {
	payload := map[string]any{
		"buyer_id":     buyerExternalID,
		"order_id":     in.OrderID,
		"title":        in.Title,
		"tax_id":       in.TaxID,
		"invoice_type": in.InvoiceType,
		"email":        in.Email,
		"save_profile": in.SaveProfile,
	}
	raw, status, err := c.doSigned(ctx, http.MethodPost, "/v1/invoices", payload, "")
	if err != nil {
		return InvoiceRecord{}, ErrTransientUpstream
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return InvoiceRecord{}, decodeCommerceSpecificError(status, raw, nil)
	}
	var rec InvoiceRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return InvoiceRecord{}, fmt.Errorf("decode created invoice: %w", err)
	}
	return rec, nil
}

func (c *HTTPClient) RedFlushInvoice(ctx context.Context, buyerExternalID string, in RedFlushInvoiceInput) (InvoiceRecord, error) {
	path := "/v1/invoices/" + url.PathEscape(strings.TrimSpace(in.OrderID)) + "/red-flush"
	payload := map[string]any{
		"buyer_id":     buyerExternalID,
		"title":        in.Title,
		"tax_id":       in.TaxID,
		"invoice_type": in.InvoiceType,
		"email":        in.Email,
		"save_profile": in.SaveProfile,
	}
	raw, status, err := c.doSigned(ctx, http.MethodPost, path, payload, "")
	if err != nil {
		return InvoiceRecord{}, ErrTransientUpstream
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return InvoiceRecord{}, decodeCommerceSpecificError(status, raw, nil)
	}
	var rec InvoiceRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return InvoiceRecord{}, fmt.Errorf("decode red-flushed invoice: %w", err)
	}
	return rec, nil
}

func (c *HTTPClient) GetCustomer(ctx context.Context, customerID string) (StorefrontCustomer, error) {
	path := "/v1/customers/" + url.PathEscape(strings.TrimSpace(customerID))
	raw, status, err := c.doSigned(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return StorefrontCustomer{}, ErrTransientUpstream
	}
	if status != http.StatusOK {
		return StorefrontCustomer{}, decodeStorefrontError(status, raw)
	}
	var cust StorefrontCustomer
	if err := json.Unmarshal(raw, &cust); err != nil {
		return StorefrontCustomer{}, fmt.Errorf("decode customer: %w", err)
	}
	return cust, nil
}
