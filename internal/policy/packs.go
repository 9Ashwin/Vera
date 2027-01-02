package policy

// BuiltInPacks returns every validated built-in transactional policy pack.
func BuiltInPacks() []PolicyPack {
	return []PolicyPack{
		EcommerceTransactionalPack(),
		SaaSSubscriptionBillingPack(),
	}
}

// LookupPack finds a built-in PolicyPack by its canonical ID.
func LookupPack(id string) (PolicyPack, bool) {
	for _, p := range BuiltInPacks() {
		if p.ID == id {
			return p, true
		}
	}
	return PolicyPack{}, false
}

func afterSalesToolPolicy(toolName string, allowPartialShipped bool) ToolPolicy {
	statusCheck := Expr{Op: "eq", Field: "resource.status", Value: "delivered"}
	if allowPartialShipped {
		statusCheck = Expr{
			Op: "or",
			Children: []Expr{
				statusCheck,
				{
					Op: "and",
					Children: []Expr{
						{Op: "eq", Field: "resource.fulfillment_state", Value: "partial_shipped"},
						{Op: "truthy", Field: "resource.has_delivered_parcel"},
					},
				},
			},
		}
	}
	return ToolPolicy{
		ToolName:            toolName,
		ResourceType:        "order",
		IdempotencyTemplate: "{{principal.workspace_id}}:{{tool}}:{{resource.order_id}}",
		OwnershipRule: &GuardRule{
			ID:       "order.ownership",
			Name:     "Verified Buyer Ownership",
			When:     Expr{Op: "eq", Field: "resource.buyer_id", ValueField: "principal.external_id"},
			ReasonEN: "Order {{resource.order_id}} does not belong to the verified buyer session.",
			ReasonZH: "订单 {{resource.order_id}} 不属于当前已核验买家。",
		},
		Preconditions: []GuardRule{
			{
				ID:       "order.fulfillment_verified",
				Name:     "Check-First Fulfillment Gate",
				When:     Expr{Op: "not_in", Field: "resource.fulfillment_state", Value: []string{"fulfillment_uncertain", "fulfillment_pending"}},
				ReasonEN: "order {{resource.order_id}} has payment confirmed but fulfillment_state={{resource.fulfillment_state}} (warehouse receipt timed out); inspect order/shipping first, instruct the customer NOT to pay again, and offer escalate_to_human instead of self-service " + toolName,
				ReasonZH: "订单 {{resource.order_id}} 已扣款但履约状态为 {{resource.fulfillment_state}}（仓库回执确认超时），请勿重复付款或重新下单，请先核实物流或转接人工专员处理。",
			},
			{
				ID:       "order.no_duplicate_after_sales",
				Name:     "Prevent Duplicate After-Sales",
				When:     Expr{Op: "not_in", Field: "resource.status", Value: []string{"refunded", "return_requested"}},
				ReasonEN: "order {{resource.order_id}} already has active/completed after-sales status ({{resource.status}}, refund_id={{resource.refund_id}}); duplicate " + toolName + " denied",
				ReasonZH: "订单 {{resource.order_id}} 已存在进行中或已完成的售后记录（状态：{{resource.status}}，单号：{{resource.refund_id}}），禁止重复发起。",
			},
			{
				ID:       "order.delivered_prerequisite",
				Name:     "Delivered Prerequisite",
				When:     statusCheck,
				ReasonEN: "order {{resource.order_id}} status is {{resource.status}} (not delivered); self-service " + toolName + " only applies to delivered orders—check logistics or offer escalate_to_human instead",
				ReasonZH: "订单 {{resource.order_id}} 当前状态为 {{resource.status}}（尚未签收），自助售后仅适用于已签收订单，建议查询物流或转接人工。",
			},
			{
				ID:       "order.return_window_7d",
				Name:     "7-Day Return Window (168h)",
				When:     Expr{Op: "lte", Field: "resource.hours_since_delivery", Value: 168},
				ReasonEN: "order {{resource.order_id}} has exceeded the 7-day no-reason return window (delivered_at={{resource.delivered_date}}); explain official policy and offer escalate_to_human only if reporting a quality defect or requesting manual review",
				ReasonZH: "订单 {{resource.order_id}} 已超过 7 天无理由退货期限（签收日期：{{resource.delivered_date}}）；请说明官方政策，质量问题可转人工专员复核。",
			},
		},
		Tiers: []TierRule{
			{
				ID:           "refund.over_limit_approval",
				Name:         "Over-Limit Operator Approval",
				When:         Expr{Op: "gt", Field: "computed.refund_amount_cny", ValueField: "workspace.refund_auto_limit_cny"},
				Decision:     DecisionApproveOperator,
				ApprovalKind: "approval",
				SummaryEN:    "Operator approval required (> ¥{{workspace.refund_auto_limit_cny}}): Order {{resource.order_id}} ({{resource.item_name}}, paid ¥{{computed.refund_amount_cny}}, reason: {{args.reason}})",
				SummaryZH:    "超限额人工审批（>¥{{workspace.refund_auto_limit_cny}}）：订单 {{resource.order_id}}（{{resource.item_name}}，实付计 ¥{{computed.refund_amount_cny}}，原因：{{args.reason}}）",
			},
		},
		DefaultDecision:  DecisionConfirmVisitor,
		DefaultSummaryEN: "Confirm refund/return: Order {{resource.order_id}} ({{resource.item_name}}, paid ¥{{computed.refund_amount_cny}}, reason: {{args.reason}})",
		DefaultSummaryZH: "申请退款/退货：订单 {{resource.order_id}}（{{resource.item_name}}，实付计 ¥{{computed.refund_amount_cny}}，原因：{{args.reason}}）",
	}
}

