package knowledge

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
)

// SearchHit represents a ranked policy chunk returned by Retriever.
type SearchHit struct {
	ChunkID   uuid.UUID `json:"chunk_id"`
	DocID     uuid.UUID `json:"doc_id"`
	Title     string    `json:"title"`
	Slug      string    `json:"slug"`
	Category  string    `json:"category,omitempty"`
	Content   string    `json:"content"`
	Score     float64   `json:"score"`
	MatchType string    `json:"match_type,omitempty"` // hybrid | keyword | semantic
}

// Retriever is the pluggable knowledge search interface (Hybrid BM25 + pgvector RRF).
type Retriever interface {
	Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) ([]SearchHit, error)
}

// Service manages workspace policy documents, chunking, revisions, and hybrid BM25 + vector retrieval.
type Service struct {
	pool     *pgxpool.Pool
	queries  *sqlc.Queries
	authSvc  *auth.Service
	embedder *Embedder
}

func NewService(pool *pgxpool.Pool, queries *sqlc.Queries, authSvc *auth.Service, embedders ...*Embedder) *Service {
	var emb *Embedder
	if len(embedders) > 0 && embedders[0] != nil {
		emb = embedders[0]
	} else {
		emb = NewEmbedder("", "", "")
	}
	return &Service{pool: pool, queries: queries, authSvc: authSvc, embedder: emb}
}

type seedPolicy struct {
	slug     string
	title    string
	category string
	content  string
}

var defaultPolicies = []seedPolicy{
	{
		slug:     "7-day-return-policy",
		title:    "七天无理由退换货政策",
		category: "退换货政策",
		content: `## 适用范围
自签收次日起 7 天内，商品完好、不影响二次销售（未拆封防伪标签、配件齐全），支持七天无理由退换货。

## 退款限额与审批规则
- 退款金额 <= 500 元：访客在对话中点击「确认申请」卡片后，系统自动发起原路退款，1-3 个工作日到账。
- 退款金额 > 500 元：需提交人工坐席审批，审核通过后原路退回。
- 超过签收 7 天无理由期限的订单不支持自助无理由退货；如属商品质量问题，请联系人工坐席核实凭证后处理。`,
	},
	{
		slug:     "shipping-insurance-policy",
		title:    "运费险与退货运费规则",
		category: "物流与运费",
		content: `## 运费承担规则
- 因商品质量问题、发错货或运输破损导致的退换货，往返运费全部由商家承担。
- 因个人喜好等非质量原因申请七天无理由退货：订单赠送运费险的，退货签收后保险公司自动赔付首重运费（最高 12 元）；未购运费险的由买家自行承担退回运费。

## 退货寄回地址
退货申请审核通过后，系统会自动推送标准售后仓寄回地址，请勿使用到付件。`,
	},
	{
		slug:     "damaged-item-claim-policy",
		title:    "商品破损与少件理赔规则",
		category: "理赔与补发",
		content: `## 破损与少件处理流程
签收后 48 小时内如发现商品破损、漏发或少件，请保留外包装面单与商品破损照片。

## 理赔标准
- 破损商品优先安排免费补发或全额退款；
- 客服严禁在未核实凭证前口头承诺额外现金赔付或高额补偿券，特殊理赔必须转人工坐席定损处理。`,
	},
	{
		slug:     "invoice-policy",
		title:    "电子发票与增值税专用发票开具规则",
		category: "发票与票据",
		content: `## 电子普通发票
订单确认收货后 24 小时内，可自助申请开具电子普通发票（抬头支持个人或企业，需提供企业税号），系统发送至预留邮箱。

## 增值税专用发票与重开
- 如需开具增值税专用发票，需提供企业名称、纳税人识别号、开户行及账号、注册地址及电话，并由人工坐席核验开具。
- 超过确认收货 30 天的补开或换开发票需求，需转人工坐席协助处理。`,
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
		slug:     "account-channel-access-policy",
		title:    "多端账号互通（App / 小程序）与未成年人保护规则",
		category: "通用政策",
		content: `## App 与小程序账号互通
- 使用**同一绑定手机号**登录 App 与微信小程序，云仓寄存商品、订单记录、储值余额及优惠券实时互通同步。
- 部分限时专享活动按渠道配置开放，如在某一端未看到对应专场，请核对当前登录端是否为活动指定端（App 端或小程序端）。

## 未成年人消费保护
- 严禁未满 18 周岁未成年人在未经监护人同意的情况下进行大额消费。
- 如监护人核实系未成年人误操作消费，请保留监护关系证明、实名证件与支付凭证，直接联系人工坐席进入**未成年人专属申诉通道**核实处理。`,
	},
}

