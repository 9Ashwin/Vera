package knowledge

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type seedPolicy struct {
	slug            string
	title           string
	category        string
	docKind         string
	entityAliases   []string
	applicableScope string
	linkedTools     []string
	ownerName       string
	content         string
}

var defaultPolicies = []seedPolicy{
	{
		slug:            "7-day-return-policy",
		title:           "七天无理由退换货政策",
		category:        "退换货政策",
		docKind:         DocKindRule,
		entityAliases:   []string{"七天无理由", "7天退货", "退款限额", "退货退款"},
		applicableScope: "商城全部实物商品订单（定制与一次性密封礼盒除外）",
		linkedTools:     []string{"query_order", "create_refund", "create_return"},
		ownerName:       "售后服务组",
		content: `## 适用范围
自签收次日起 7 天内，商品完好、不影响二次销售（未拆封防伪标签、配件齐全），支持七天无理由退换货。

## 退款限额与审批规则
- 退款金额 <= 500 元：访客在对话中点击「确认申请」卡片后，系统自动发起原路退款，1-3 个工作日到账。
- 退款金额 > 500 元：需提交人工坐席审批，审核通过后原路退回。
- 超过签收 7 天无理由期限的订单不支持自助无理由退货；如属商品质量问题，请联系人工坐席核实凭证后处理。`,
	},
	{
		slug:            "shipping-insurance-policy",
		title:           "运费险与退货运费规则",
		category:        "物流与运费",
		docKind:         DocKindRule,
		entityAliases:   []string{"运费险", "退货运费", "运费赔付"},
		applicableScope: "商城全部实物商品订单退换货运费承担与运费险赔付",
		linkedTools:     []string{"query_order", "create_return"},
		ownerName:       "物流与售后组",
		content: `## 运费承担规则
- 因商品质量问题、发错货或运输破损导致的退换货，往返运费全部由商家承担。
- 因个人喜好等非质量原因申请七天无理由退货：订单赠送运费险的，退货签收后保险公司自动赔付首重运费（最高 12 元）；未购运费险的由买家自行承担退回运费。

## 退货寄回地址
退货申请审核通过后，系统会自动推送标准售后仓寄回地址，请勿使用到付件。`,
	},
	{
		slug:            "damaged-item-claim-policy",
		title:           "商品破损与少件理赔规则",
		category:        "理赔与补发",
		docKind:         DocKindRule,
		entityAliases:   []string{"破损", "少件", "漏发", "赔偿", "开箱视频"},
		applicableScope: "签收后 48 小时内物流破损或少件争议",
		linkedTools:     []string{"query_order", "query_shipping", "escalate_to_human"},
		ownerName:       "风控与理赔组",
		content: `## 破损与少件处理流程
签收后 48 小时内如发现商品破损、漏发或少件，请保留外包装面单与商品破损照片。

## 理赔标准
- 破损商品优先安排免费补发或全额退款；
- 客服严禁在未核实凭证前口头承诺额外现金赔付或高额补偿券，特殊理赔必须转人工坐席定损处理。`,
	},
	{
		slug:            "invoice-policy",
		title:           "电子发票与增值税专用发票开具规则",
		category:        "发票与票据",
		docKind:         DocKindRule,
		entityAliases:   []string{"电子发票", "专票", "红冲", "重开发票", "抬头", "税号"},
		applicableScope: "签收后 30 天内电子普通发票开具、红冲重开及企业专票审批",
		linkedTools:     []string{"query_order", "query_invoice", "request_invoice", "red_flush_invoice", "load_memory"},
		ownerName:       "税务与财务支持组",
		content: `## 电子普通发票与红冲重开
- 订单部分或全部签收后 **30 天内**，可先调用 query_invoice 与 load_memory 核对已有发票及常用抬头/税号，预填确认后通过 request_invoice 自助申请电子普通发票。
- 如已开具电子发票需要修改抬头或税号，严禁重复新开，必须通过 red_flush_invoice 对原发票进行**红冲作废并重开**。

## 增值税专用发票与超期规则
- 如需开具增值税专用发票，需提供企业名称、纳税人识别号、开户行及账号、注册地址及电话，并转人工审批（Approval）或财务复核。
- 超过签收 30 天的补开或换开发票需求，需提交人工审批核实处理。`,
	},
	{
		slug:            "composite-refund-fulfillment-guardrail-policy",
		title:           "组合支付拆单退款、禁心算及履约超时先查态规则",
		category:        "退换货政策",
		docKind:         DocKindRule,
		entityAliases:   []string{"组合支付", "储值余额", "满减券", "拆单", "部分退款", "履约超时", "未到账"},
		applicableScope: "含券/储值余额的复合支付退款重算、多包裹拆单订单及支付后履约回执超时订单",
		linkedTools:     []string{"query_order", "query_shipping", "create_refund", "escalate_to_human"},
		ownerName:       "交易清结算与风控组",
		content: `## 严禁 AI 心算金额（<mandatory_rule>）
- 遇到包含**优惠券抵扣、会员储值余额与现金实付**的组合支付订单，或**多包裹拆单部分退款**时，**严禁 AI 自行心算或凭原价估算可退现金金额**；必须以 query_order 与 create_refund 返回的服务端分账明细为准。
- 向访客明确说明不同资金渠道的到账语义：**第三方实付现金原路退回（1–3 个工作日）、储值余额即时退回账户、优惠券按整单门槛退回或解锁**，绝不承诺将优惠券/余额抵扣部分退还为现金。

## 拆仓多包裹与履约状态不明先查态纪律
- 一单拆多个包裹时，必须调用 query_shipping 按包裹分别告知各自承运商、运单号及当前签收/滞留状态，禁止笼统归并。
- 若订单处于 **已付款但出库履约确认超时（fulfillment_uncertain）**，**严格遵循先查态、禁盲目重试原则**：先通过 query_order / query_shipping 核实当前回执状态，**严禁诱导买家重复下单或重复付款，严禁直接发起自助退款或重放写动作**，应携带核实后的状态事实转接人工专员（escalate_to_human）核对库存与落单。`,
	},
	{
		slug:     "sealed-giftbox-policy",
		title:    "拆封商品、定制与限量礼盒售后规则",
		category: "退换货政策",
		content: `## 拆封与限量商品退换边界
- 定制类、一次性密封包装及限量随机礼盒类商品，在拆封塑封/撕毁防伪封条后，因影响二次销售，**不支持七天无理由退换货**。
- 未发货前如在云仓暂存中需要取消或调整组合发货，请直接在「我的云仓」页面操作。

## 瑕疵、缺件与破损理赔
- 签收后 48 小时内如发现商品存在严重破损、少件、漏发或明显外观结构瑕疵，请提供**完整一镜到底开箱视频**（需清晰拍到快递面单号与拆箱全过程）及细节照片。
- 轻微色差或包装外盒微瑕不属于质量退换范畴；核实属实的质量或缺件问题优先安排免费补发或换新，断货限量款由人工坐席协商补偿方案。`,
	},
	{
		slug:     "preorder-deposit-policy",
		title:    "预售商品定金、尾款与延期发货规则",
		category: "通用政策",
		content: `## 定金与尾款规则
- 预售商品下单支付定金即锁单排产，因个人原因主动取消订单的，定金不支持无故退还。
- 尾款开启支付后，系统会通过站内信与短信提醒；请在规定尾款窗口期（通常 72 小时）内完成支付，逾期未付系统自动关闭订单。

## 延期发货与赔付
- 预售预计发货时间以商品详情页公告为准；若因品牌方或供应链排产原因导致延期发货，平台将提前发布延期公告。
- 超过承诺最晚发货时间 30 天仍未发货的，买家可申请退还全额定金/货款，如需额外补偿方案需转人工坐席按活动公告核实处理。`,
	},
	{
		slug:     "wallet-recharge-payment-policy",
		title:    "会员储值、抵扣与多类订单支付说明",
		category: "通用政策",
		content: `## 订单类型区分
平台严格区分三类订单，请按对应入口查询与对账：
1. **储值充值订单**：用于账户储值余额充值，充值成功后即时到账，不支持原路提现或跨账号转移；如遇支付扣款但余额未到账，请提供微信/支付宝商户单号转人工核查补单。
2. **商城现货订单**：普通现货/预售实物商品订单，支持常规退换货与电子发票。
3. **营销活动订单**：限时秒杀、积分兑换及限量礼盒等活动订单，结算页会清晰展示余额/优惠券抵扣后的实付现金金额。

## 零元实付与组合支付
- 使用余额或抵扣券全额抵扣后，实付金额为 ¥0 时系统自动完成确认，无需额外唤起微信/支付宝支付弹窗。
- 组合支付订单如发生合规退款，现金部分原路退回支付渠道，余额/优惠券部分按原有效期退回账户。`,
	},
	{
		slug:     "warehouse-combine-shipping-policy",
		title:    "云仓暂存、合箱发货与包邮门槛规则",
		category: "物流与运费",
		content: `## 云仓免费寄存与合箱发货
- 商城直购选择暂存的商品默认享受 **30 天免费寄存**，买家可在「我的云仓」中勾选多件商品一键申请合箱发货。
- 单次合箱发货 **满 3 件或实付满 99 元包邮**（港澳台及偏远地区除外）；未达包邮门槛的需支付基础运费 8 元。

## 发货时效与修改地址
- 提交发货申请后一般 48 小时内打单出库；**订单状态为「待打包」前**可自助修改一次收货地址，已揽收发出后无法拦截改址，如需顺丰转寄请联系人工坐席协助并确认转寄运费。`,
	},
	{
		slug:     "price-protection-policy",
		title:    "商城保价与价保补差规则",
		category: "理赔与补发",
		content: `## 保价适用条件
- 商城直购标品在签收后 **7 天内**，若同店铺同规格商品官方页面价直接下调，可申请价保补差，差额原路退回或以无门槛现金券形式发放。
- 限时秒杀、拼团、百亿补贴、跨店满减券、会员专属折扣及限量礼盒活动商品**不参与价保**。

## 申请方式
- 请提供订单号及降价页面完整截图（需包含商品规格与时间），差额在 50 元以内审核后 24 小时内到账，超过 50 元由人工坐席复核发放。`,
	},
	{
		slug:            "account-channel-access-policy",
		title:           "多端账号互通（App / 小程序）与未成年人保护规则",
		category:        "通用政策",
		docKind:         DocKindRule,
		entityAliases:   []string{"未成年人", "误消费", "多端互通", "App与小程序"},
		applicableScope: "全渠道账号互通及未成年人大额消费合规红线",
		linkedTools:     []string{"escalate_to_human"},
		ownerName:       "合规与风控组",
		content: `## App 与小程序账号互通
- 使用**同一绑定手机号**登录 App 与微信小程序，云仓寄存商品、订单记录、储值余额及优惠券实时互通同步。
- 部分限时专享活动按渠道配置开放，如在某一端未看到对应专场，请核对当前登录端是否为活动指定端（App 端或小程序端）。

## 未成年人消费保护
- 严禁未满 18 周岁未成年人在未经监护人同意的情况下进行大额消费。
- 如监护人核实系未成年人误操作消费，请保留监护关系证明、实名证件与支付凭证，直接联系人工坐席进入**未成年人专属申诉通道**核实处理。`,
	},
}