func invoiceToolPolicy(toolName string) ToolPolicy {
	preconditions := []GuardRule{
		{
			ID:       "invoice.fulfillment_verified",
			Name:     "Check-First Fulfillment Gate",
			When:     Expr{Op: "not_in", Field: "resource.fulfillment_state", Value: []string{"fulfillment_uncertain", "fulfillment_pending"}},
			ReasonEN: "order {{resource.order_id}} fulfillment state is {{resource.fulfillment_state}} (payment confirmed, warehouse receipt timed out); verify status first or escalate_to_human instead of invoicing",
			ReasonZH: "订单 {{resource.order_id}} 履约状态为 {{resource.fulfillment_state}}（仓库回执确认超时），请先核实状态或转接人工后再开票。",
		},
		{
			ID:       "invoice.not_refunded",
			Name:     "Disallow Refunded Order Invoicing",
			When:     Expr{Op: "neq", Field: "resource.status", Value: "refunded"},
			ReasonEN: "order {{resource.order_id}} is already refunded and cannot be invoiced",
			ReasonZH: "订单 {{resource.order_id}} 已退款，无法开具或重开发票。",
		},
		{
			ID:       "invoice.delivered_prerequisite",
			Name:     "At Least One Delivered Parcel",
			When:     Expr{Op: "truthy", Field: "resource.has_delivered_parcel"},
			ReasonEN: "order {{resource.order_id}} status is {{resource.status}} (not yet delivered); self-service invoicing requires at least one delivered parcel",
			ReasonZH: "订单 {{resource.order_id}} 尚未签收（至少需有一个已签收包裹）方可自助开票。",
		},
		{
			ID:   "invoice.corporate_tax_id",
			Name: "Corporate Tax ID Required",
			When: Expr{
				Op: "or",
				Children: []Expr{
					{Op: "not", Children: []Expr{{Op: "contains", Field: "computed.invoice_type", Value: "corporate"}}},
					{Op: "truthy", Field: "args.tax_id"},
				},
			},
			ReasonEN: "corporate invoice requires tax_id; check query_invoice saved profiles or load_memory, or ask the buyer to provide it",
			ReasonZH: "企业发票需要填写纳税人识别号（tax_id）；请先查询常用开票抬头或向买家确认。",
		},
	}
	if toolName == "request_invoice" {
		preconditions = append(preconditions, GuardRule{
			ID:       "invoice.no_active_invoice",
			Name:     "Prevent Duplicate Active Invoice",
			When:     Expr{Op: "falsy", Field: "resource.has_active_invoice"},
			ReasonEN: "order {{resource.order_id}} already has active invoice {{resource.active_invoice_id}} (title={{resource.active_invoice_title}}); call red_flush_invoice to modify and reissue instead",
			ReasonZH: "订单 {{resource.order_id}} 已有有效发票 {{resource.active_invoice_id}}，请调用 red_flush_invoice 办理红冲重开。",
		})
	} else {
		preconditions = append(preconditions, GuardRule{
			ID:       "invoice.active_invoice_required",
			Name:     "Active Invoice Required For Red-Flush",
			When:     Expr{Op: "truthy", Field: "resource.has_active_invoice"},
			ReasonEN: "order {{resource.order_id}} has no active issued invoice to red-flush; call request_invoice instead",
			ReasonZH: "订单 {{resource.order_id}} 当前没有可红冲的有效发票，请改为调用 request_invoice。",
		})
	}

	actionZH := "确认开具电子发票"
	actionEN := "Confirm electronic invoice"
	if toolName == "red_flush_invoice" {
		actionZH = "确认红冲并重开电子发票"
		actionEN = "Confirm invoice void (red-flush) and reissue"
	}

	return ToolPolicy{
		ToolName:            toolName,
		ResourceType:        "invoice",
		IdempotencyTemplate: "{{principal.workspace_id}}:{{tool}}:{{resource.order_id}}",
		OwnershipRule: &GuardRule{
			ID:       "invoice.ownership",
			Name:     "Verified Buyer Ownership",
			When:     Expr{Op: "eq", Field: "resource.buyer_id", ValueField: "principal.external_id"},
			ReasonEN: "Order {{resource.order_id}} does not belong to the verified buyer session.",
			ReasonZH: "订单 {{resource.order_id}} 不属于当前已核验买家。",
		},
		Preconditions: preconditions,
		Tiers: []TierRule{
			{
				ID:           "invoice.vat_special_approval",
				Name:         "VAT Special Invoice Operator Review",
				When:         Expr{Op: "eq", Field: "computed.invoice_type", Value: "corporate_vat_special"},
				Decision:     DecisionApproveOperator,
				ApprovalKind: "approval",
				SummaryEN:    "VAT special invoice review: Order {{resource.order_id}} (title: {{computed.title}}{{computed.tax_id_suffix_en}}, amount ¥{{computed.invoice_amount_cny}})",
				SummaryZH:    "增值税专用发票开具审核：订单 {{resource.order_id}}（抬头：{{computed.title}}{{computed.tax_id_suffix_zh}}，金额 ¥{{computed.invoice_amount_cny}}）",
			},
			{
				ID:           "invoice.over_30d_approval",
				Name:         "Over 30-Day Invoice Review",
				When:         Expr{Op: "gt", Field: "resource.hours_since_delivery", Value: 720},
				Decision:     DecisionApproveOperator,
				ApprovalKind: "approval",
				SummaryEN:    "Over 30-day invoice review: Order {{resource.order_id}} (title: {{computed.title}}{{computed.tax_id_suffix_en}}, amount ¥{{computed.invoice_amount_cny}})",
				SummaryZH:    "超 30 天补开/换开发票人工审核：订单 {{resource.order_id}}（抬头：{{computed.title}}{{computed.tax_id_suffix_zh}}，金额 ¥{{computed.invoice_amount_cny}}）",
			},
		},
		DefaultDecision:  DecisionConfirmVisitor,
		DefaultSummaryEN: actionEN + ": Order {{resource.order_id}} (title: {{computed.title}}{{computed.tax_id_suffix_en}}{{computed.email_suffix_en}}, amount ¥{{computed.invoice_amount_cny}})",
		DefaultSummaryZH: actionZH + "：订单 {{resource.order_id}}（抬头：{{computed.title}}{{computed.tax_id_suffix_zh}}{{computed.email_suffix_zh}}，开票金额 ¥{{computed.invoice_amount_cny}}）",
	}
}

