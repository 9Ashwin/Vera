package ecommerce

import (
	"context"
	"errors"
	"testing"

	"github.com/9Ashwin/vera/internal/fault"
)

func TestFaultProviderInjectsConfiguredCommerceFault(t *testing.T) {
	reg := fault.NewRegistry("test", []string{"test"})
	enabled := true
	target := "query_shipping"
	if _, err := reg.UpdateRule(fault.FaultCommerceTimeout, fault.UpdateRuleRequest{Enabled: &enabled, Target: &target}); err != nil {
		t.Fatalf("UpdateRule: %v", err)
	}
	prov := NewFaultProvider(NewService(), reg)

	if _, err := prov.QueryOrder(context.Background(), "buyer-fault", "ORD-MISSING"); errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("query_order must not be faulted when target is query_shipping: %v", err)
	}
	_, err := prov.QueryShipping(context.Background(), "buyer-fault", "ORD-MISSING")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected injected timeout for query_shipping, got %v", err)
	}
	execs := reg.ListExecutions(fault.FaultCommerceTimeout, 10)
	if len(execs) != 1 || execs[0].Target != "query_shipping" {
		t.Fatalf("expected one recorded execution, got %+v", execs)
	}
}

func TestFaultProviderProductionGateForbidsRuleUpdates(t *testing.T) {
	reg := fault.NewRegistry("production", []string{"test"})
	enabled := true
	if _, err := reg.UpdateRule(fault.FaultCommerceTimeout, fault.UpdateRuleRequest{Enabled: &enabled}); !errors.Is(err, fault.ErrEnvironmentForbidden) {
		t.Fatalf("expected environment forbidden in production, got %v", err)
	}
	prov := NewFaultProvider(NewService(), reg)
	catalog, err := prov.ListCatalog(context.Background())
	if err != nil {
		t.Fatalf("catalog should remain available in production: %v", err)
	}
	if len(catalog) == 0 {
		t.Fatal("expected seeded catalog items")
	}
}

func TestFaultProviderBypassKeepsStorefrontCatalogAvailable(t *testing.T) {
	reg := fault.NewRegistry("test", []string{"test"})
	enabled := true
	if _, err := reg.UpdateRule(fault.FaultCommerceTimeout, fault.UpdateRuleRequest{Enabled: &enabled}); err != nil {
		t.Fatalf("UpdateRule: %v", err)
	}
	prov := NewFaultProvider(NewService(), reg)

	if _, err := prov.ListCatalog(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected agent catalog path to be faulted, got %v", err)
	}
	items, err := prov.ListCatalog(WithoutFaultInjection(context.Background()))
	if err != nil {
		t.Fatalf("bypassed storefront catalog should succeed: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("expected seeded catalog items on bypassed path")
	}
}

func TestFaultProviderCoversStorefrontCheckoutAndOrderTransitions(t *testing.T) {
	reg := fault.NewRegistry("test", []string{"test"})
	enabled := true
	if _, err := reg.UpdateRule(fault.FaultCommerceTimeout, fault.UpdateRuleRequest{Enabled: &enabled}); err != nil {
		t.Fatalf("UpdateRule: %v", err)
	}
	prov := NewFaultProvider(NewService(), reg)

	if _, err := prov.CheckoutOrder(context.Background(), CheckoutInput{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected checkout_order fault, got %v", err)
	}
	if _, err := prov.AdvanceOrder(context.Background(), "buyer-alice", "ORD-10086", "shipped"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected advance_order fault, got %v", err)
	}
	if _, err := prov.LoginCustomer(context.Background(), LoginCustomerInput{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected login_customer fault, got %v", err)
	}
}
