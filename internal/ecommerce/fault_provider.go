package ecommerce

import (
	"context"
	"fmt"

	"github.com/9Ashwin/vera/internal/fault"
)

// FaultProvider wraps a commerce Provider/StorefrontProvider and injects
// environment-gated faults before delegating to the live backend. It preserves
// the StorefrontProvider surface used by query_product_catalog.
type FaultProvider struct {
	next   Provider
	faults *fault.Registry
}

var (
	_ Provider           = (*FaultProvider)(nil)
	_ StorefrontProvider = (*FaultProvider)(nil)
)

type faultBypassKey struct{}

// WithoutFaultInjection marks ctx so FaultProvider delegates directly to the live
// backend. Storefront browsing uses this to stay available during agent fault drills.
func WithoutFaultInjection(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, faultBypassKey{}, true)
}

func faultsBypassed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	bypass, _ := ctx.Value(faultBypassKey{}).(bool)
	return bypass
}

// NewFaultProvider wraps next with deterministic fault injection from faults.
func NewFaultProvider(next Provider, faults *fault.Registry) *FaultProvider {
	return &FaultProvider{next: next, faults: faults}
}

func (p *FaultProvider) check(ctx context.Context, target string) error {
	if p == nil || p.faults == nil || faultsBypassed(ctx) {
		return nil
	}
	return p.faults.ApplyCommerceFault(ctx, target)
}

func (p *FaultProvider) QueryOrder(ctx context.Context, buyerExternalID, orderID string) (Order, error) {
	if err := p.check(ctx, "query_order"); err != nil {
		return Order{}, err
	}
	return p.next.QueryOrder(ctx, buyerExternalID, orderID)
}

func (p *FaultProvider) QueryShipping(ctx context.Context, buyerExternalID, orderID string) (map[string]any, error) {
	if err := p.check(ctx, "query_shipping"); err != nil {
		return nil, err
	}
	return p.next.QueryShipping(ctx, buyerExternalID, orderID)
}

func (p *FaultProvider) ListOrdersByBuyer(buyerExternalID, tab string) []Order {
	return p.next.ListOrdersByBuyer(buyerExternalID, tab)
}

func (p *FaultProvider) BuildProactivePrompts(buyerExternalID string) ProactivePromptsResponse {
	return p.next.BuildProactivePrompts(buyerExternalID)
}

func (p *FaultProvider) CreateRefund(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string) (RefundResult, error) {
	if err := p.check(ctx, "create_refund"); err != nil {
		return RefundResult{}, err
	}
	return p.next.CreateRefund(ctx, buyerExternalID, orderID, reason, idempotencyKey)
}

func (p *FaultProvider) CreateRefundWithOptions(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string, opts RefundOptions) (RefundResult, error) {
	if err := p.check(ctx, "create_refund"); err != nil {
		return RefundResult{}, err
	}
	return p.next.CreateRefundWithOptions(ctx, buyerExternalID, orderID, reason, idempotencyKey, opts)
}

func (p *FaultProvider) CreateReturn(ctx context.Context, buyerExternalID, orderID, reason string) (ReturnResult, error) {
	if err := p.check(ctx, "create_return"); err != nil {
		return ReturnResult{}, err
	}
	return p.next.CreateReturn(ctx, buyerExternalID, orderID, reason)
}

func (p *FaultProvider) QueryInvoice(ctx context.Context, buyerExternalID, orderID string) (*InvoiceRecord, error) {
	if err := p.check(ctx, "query_invoice"); err != nil {
		return nil, err
	}
	return p.next.QueryInvoice(ctx, buyerExternalID, orderID)
}

func (p *FaultProvider) RequestInvoice(ctx context.Context, buyerExternalID string, in InvoiceRequestInput) (InvoiceRecord, error) {
	if err := p.check(ctx, "request_invoice"); err != nil {
		return InvoiceRecord{}, err
	}
	return p.next.RequestInvoice(ctx, buyerExternalID, in)
}

func (p *FaultProvider) RedFlushInvoice(ctx context.Context, buyerExternalID string, in RedFlushInvoiceInput) (InvoiceRecord, error) {
	if err := p.check(ctx, "red_flush_invoice"); err != nil {
		return InvoiceRecord{}, err
	}
	return p.next.RedFlushInvoice(ctx, buyerExternalID, in)
}

func (p *FaultProvider) ListInvoiceProfiles(ctx context.Context, buyerExternalID string) ([]InvoiceProfile, error) {
	return p.next.ListInvoiceProfiles(ctx, buyerExternalID)
}

func (p *FaultProvider) storefront() (StorefrontProvider, error) {
	sp, ok := p.next.(StorefrontProvider)
	if !ok {
		return nil, fmt.Errorf("product catalog unavailable")
	}
	return sp, nil
}

func (p *FaultProvider) ListCatalog(ctx context.Context) ([]CatalogItem, error) {
	if err := p.check(ctx, "query_product_catalog"); err != nil {
		return nil, err
	}
	sp, err := p.storefront()
	if err != nil {
		return nil, err
	}
	return sp.ListCatalog(ctx)
}

func (p *FaultProvider) RegisterCustomer(ctx context.Context, in RegisterCustomerInput) (StorefrontCustomer, error) {
	if err := p.check(ctx, "register_customer"); err != nil {
		return StorefrontCustomer{}, err
	}
	sp, err := p.storefront()
	if err != nil {
		return StorefrontCustomer{}, err
	}
	return sp.RegisterCustomer(ctx, in)
}

func (p *FaultProvider) LoginCustomer(ctx context.Context, in LoginCustomerInput) (StorefrontCustomer, error) {
	if err := p.check(ctx, "login_customer"); err != nil {
		return StorefrontCustomer{}, err
	}
	sp, err := p.storefront()
	if err != nil {
		return StorefrontCustomer{}, err
	}
	return sp.LoginCustomer(ctx, in)
}

func (p *FaultProvider) GetCustomer(ctx context.Context, customerID string) (StorefrontCustomer, error) {
	if err := p.check(ctx, "query_customer"); err != nil {
		return StorefrontCustomer{}, err
	}
	sp, err := p.storefront()
	if err != nil {
		return StorefrontCustomer{}, err
	}
	return sp.GetCustomer(ctx, customerID)
}

func (p *FaultProvider) CheckoutOrder(ctx context.Context, in CheckoutInput) (Order, error) {
	if err := p.check(ctx, "checkout_order"); err != nil {
		return Order{}, err
	}
	sp, err := p.storefront()
	if err != nil {
		return Order{}, err
	}
	return sp.CheckoutOrder(ctx, in)
}

func (p *FaultProvider) AdvanceOrder(ctx context.Context, buyerExternalID, orderID, targetStatus string) (Order, error) {
	if err := p.check(ctx, "advance_order"); err != nil {
		return Order{}, err
	}
	sp, err := p.storefront()
	if err != nil {
		return Order{}, err
	}
	return sp.AdvanceOrder(ctx, buyerExternalID, orderID, targetStatus)
}

func (p *FaultProvider) UpdateCustomerAddress(ctx context.Context, customerID, defaultAddress string) (StorefrontCustomer, error) {
	if err := p.check(ctx, "update_customer_address"); err != nil {
		return StorefrontCustomer{}, err
	}
	sp, err := p.storefront()
	if err != nil {
		return StorefrontCustomer{}, err
	}
	return sp.UpdateCustomerAddress(ctx, customerID, defaultAddress)
}