// SeedDefaultPolicies idempotently seeds default after-sales policies for workspaceID,
// skipping any slug that already exists so real embeddings and operator edits are preserved.
func (s *Service) SeedDefaultPolicies(ctx context.Context, workspaceID uuid.UUID) error {
	existing := s.existingDocSlugs(ctx, workspaceID)
	for _, p := range defaultPolicies {
		if existing[p.slug] {
			continue
		}
		if _, err := s.upsertDocInternal(ctx, workspaceID, "seed", "system", UpsertDocumentInput{
			Title:           p.title,
			Slug:            p.slug,
			Content:         p.content,
			Category:        p.category,
			FileType:        "markdown",
			DocKind:         p.docKind,
			EntityAliases:   p.entityAliases,
			ApplicableScope: p.applicableScope,
			LinkedTools:     p.linkedTools,
			OwnerName:       p.ownerName,
		}); err != nil {
			return fmt.Errorf("seed policy %s: %w", p.slug, err)
		}
	}
	return nil
}

// SeedEnglishGlobalPolicies idempotently seeds English after-sales policies for the Global Flagship Store,
// skipping any slug that already exists so real embeddings and operator edits are preserved.
func (s *Service) SeedEnglishGlobalPolicies(ctx context.Context, workspaceID uuid.UUID) error {
	existing := s.existingDocSlugs(ctx, workspaceID)
	enPolicies := []struct {
		title, slug, category, docKind, scope, content string
		tools                                          []string
	}{
		{
			title:    "7-Day Return & Refund Policy",
			slug:     "en-return-refund-policy",
			category: "Returns & Refunds",
			docKind:  DocKindRule,
			scope:    "Global Flagship physical storefront orders",
			tools:    []string{"query_order", "create_refund", "create_return"},
			content: `# 7-Day Return & Refund Policy

1. **Eligibility**: Items may be returned within **7 calendar days** from the signed delivery timestamp if unused and in original packaging.
2. **Fast Autonomous Refunds (<= ¥500)**: Eligible orders at or below **¥500** can be self-confirmed directly by the customer in chat and refunded to the original payment method within 1–3 business days.
3. **High-Value Specialist Review (> ¥500)**: Orders above **¥500** (such as flagship watches) require human specialist approval before refund execution to safeguard transaction accuracy.
4. **Expired Window**: Requests submitted more than 7 days after delivery cannot be refunded automatically; a human specialist can review valid warranty or quality exceptions.`,
		},
		{
			title:    "Shipping Protection & Damaged Parcel Claims",
			slug:     "en-shipping-damage-policy",
			category: "Shipping & Claims",
			content: `# Shipping Protection & Damaged Parcel Claims

1. **Return Shipping Insurance**: Quality issues, wrong items, or transit damage qualify for full round-trip return shipping coverage. Non-quality 7-day returns receive automatic shipping-insurance reimbursement (up to ¥12) after warehouse scan-in.
2. **Damaged / Missing Items**: Please report transit damage within **48 hours of delivery** and upload clear photos of the shipping label and damaged area.
3. **Resolution Options**: Verified damage is prioritized for free replacement or full refund. Extra cash compensation cannot be promised without specialist review.`,
		},
		{
			title:    "Electronic Invoice & Warranty Guide",
			slug:     "en-invoice-warranty-guide",
			category: "Invoices & Billing",
			docKind:  DocKindRule,
			scope:    "E-invoice issuance, red-flush reissue within 30 days, and corporate VAT approval",
			tools:    []string{"query_order", "query_invoice", "request_invoice", "red_flush_invoice", "load_memory"},
			content: `# Electronic Invoice & Warranty Guide

1. **Issuance & Saved Profile Prefill**: Within **30 days** of delivery, always check query_invoice and load_memory first to prefill verified billing titles/tax IDs before confirming with request_invoice.
2. **Red-Flush Reissue**: To update a title or tax ID on an already-issued invoice, invoke red_flush_invoice (void original and reissue) after Confirmation—never issue duplicate invoices.
3. **Corporate VAT Special**: Special VAT invoices or requests beyond 30 days require specialist Approval. Electronics carry a standard 12-month manufacturer warranty.`,
		},
		{
			title:    "Composite Refund Accounting & Check-First Fulfillment Guardrail",
			slug:     "en-composite-refund-fulfillment-guardrail-policy",
			category: "Returns & Refunds",
			docKind:  DocKindRule,
			scope:    "Composite payments (coupons/balance/cash), multi-parcel orders, and fulfillment_uncertain timeouts",
			tools:    []string{"query_order", "query_shipping", "create_refund", "escalate_to_human"},
			content: `# Composite Refund & Check-First Guardrails

1. **Never Mentally Compute Refunds**: When an order combines coupon discounts, store credit balance, and third-party cash payment, or involves a partial multi-parcel refund, never calculate refund amounts manually. Report the exact server-computed cash, balance, and coupon disposition separately; never promise cash return for coupon or balance portions.
2. **Multi-Parcel Split Tracking**: Report each warehouse parcel's carrier, tracking number, and status independently from query_shipping.
3. **Paid-but-Uncertain Fulfillment Discipline**: If an order shows fulfillment_uncertain (payment settled, warehouse receipt timed out), verify state via read-only lookup first, advise the customer NOT to pay again, never auto-retry writes, and escalate cleanly with verified diagnostics.`,
		},
	}
	for _, p := range enPolicies {
		if existing[p.slug] {
			continue
		}
		if _, err := s.upsertDocInternal(ctx, workspaceID, "seed", "system", UpsertDocumentInput{
			Title:           p.title,
			Slug:            p.slug,
			Content:         p.content,
			Category:        p.category,
			FileType:        "markdown",
			DocKind:         p.docKind,
			ApplicableScope: p.scope,
			LinkedTools:     p.tools,
			OwnerName:       "Global Support Ops",
		}); err != nil {
			return fmt.Errorf("seed english policy %s: %w", p.slug, err)
		}
	}
	return nil
}

func (s *Service) existingDocSlugs(ctx context.Context, workspaceID uuid.UUID) map[string]bool {
	docs, err := s.queries.ListKnowledgeDocsByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil
	}
	existing := make(map[string]bool, len(docs))
	for _, d := range docs {
		existing[d.Slug] = true
	}
	return existing
}