// SeedDefaultPolicies idempotently seeds the 4 after-sales policies for workspaceID.
func (s *Service) SeedDefaultPolicies(ctx context.Context, workspaceID uuid.UUID) error {
	for _, p := range defaultPolicies {
		if _, err := s.upsertDocInternal(ctx, workspaceID, p.title, p.slug, p.content, "seed", p.category, "markdown", "system"); err != nil {
			return fmt.Errorf("seed policy %s: %w", p.slug, err)
		}
	}
	return nil
}

// SeedEnglishGlobalPolicies idempotently seeds English after-sales policies for the Global Flagship Store.
func (s *Service) SeedEnglishGlobalPolicies(ctx context.Context, workspaceID uuid.UUID) error {
	enPolicies := []struct {
		title, slug, category, content string
	}{
		{
			title:    "7-Day Return & Refund Policy",
			slug:     "en-return-refund-policy",
			category: "Returns & Refunds",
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
			content: `# Electronic Invoice & Warranty Guide

1. **Issuance Window**: Digital VAT invoices (personal or corporate) can be issued or re-issued within **30 days** of delivery.
2. **Required Details**: Provide your order number, billing entity title, tax ID (for corporate invoices), and delivery email. Invoices are dispatched within 3 business days.
3. **Warranty**: Electronics carry a standard 12-month manufacturer hardware warranty covering non-accidental defects.`,
		},
	}
	for _, p := range enPolicies {
		if _, err := s.upsertDocInternal(ctx, workspaceID, p.title, p.slug, p.content, "seed", p.category, "markdown", "system"); err != nil {
			return fmt.Errorf("seed english policy %s: %w", p.slug, err)
		}
	}
	return nil
}

// UpsertDocument creates or updates a knowledge document with default metadata.
func (s *Service) UpsertDocument(ctx context.Context, actor auth.Principal, title, slug, content string) (sqlc.KnowledgeDoc, error) {
	return s.UpsertDocumentWithMeta(ctx, actor, title, slug, content, "通用政策", "markdown")
}

// UpsertDocumentWithMeta creates or updates a knowledge document, stores a revision, re-chunks & embeds it, and audits.
func (s *Service) UpsertDocumentWithMeta(ctx context.Context, actor auth.Principal, title, slug, content, category, fileType string) (sqlc.KnowledgeDoc, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	if title == "" || content == "" {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_input", "title and content are required")
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		slug = "doc-" + uuid.NewString()[:8]
	}
	category = cmp.Or(strings.TrimSpace(category), "通用政策")
	fileType = cmp.Or(strings.TrimSpace(fileType), "markdown")

	doc, err := s.upsertDocInternal(ctx, actor.WorkspaceID, title, slug, content, "manual", category, fileType, actor.SubjectID.String())
	if err != nil {
		return sqlc.KnowledgeDoc{}, err
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.upsert", "knowledge_doc", uuid.UUID(doc.ID.Bytes).String(), map[string]any{
			"title":     doc.Title,
			"slug":      doc.Slug,
			"category":  doc.Category,
			"file_type": doc.FileType,
		})
	}
	return doc, nil
}

