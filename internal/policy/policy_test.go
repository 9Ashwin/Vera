package policy

import "testing"

func TestBuiltInPacksValidateCleanly(t *testing.T) {
	packs := BuiltInPacks()
	if len(packs) < 2 {
		t.Fatalf("expected at least 2 built-in packs, got %d", len(packs))
	}
	for _, p := range packs {
		if err := p.Validate(); err != nil {
			t.Fatalf("pack %q failed validation: %v", p.ID, err)
		}
	}
}

func TestInvalidPackFailsClosed(t *testing.T) {
	bad := PolicyPack{
		APIVersion: "policy.vera.dev/v99",
		Kind:       Kind,
		ID:         "bad",
		Tools:      []ToolPolicy{{ToolName: "x"}},
	}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected Validate to reject unsupported api_version")
	}

	unknownToolTrace := Evaluate(EcommerceTransactionalPack(), "delete_everything", EvalInput{Locale: "en"})
	if unknownToolTrace.Decision != DecisionDeny {
		t.Fatalf("expected fail-closed DENY for unknown tool, got %s", unknownToolTrace.Decision)
	}
}

func TestEcommerceAndSaaSPolicyEvaluations(t *testing.T) {
	ecom := EcommerceTransactionalPack()

	// 1. Cross-buyer IDOR blocked
	idor := Evaluate(ecom, "create_refund", EvalInput{
		Locale:    "en",
		Principal: map[string]any{"external_id": "buyer-bob"},
		Resource:  map[string]any{"order_id": "ORD-10086", "buyer_id": "buyer-alice", "status": "delivered", "hours_since_delivery": 24},
		Workspace: map[string]any{"refund_auto_limit_cny": 500},
		Computed:  map[string]any{"refund_amount_cny": 199.0},
	})
	if idor.Decision != DecisionDeny || idor.MatchedRuleID != "order.ownership" {
		t.Fatalf("expected IDOR deny, got %+v", idor)
	}

	// 2. High-value refund > 500 routes to operator approval in clean English
	over := Evaluate(ecom, "create_refund", EvalInput{
		Locale:    "en",
		Principal: map[string]any{"external_id": "buyer-global-alice"},
		Resource: map[string]any{
			"order_id":             "GLB-10087",
			"buyer_id":             "buyer-global-alice",
			"item_name":            "Flagship Watch",
			"status":               "delivered",
			"fulfillment_state":    "shipped",
			"hours_since_delivery": 48,
		},
		Args:      map[string]any{"reason": "size issue"},
		Workspace: map[string]any{"refund_auto_limit_cny": 500},
		Computed:  map[string]any{"refund_amount_cny": 1299.0},
	})
	if over.Decision != DecisionApproveOperator || over.ApprovalKind != "approval" || over.MatchedRuleID != "refund.over_limit_approval" {
		t.Fatalf("expected APPROVE_OPERATOR, got %+v", over)
	}

	// 3. SaaS annual downgrade seat guard & approval tier
	saas := SaaSSubscriptionBillingPack()
	blocked := Evaluate(saas, "downgrade_subscription", EvalInput{
		Locale:    "en",
		Principal: map[string]any{"external_id": "org-acme"},
		Resource:  map[string]any{"subscription_id": "sub_123", "owner_id": "org-acme", "dispute_frozen": false, "assigned_seats": 12, "billing_cycle": "annual"},
		Args:      map[string]any{"target_seats": 5},
	})
	if blocked.Decision != DecisionDeny || blocked.MatchedRuleID != "sub.active_seats_fit" {
		t.Fatalf("expected seat guard deny, got %+v", blocked)
	}
	allowedApproval := Evaluate(saas, "downgrade_subscription", EvalInput{
		Locale:    "en",
		Principal: map[string]any{"external_id": "org-acme"},
		Resource:  map[string]any{"subscription_id": "sub_123", "owner_id": "org-acme", "dispute_frozen": false, "assigned_seats": 5, "billing_cycle": "annual"},
		Args:      map[string]any{"target_seats": 5},
	})
	if allowedApproval.Decision != DecisionApproveOperator || allowedApproval.MatchedRuleID != "sub.annual_contract_review" {
		t.Fatalf("expected annual approval tier, got %+v", allowedApproval)
	}
}