// EcommerceTransactionalPack defines the declarative policy contract for retail orders and invoicing.
func EcommerceTransactionalPack() PolicyPack {
	return PolicyPack{
		APIVersion:  APIVersion,
		Kind:        Kind,
		ID:          "ecommerce-transactional",
		Name:        "E-Commerce After-Sales & Invoicing",
		NameZH:      "电商售后与发票策略包",
		Industry:    "ecommerce",
		Description: "Enforces buyer ownership, check-first fulfillment timeout blocks, 7-day return windows, tiered refund approvals, and e-invoice / VAT special controls.",
		DescZH:      "强制校验买家订单归属、履约超时先核实拦截、7天退货窗、两级退款限额与电子/专票合规审批。",
		Tools: []ToolPolicy{
			afterSalesToolPolicy("create_refund", true),
			afterSalesToolPolicy("create_return", false),
			invoiceToolPolicy("request_invoice"),
			invoiceToolPolicy("red_flush_invoice"),
		},
	}
}

// SaaSSubscriptionBillingPack demonstrates the exact same policy runtime governing SaaS subscriptions.
func SaaSSubscriptionBillingPack() PolicyPack {
	return PolicyPack{
		APIVersion:  APIVersion,
		Kind:        Kind,
		ID:          "saas-subscription-billing",
		Name:        "SaaS Subscription & Billing",
		NameZH:      "SaaS 订阅与账单策略包",
		Industry:    "saas_billing",
		Description: "Reference multi-industry policy pack governing seat downgrades, chargeback freezes, annual contract locks, and prorated billing credit approvals.",
		DescZH:      "跨行业参考策略包：管控席位降配、拒付冻结拦截、年付合同锁定期与按比例退费审批门槛。",
		Tools: []ToolPolicy{
			{
				ToolName:            "downgrade_subscription",
				ResourceType:        "subscription",
				IdempotencyTemplate: "{{principal.workspace_id}}:downgrade:{{resource.subscription_id}}:{{args.target_seats}}",
				OwnershipRule: &GuardRule{
					ID:       "sub.tenant_ownership",
					Name:     "Verified Tenant Billing Owner",
					When:     Expr{Op: "eq", Field: "resource.owner_id", ValueField: "principal.external_id"},
					ReasonEN: "Subscription {{resource.subscription_id}} belongs to another tenant account.",
					ReasonZH: "订阅 {{resource.subscription_id}} 不属于当前认证企业账号。",
				},
				Preconditions: []GuardRule{
					{
						ID:       "sub.no_chargeback_freeze",
						Name:     "Block Under Active Chargeback Dispute",
						When:     Expr{Op: "falsy", Field: "resource.dispute_frozen"},
						ReasonEN: "Subscription {{resource.subscription_id}} is frozen under an active billing dispute; escalate to billing operations.",
						ReasonZH: "订阅 {{resource.subscription_id}} 存在未决拒付争议冻结，请转账单专员处理。",
					},
					{
						ID:       "sub.active_seats_fit",
						Name:     "Active Seats Must Fit Target Quota",
						When:     Expr{Op: "lte", Field: "resource.assigned_seats", ValueField: "args.target_seats"},
						ReasonEN: "Cannot downgrade to {{args.target_seats}} seats while {{resource.assigned_seats}} seats remain assigned; unassign members first.",
						ReasonZH: "当前已分配 {{resource.assigned_seats}} 个席位，高于目标 {{args.target_seats}}，请先释放多余席位。",
					},
				},
				Tiers: []TierRule{
					{
						ID:           "sub.annual_contract_review",
						Name:         "Annual Contract Downgrade Approval",
						When:         Expr{Op: "eq", Field: "resource.billing_cycle", Value: "annual"},
						Decision:     DecisionApproveOperator,
						ApprovalKind: "approval",
						SummaryEN:    "Billing approval required: annual subscription {{resource.subscription_id}} downgrade to {{args.target_seats}} seats",
						SummaryZH:    "年付合同变更人工审批：订阅 {{resource.subscription_id}} 降配至 {{args.target_seats}} 席位",
					},
				},
				DefaultDecision:  DecisionConfirmVisitor,
				DefaultSummaryEN: "Confirm downgrade: subscription {{resource.subscription_id}} to {{args.target_seats}} seats",
				DefaultSummaryZH: "确认降配：订阅 {{resource.subscription_id}} 至 {{args.target_seats}} 席位",
			},
			{
				ToolName:            "issue_prorated_credit",
				ResourceType:        "invoice",
				IdempotencyTemplate: "{{principal.workspace_id}}:credit:{{resource.invoice_id}}",
				OwnershipRule: &GuardRule{
					ID:       "credit.tenant_ownership",
					Name:     "Verified Tenant Billing Owner",
					When:     Expr{Op: "eq", Field: "resource.owner_id", ValueField: "principal.external_id"},
					ReasonEN: "Invoice {{resource.invoice_id}} does not belong to the verified tenant.",
					ReasonZH: "账单 {{resource.invoice_id}} 不属于当前认证企业账号。",
				},
				Preconditions: []GuardRule{
					{
						ID:       "credit.within_60d",
						Name:     "60-Day Billing Credit Window",
						When:     Expr{Op: "lte", Field: "resource.days_since_invoice", Value: 60},
						ReasonEN: "Invoice {{resource.invoice_id}} is older than 60 days ({{resource.days_since_invoice}}d); escalate to finance.",
						ReasonZH: "账单 {{resource.invoice_id}} 已超过 60 天调账周期（{{resource.days_since_invoice}} 天），请转财务人工审核。",
					},
				},
				Tiers: []TierRule{
					{
						ID:           "credit.over_100_approval",
						Name:         "Finance Approval Over $100",
						When:         Expr{Op: "gt", Field: "computed.credit_amount_usd", ValueField: "workspace.credit_auto_limit_usd"},
						Decision:     DecisionApproveOperator,
						ApprovalKind: "approval",
						SummaryEN:    "Finance approval required (> ${{workspace.credit_auto_limit_usd}}): credit ${{computed.credit_amount_usd}} on invoice {{resource.invoice_id}}",
						SummaryZH:    "超限额财务审批（>${{workspace.credit_auto_limit_usd}}）：账单 {{resource.invoice_id}} 抵扣金额 ${{computed.credit_amount_usd}}",
					},
				},
				DefaultDecision:  DecisionConfirmVisitor,
				DefaultSummaryEN: "Confirm prorated credit: ${{computed.credit_amount_usd}} on invoice {{resource.invoice_id}}",
				DefaultSummaryZH: "确认按比例账单抵扣：账单 {{resource.invoice_id}} 金额 ${{computed.credit_amount_usd}}",
			},
		},
	}
}