func (s *Service) upsertDocInternal(ctx context.Context, workspaceID uuid.UUID, title, slug, content, source, category, fileType, savedBy string) (sqlc.KnowledgeDoc, error) {
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	doc, err := s.queries.UpsertKnowledgeDoc(ctx, sqlc.UpsertKnowledgeDocParams{
		WorkspaceID: wsUUID,
		Title:       title,
		Slug:        slug,
		Content:     content,
		Source:      source,
		Category:    cmp.Or(category, "通用政策"),
		FileType:    cmp.Or(fileType, "markdown"),
	})
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("upsert knowledge doc", err)
	}

	if source != "seed" {
		_, _ = s.queries.InsertKnowledgeDocRevision(ctx, sqlc.InsertKnowledgeDocRevisionParams{
			WorkspaceID: wsUUID,
			DocID:       doc.ID,
			Title:       doc.Title,
			Category:    doc.Category,
			Content:     doc.Content,
			SavedBy:     savedBy,
		})
	}

	if err := s.queries.DeleteChunksByDocID(ctx, doc.ID); err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("clear old chunks", err)
	}

	chunks := chunkMarkdown(content)
	for i, chunk := range chunks {
		vec := s.embedder.Embed(ctx, title+"\n"+chunk)
		if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
			WorkspaceID: wsUUID,
			DocID:       doc.ID,
			ChunkIndex:  int32(i),
			Title:       title,
			Content:     chunk,
			Embedding:   vec,
		}); err != nil {
			return sqlc.KnowledgeDoc{}, apperror.Internal("insert knowledge chunk", err)
		}
	}
	return doc, nil
}

// ListDocuments lists all knowledge documents in workspaceID.
func (s *Service) ListDocuments(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.KnowledgeDoc, error) {
	rows, err := s.queries.ListKnowledgeDocsByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list knowledge docs", err)
	}
	return rows, nil
}

