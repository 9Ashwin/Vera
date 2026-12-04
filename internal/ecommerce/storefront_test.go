package ecommerce

import (
	"errors"
	"testing"
)

func TestServiceStorefrontFlow(t *testing.T) {
	svc := NewService()
	ctx := t.Context()

	items, err := svc.ListCatalog(ctx)
	if err != nil {
		t.Fatalf("ListCatalog: %v", err)
	}
	if len(items) < 5 {
		t.Fatalf("expected >=5 catalog items, got %d", len(items))
	}

	cust, err := svc.RegisterCustomer(ctx, RegisterCustomerInput{
		Handle:         "MervynTest",
		DisplayName:    "测试同学",
		Password:       "pass1234",
		DefaultAddress: "上海市徐汇区漕河泾开发区 1 号",
	})
	if err != nil {
		t.Fatalf("RegisterCustomer: %v", err)
	}
	if cust.CustomerID != "user-mervyntest" {
		t.Fatalf("unexpected customer_id %q", cust.CustomerID)
	}

	if _, dupErr := svc.RegisterCustomer(ctx, RegisterCustomerInput{
		Handle:   "mervyntest",
		Password: "otherpassword",
	}); !errors.Is(dupErr, ErrCustomerExists) {
		t.Fatalf("expected ErrCustomerExists, got %v", dupErr)
	}

	if _, badErr := svc.LoginCustomer(ctx, LoginCustomerInput{
		Handle:   "mervyntest",
		Password: "wrong",
	}); !errors.Is(badErr, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", badErr)
	}

	logged, err := svc.LoginCustomer(ctx, LoginCustomerInput{
		Handle:   "MervynTest",
		Password: "pass1234",
	})
	if err != nil || logged.CustomerID != cust.CustomerID {
		t.Fatalf("LoginCustomer failed: %+v err=%v", logged, err)
	}

	updatedCust, err := svc.UpdateCustomerAddress(ctx, cust.CustomerID, "上海市静安区南京西路 1266 号")
	if err != nil || updatedCust.DefaultAddress != "上海市静安区南京西路 1266 号" {
		t.Fatalf("UpdateCustomerAddress failed: %+v err=%v", updatedCust, err)
	}
	cust = updatedCust

	if _, oosErr := svc.CheckoutOrder(ctx, CheckoutInput{
		BuyerExternalID: cust.CustomerID,
		SKU:             "SKU-AROMA-BOX6",
		Quantity:        10,
		ShippingAddress: "上海市浦东新区",
	}); !errors.Is(oosErr, ErrOutOfStock) {
		t.Fatalf("expected ErrOutOfStock, got %v", oosErr)
	}

	ord, err := svc.CheckoutOrder(ctx, CheckoutInput{
		BuyerExternalID: cust.CustomerID,
		SKU:             "SKU-ANC-PRO",
		Quantity:        2,
		ShippingAddress: cust.DefaultAddress,
		RecipientName:   cust.DisplayName,
	})
	if err != nil {
		t.Fatalf("CheckoutOrder: %v", err)
	}
	if ord.Status != "pending_shipment" || ord.AmountCNY != 398.0 {
		t.Fatalf("unexpected order after checkout: %+v", ord)
	}

	// Cross-buyer isolation check
	if _, forbErr := svc.AdvanceOrder(ctx, "user-someoneelse", ord.OrderID, ""); !errors.Is(forbErr, ErrOrderForbidden) {
		t.Fatalf("expected ErrOrderForbidden, got %v", forbErr)
	}

	ord, err = svc.AdvanceOrder(ctx, cust.CustomerID, ord.OrderID, "")
	if err != nil || ord.Status != "in_transit" {
		t.Fatalf("expected in_transit, got %+v err=%v", ord, err)
	}

	ord, err = svc.AdvanceOrder(ctx, cust.CustomerID, ord.OrderID, "")
	if err != nil || ord.Status != "delivered" {
		t.Fatalf("expected delivered, got %+v err=%v", ord, err)
	}

	if _, invErr := svc.AdvanceOrder(ctx, cust.CustomerID, ord.OrderID, ""); !errors.Is(invErr, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition after delivered, got %v", invErr)
	}

	rf, err := svc.CreateRefund(ctx, cust.CustomerID, ord.OrderID, "音质不符合预期", "idem-mem-1")
	if err != nil || rf.Status != "refunded" {
		t.Fatalf("CreateRefund after delivered failed: %+v err=%v", rf, err)
	}
}