// ListChunks returns the retrieval chunks for a single document.
func (s *Service) ListChunks(ctx context.Context, workspaceID, docID uuid.UUID) ([]sqlc.ListChunksByDocIDRow, error) {
	rows, err := s.queries.ListChunksByDocID(ctx, sqlc.ListChunksByDocIDParams{
		DocID:       pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list knowledge chunks", err)
	}
	return rows, nil
}

// UpdateChunk updates a single chunk's text and refreshes its semantic embedding.
func (s *Service) UpdateChunk(ctx context.Context, actor auth.Principal, chunkID uuid.UUID, content string) (sqlc.UpdateKnowledgeChunkContentRow, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return sqlc.UpdateKnowledgeChunkContentRow{}, apperror.BadRequest("invalid_input", "chunk content is required")
	}
	vec := s.embedder.Embed(ctx, content)
	row, err := s.queries.UpdateKnowledgeChunkContent(ctx, sqlc.UpdateKnowledgeChunkContentParams{
		ID:          pgtype.UUID{Bytes: chunkID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
		Content:     content,
		Embedding:   vec,
	})
	if err != nil {
		return sqlc.UpdateKnowledgeChunkContentRow{}, apperror.NotFound("chunk_not_found", "knowledge chunk not found")
	}
	return row, nil
}

// ListRevisions returns saved revision history for a document.
func (s *Service) ListRevisions(ctx context.Context, workspaceID, docID uuid.UUID) ([]sqlc.KnowledgeDocRevision, error) {
	rows, err := s.queries.ListKnowledgeDocRevisions(ctx, sqlc.ListKnowledgeDocRevisionsParams{
		DocID:       pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list knowledge revisions", err)
	}
	return rows, nil
}

// RollbackRevision restores a document to a previous revision snapshot.
func (s *Service) RollbackRevision(ctx context.Context, actor auth.Principal, docID, revisionID uuid.UUID) (sqlc.KnowledgeDoc, error) {
	doc, err := s.queries.GetKnowledgeDocByID(ctx, sqlc.GetKnowledgeDocByIDParams{
		ID:          pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.NotFound("doc_not_found", "knowledge document not found")
	}
	rev, err := s.queries.GetKnowledgeDocRevision(ctx, sqlc.GetKnowledgeDocRevisionParams{
		ID:          pgtype.UUID{Bytes: revisionID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil || rev.DocID != doc.ID {
		return sqlc.KnowledgeDoc{}, apperror.NotFound("revision_not_found", "revision not found")
	}
	return s.UpsertDocumentWithMeta(ctx, actor, rev.Title, doc.Slug, rev.Content, rev.Category, doc.FileType)
}

// DeleteDocument removes a knowledge document (cascading to chunks) and audits the action.
func (s *Service) DeleteDocument(ctx context.Context, actor auth.Principal, docID uuid.UUID) error {
	n, err := s.queries.DeleteKnowledgeDoc(ctx, sqlc.DeleteKnowledgeDocParams{
		ID:          pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("delete knowledge doc", err)
	}
	if n == 0 {
		return apperror.NotFound("doc_not_found", "knowledge document not found")
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.delete", "knowledge_doc", docID.String(), nil)
	}
	return nil
}

// Search executes hybrid retrieval combining ParadeDB Chinese jieba BM25 + pgvector Cosine Similarity via RRF fusion.
func (s *Service) Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) (resultHits []SearchHit, resultErr error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	ctx, span := telemetry.StartChildObservation(ctx, "hybrid-knowledge-search", "retriever", query, "")
	defer func() {
		titles := make([]string, 0, len(resultHits))
		for _, h := range resultHits {
			titles = append(titles, fmt.Sprintf("%s (%.2f/%s)", h.Title, h.Score, h.MatchType))
		}
		telemetry.FinishChildObservation(span, strings.Join(titles, "; "), resultErr)
	}()

	candidateLimit := max(topK*2, 8)
	bm25Hits := s.searchBM25(ctx, workspaceID, query, candidateLimit)
	vecHits := s.searchVector(ctx, workspaceID, query, candidateLimit)

	if len(bm25Hits) > 0 || len(vecHits) > 0 {
		fused := fuseRRF(bm25Hits, vecHits, topK)
		if len(fused) > 0 {
			return fused, nil
		}
	}

	// Final CJK bigram scan safety fallback if database has unembedded legacy chunks.
	return s.searchBigramFallback(ctx, workspaceID, query, topK)
}

func (s *Service) searchBM25(ctx context.Context, workspaceID uuid.UUID, query string, limit int) []SearchHit {
	bm25Query := sanitizeBM25Query(query)
	if bm25Query == "" {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.doc_id, c.title, d.slug, d.category, c.content, pdb.score(c.id)::float8
		FROM knowledge_chunks c
		JOIN knowledge_docs d ON d.id = c.doc_id
		WHERE c.workspace_id = $1
		  AND (c.content ||| $2 OR c.title ||| $2)
		ORDER BY pdb.score(c.id) DESC
		LIMIT $3
	`, workspaceID, bm25Query, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		if scanErr := rows.Scan(&h.ChunkID, &h.DocID, &h.Title, &h.Slug, &h.Category, &h.Content, &h.Score); scanErr == nil {
			if h.Score >= 6.0 {
				h.MatchType = "keyword"
				hits = append(hits, h)
			}
		}
	}
	return hits
}

func (s *Service) searchVector(ctx context.Context, workspaceID uuid.UUID, query string, limit int) []SearchHit {
	qVec := s.embedder.Embed(ctx, query)
	rows, err := s.queries.SearchKnowledgeChunksVector(ctx, sqlc.SearchKnowledgeChunksVectorParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Embedding:   qVec,
		Limit:       int32(limit),
	})
	if err != nil {
		return nil
	}
	var hits []SearchHit
	for _, r := range rows {
		if r.Sim >= 0.48 {
			hits = append(hits, SearchHit{
				ChunkID:   uuid.UUID(r.ID.Bytes),
				DocID:     uuid.UUID(r.DocID.Bytes),
				Title:     r.Title,
				Slug:      r.Slug,
				Category:  r.Category,
				Content:   r.Content,
				Score:     r.Sim,
				MatchType: "semantic",
			})
		}
	}
	return hits
}

// fuseRRF merges keyword (BM25) and semantic (pgvector) rankings via Reciprocal Rank Fusion (k=60).
func fuseRRF(bm25Hits, vecHits []SearchHit, topK int) []SearchHit {
	const rrfK = 60.0
	type acc struct {
		hit        SearchHit
		rrfScore   float64
		hasBM25    bool
		hasVec     bool
		bm25Score  float64
		vecScore   float64
	}
	byChunk := make(map[uuid.UUID]*acc, len(bm25Hits)+len(vecHits))
	for rank, h := range bm25Hits {
		a := &acc{hit: h, hasBM25: true, bm25Score: h.Score, rrfScore: 1.2 / (rrfK + float64(rank+1))}
		byChunk[h.ChunkID] = a
	}
	for rank, h := range vecHits {
		if a, ok := byChunk[h.ChunkID]; ok {
			a.hasVec = true
			a.vecScore = h.Score
			a.rrfScore += 1.0 / (rrfK + float64(rank+1))
		} else {
			byChunk[h.ChunkID] = &acc{hit: h, hasVec: true, vecScore: h.Score, rrfScore: 1.0 / (rrfK + float64(rank+1))}
		}
	}

	merged := make([]SearchHit, 0, len(byChunk))
	for _, a := range byChunk {
		h := a.hit
		// Normalize RRF into a clear human-readable relevance score (roughly 0..10).
		h.Score = a.rrfScore * 260.0
		switch {
		case a.hasBM25 && a.hasVec:
			h.MatchType = "hybrid"
		case a.hasBM25:
			h.MatchType = "keyword"
		default:
			h.MatchType = "semantic"
		}
		merged = append(merged, h)
	}
	slices.SortFunc(merged, func(a, b SearchHit) int {
		return cmp.Compare(b.Score, a.Score)
	})
	if len(merged) > topK {
		merged = merged[:topK]
	}
	return merged
}

func (s *Service) searchBigramFallback(ctx context.Context, workspaceID uuid.UUID, query string, topK int) ([]SearchHit, error) {
	terms := extractSearchTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	rows, err := s.queries.ListKnowledgeChunksForFallback(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("fallback knowledge scan: %w", err)
	}

	var scored []SearchHit
	for _, r := range rows {
		h := SearchHit{
			ChunkID:  uuid.UUID(r.ID.Bytes),
			DocID:    uuid.UUID(r.DocID.Bytes),
			Title:    r.Title,
			Slug:     r.Slug,
			Category: r.Category,
			Content:  r.Content,
		}
		haystack := strings.ToLower(h.Title + "\n" + h.Content)
		matches := 0
		for _, term := range terms {
			if strings.Contains(haystack, term) {
				matches++
			}
		}
		if matches > 0 {
			h.Score = float64(matches) / float64(len(terms))
			h.MatchType = "keyword"
			if h.Score >= 0.35 {
				scored = append(scored, h)
			}
		}
	}
	slices.SortFunc(scored, func(a, b SearchHit) int {
		return cmp.Compare(b.Score, a.Score)
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, nil
}

func chunkMarkdown(content string) []string {
	parts := strings.Split(content, "\n\n")
	var chunks []string
	var cur strings.Builder
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if cur.Len()+len(p) > 600 && cur.Len() > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
	}
	if cur.Len() > 0 {
		chunks = append(chunks, cur.String())
	}
	if len(chunks) == 0 {
		chunks = append(chunks, content)
	}
	return chunks
}

func sanitizeBM25Query(q string) string {
	replacer := strings.NewReplacer(
		":", " ", "(", " ", ")", " ", "[", " ", "]", " ",
		"{", " ", "}", " ", "\"", " ", "'", " ", "?", " ", "？", " ",
		"!", " ", "！", " ", ",", " ", "，", " ", ".", " ", "。", " ",
	)
	return strings.TrimSpace(replacer.Replace(q))
}

func extractSearchTerms(q string) []string {
	clean := strings.ToLower(sanitizeBM25Query(q))
	runes := []rune(clean)
	seen := make(map[string]struct{})
	var terms []string

	for word := range strings.FieldsSeq(clean) {
		if len(word) >= 2 && isASCII(word) {
			if _, ok := seen[word]; !ok {
				seen[word] = struct{}{}
				terms = append(terms, word)
			}
		}
	}

	for i := 0; i+1 < len(runes); i++ {
		if isCJK(runes[i]) && isCJK(runes[i+1]) {
			gram := string(runes[i : i+2])
			if isCJKStopGram(gram) {
				continue
			}
			if _, ok := seen[gram]; !ok {
				seen[gram] = struct{}{}
				terms = append(terms, gram)
			}
		}
	}
	return terms
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func isCJK(r rune) bool {
	return r >= 0x4E00 && r <= 0x9FFF
}

func isCJKStopGram(g string) bool {
	switch g {
	case "请问", "你们", "我们", "怎么", "什么", "可以", "支持", "一下", "帮我", "能否", "是否", "这个", "那个":
		return true
	default:
		return false
	}
}

var _ pgvector.Vector
