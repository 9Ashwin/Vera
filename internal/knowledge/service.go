package knowledge

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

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
	DocKind   string    `json:"doc_kind,omitempty"` // document | faq
	Content   string    `json:"content"`
	Score     float64   `json:"score"`
	MatchType string    `json:"match_type,omitempty"` // hybrid | keyword | semantic | reranked
}

// Retriever is the pluggable knowledge search interface (Hybrid BM25 + pgvector RRF + optional Cross-Encoder Rerank).
type Retriever interface {
	Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) ([]SearchHit, error)
}

// Service manages workspace policy documents, structured FAQs, chunking, revisions, lifecycle, and two-stage hybrid retrieval.
type Service struct {
	pool     *pgxpool.Pool
	queries  *sqlc.Queries
	authSvc  *auth.Service
	embedder *Embedder
	reranker *Reranker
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

// SetReranker attaches an optional cross-encoder reranker for second-stage precision scoring.
func (s *Service) SetReranker(r *Reranker) {
	if s != nil {
		s.reranker = r
	}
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

// SeedDefaultPolicies idempotently seeds default after-sales policies for workspaceID,
// skipping any slug that already exists so real embeddings and operator edits are preserved.
func (s *Service) SeedDefaultPolicies(ctx context.Context, workspaceID uuid.UUID) error {
	existing := s.existingDocSlugs(ctx, workspaceID)
	for _, p := range defaultPolicies {
		if existing[p.slug] {
			continue
		}
		if _, err := s.upsertDocInternal(ctx, workspaceID, p.title, p.slug, p.content, "seed", p.category, "markdown", "system"); err != nil {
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
		if existing[p.slug] {
			continue
		}
		if _, err := s.upsertDocInternal(ctx, workspaceID, p.title, p.slug, p.content, "seed", p.category, "markdown", "system"); err != nil {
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

// ReindexResult summarizes a workspace-wide vector re-embedding pass.
type ReindexResult struct {
	DocsReindexed   int    `json:"docs_reindexed"`
	ChunksReindexed int    `json:"chunks_reindexed"`
	EmbedModel      string `json:"embed_model"`
}

// ReindexWorkspace re-chunks and re-embeds every knowledge document in the actor's workspace
// using the currently configured embedding provider (e.g., SiliconFlow BAAI/bge-m3).
func (s *Service) ReindexWorkspace(ctx context.Context, actor auth.Principal) (ReindexResult, error) {
	wsUUID := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	docs, err := s.queries.ListKnowledgeDocsByWorkspace(ctx, wsUUID)
	if err != nil {
		return ReindexResult{}, apperror.Internal("list knowledge docs for reindex", err)
	}
	res := ReindexResult{EmbedModel: s.embedder.Model()}
	for _, doc := range docs {
		if err := s.queries.DeleteChunksByDocID(ctx, doc.ID); err != nil {
			return res, apperror.Internal("clear chunks during reindex", err)
		}
		var similarQuestions []string
		_ = json.Unmarshal(doc.SimilarQuestions, &similarQuestions)
		chunks := buildIndexChunks(doc.Title, doc.Content, doc.DocKind, similarQuestions)
		for i, chunk := range chunks {
			vec := s.embedder.Embed(ctx, doc.Title+"\n"+chunk)
			if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
				WorkspaceID: wsUUID,
				DocID:       doc.ID,
				ChunkIndex:  int32(i),
				Title:       doc.Title,
				Content:     chunk,
				Embedding:   vec,
			}); err != nil {
				return res, apperror.Internal("insert chunk during reindex", err)
			}
			res.ChunksReindexed++
		}
		res.DocsReindexed++
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.reindex", "workspace", actor.WorkspaceID.String(), map[string]any{
			"docs_reindexed":   res.DocsReindexed,
			"chunks_reindexed": res.ChunksReindexed,
			"embed_model":      res.EmbedModel,
		})
	}
	return res, nil
}

// UpsertDocumentInput carries structured metadata for creating/updating either a Policy Document or a Structured FAQ.
type UpsertDocumentInput struct {
	Title            string
	Slug             string
	Content          string
	Category         string
	FileType         string
	DocKind          string     // document | faq
	SimilarQuestions []string   // optional alternative phrasings for FAQ recall
	ExpiresAt        *time.Time // optional expiration timestamp
}

// UpsertDocument creates or updates a knowledge document with default metadata.
func (s *Service) UpsertDocument(ctx context.Context, actor auth.Principal, title, slug, content string) (sqlc.KnowledgeDoc, error) {
	return s.UpsertDocumentWithMeta(ctx, actor, title, slug, content, "通用政策", "markdown")
}

// UpsertDocumentWithMeta creates or updates a knowledge document, stores a revision, re-chunks & embeds it, and audits.
func (s *Service) UpsertDocumentWithMeta(ctx context.Context, actor auth.Principal, title, slug, content, category, fileType string) (sqlc.KnowledgeDoc, error) {
	return s.UpsertDocumentFull(ctx, actor, UpsertDocumentInput{
		Title:    title,
		Slug:     slug,
		Content:  content,
		Category: category,
		FileType: fileType,
		DocKind:  "document",
	})
}

// UpsertDocumentFull creates or updates a Policy Document or Structured FAQ with optional expiry & similar questions.
func (s *Service) UpsertDocumentFull(ctx context.Context, actor auth.Principal, in UpsertDocumentInput) (sqlc.KnowledgeDoc, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_input", "title and content are required")
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		prefix := "doc-"
		if strings.EqualFold(strings.TrimSpace(in.DocKind), "faq") {
			prefix = "faq-"
		}
		slug = prefix + uuid.NewString()[:8]
	}
	category := cmp.Or(strings.TrimSpace(in.Category), "通用政策")
	fileType := cmp.Or(strings.TrimSpace(in.FileType), "markdown")
	docKind := "document"
	if strings.EqualFold(strings.TrimSpace(in.DocKind), "faq") {
		docKind = "faq"
	}
	cleanedSimilar := make([]string, 0, len(in.SimilarQuestions))
	for _, sq := range in.SimilarQuestions {
		if trimmed := strings.TrimSpace(sq); trimmed != "" {
			cleanedSimilar = append(cleanedSimilar, trimmed)
		}
	}

	doc, err := s.upsertDocFullInternal(ctx, actor.WorkspaceID, title, slug, content, "manual", category, fileType, docKind, cleanedSimilar, in.ExpiresAt, actor.SubjectID.String())
	if err != nil {
		return sqlc.KnowledgeDoc{}, err
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.upsert", "knowledge_doc", uuid.UUID(doc.ID.Bytes).String(), map[string]any{
			"title":     doc.Title,
			"slug":      doc.Slug,
			"category":  doc.Category,
			"file_type": doc.FileType,
			"doc_kind":  doc.DocKind,
		})
	}
	return doc, nil
}

func (s *Service) upsertDocInternal(ctx context.Context, workspaceID uuid.UUID, title, slug, content, source, category, fileType, savedBy string) (sqlc.KnowledgeDoc, error) {
	return s.upsertDocFullInternal(ctx, workspaceID, title, slug, content, source, category, fileType, "document", nil, nil, savedBy)
}

func (s *Service) upsertDocFullInternal(
	ctx context.Context,
	workspaceID uuid.UUID,
	title, slug, content, source, category, fileType, docKind string,
	similarQuestions []string,
	expiresAt *time.Time,
	savedBy string,
) (sqlc.KnowledgeDoc, error) {
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	if similarQuestions == nil {
		similarQuestions = []string{}
	}
	similarJSON, _ := json.Marshal(similarQuestions)
	var expTS pgtype.Timestamptz
	if expiresAt != nil && !expiresAt.IsZero() {
		expTS = pgtype.Timestamptz{Time: expiresAt.UTC(), Valid: true}
	}

	doc, err := s.queries.UpsertKnowledgeDoc(ctx, sqlc.UpsertKnowledgeDocParams{
		WorkspaceID:      wsUUID,
		Title:            title,
		Slug:             slug,
		Content:          content,
		Source:           source,
		Category:         cmp.Or(category, "通用政策"),
		FileType:         cmp.Or(fileType, "markdown"),
		DocKind:          cmp.Or(docKind, "document"),
		SimilarQuestions: similarJSON,
		ExpiresAt:        expTS,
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

	chunks := buildIndexChunks(title, content, docKind, similarQuestions)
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

// Search executes two-stage hybrid retrieval:
// Stage 1: Concurrent ParadeDB jieba BM25 + pgvector Cosine Similarity fused via RRF (with FAQ boost & expiry filtering).
// Stage 2 (optional): Cross-Encoder Reranker over top-12 RRF candidates with graceful RRF fallback.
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
		if len(resultHits) > 0 {
			s.recordDocHitsAsync(workspaceID, resultHits)
		}
	}()

	candidateLimit := max(topK*3, 12)
	var bm25Hits, vecHits []SearchHit
	var wg sync.WaitGroup
	wg.Go(func() {
		bm25Hits = s.searchBM25(ctx, workspaceID, query, candidateLimit)
	})
	wg.Go(func() {
		vecHits = s.searchVector(ctx, workspaceID, query, candidateLimit)
	})
	wg.Wait()

	if len(bm25Hits) > 0 || len(vecHits) > 0 {
		stage1Limit := topK
		if s.reranker.Enabled() {
			stage1Limit = max(topK*3, 12)
		}
		fused := fuseRRF(bm25Hits, vecHits, stage1Limit)
		if len(fused) > 0 {
			if s.reranker.Enabled() && len(fused) > 1 {
				rCtx, rSpan := telemetry.StartChildObservation(ctx, "cross-encoder-rerank", "retriever", query, "")
				reranked, ok := s.reranker.Rerank(rCtx, query, fused, topK)
				if ok && len(reranked) > 0 {
					rTitles := make([]string, 0, len(reranked))
					for _, h := range reranked {
						rTitles = append(rTitles, fmt.Sprintf("%s (%.2f)", h.Title, h.Score))
					}
					telemetry.FinishChildObservation(rSpan, strings.Join(rTitles, "; "), nil)
					return reranked, nil
				}
				telemetry.FinishChildObservation(rSpan, "fallback-to-rrf", nil)
			}
			if len(fused) > topK {
				fused = fused[:topK]
			}
			return fused, nil
		}
	}

	// Final CJK bigram scan safety fallback if database has unembedded legacy chunks.
	return s.searchBigramFallback(ctx, workspaceID, query, topK)
}

func (s *Service) recordDocHitsAsync(workspaceID uuid.UUID, hits []SearchHit) {
	if s.queries == nil || len(hits) == 0 {
		return
	}
	seen := make(map[uuid.UUID]bool, len(hits))
	docIDs := make([]pgtype.UUID, 0, len(hits))
	for _, h := range hits {
		if h.DocID == uuid.Nil || seen[h.DocID] {
			continue
		}
		seen[h.DocID] = true
		docIDs = append(docIDs, pgtype.UUID{Bytes: h.DocID, Valid: true})
	}
	if len(docIDs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.queries.IncrementKnowledgeDocHits(ctx, sqlc.IncrementKnowledgeDocHitsParams{
			WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
			Column2:     docIDs,
		})
	}()
}

func (s *Service) searchBM25(ctx context.Context, workspaceID uuid.UUID, query string, limit int) []SearchHit {
	bm25Query := sanitizeBM25Query(query)
	if bm25Query == "" {
		return nil
	}
	// sqlc:ignore ParadeDB ||| and pdb.score operators are not parsed by sqlc
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.doc_id, c.title, d.slug, d.category, d.doc_kind, c.content, pdb.score(c.id)::float8
		FROM knowledge_chunks c
		JOIN knowledge_docs d ON d.id = c.doc_id
		WHERE c.workspace_id = $1
		  AND (d.expires_at IS NULL OR d.expires_at > NOW())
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
		if scanErr := rows.Scan(&h.ChunkID, &h.DocID, &h.Title, &h.Slug, &h.Category, &h.DocKind, &h.Content, &h.Score); scanErr == nil {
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
				DocKind:   r.DocKind,
				Content:   r.Content,
				Score:     r.Sim,
				MatchType: "semantic",
			})
		}
	}
	return hits
}

// fuseRRF merges keyword (BM25) and semantic (pgvector) rankings via Reciprocal Rank Fusion (k=60),
// applying a controlled priority boost for high-confidence structured FAQ matches.
func fuseRRF(bm25Hits, vecHits []SearchHit, topK int) []SearchHit {
	const rrfK = 60.0
	type acc struct {
		hit       SearchHit
		rrfScore  float64
		hasBM25   bool
		hasVec    bool
		bm25Score float64
		vecScore  float64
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
		boost := 0.0
		if h.DocKind == "faq" && (a.vecScore >= 0.72 || (a.hasBM25 && a.hasVec)) {
			boost = 0.008
		}
		// Normalize RRF into a clear human-readable relevance score (roughly 0..10).
		h.Score = (a.rrfScore + boost) * 260.0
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

// buildIndexChunks produces indexable chunks with heading breadcrumbs & sliding overlap
// for documents, or unified Q&A + similar-question chunks for structured FAQs.
func buildIndexChunks(title, content, docKind string, similarQuestions []string) []string {
	if docKind == "faq" {
		var sb strings.Builder
		fmt.Fprintf(&sb, "Standard Question: %s\n", strings.TrimSpace(title))
		if len(similarQuestions) > 0 {
			sb.WriteString("Similar Questions:\n")
			for _, q := range similarQuestions {
				if trimmed := strings.TrimSpace(q); trimmed != "" {
					fmt.Fprintf(&sb, "- %s\n", trimmed)
				}
			}
		}
		fmt.Fprintf(&sb, "\nAnswer:\n%s", strings.TrimSpace(content))
		return chunkMarkdownWithBreadcrumbs(title, sb.String())
	}
	return chunkMarkdownWithBreadcrumbs(title, content)
}

// chunkMarkdownWithBreadcrumbs splits Markdown into semantic chunks (~600 runes) while
// preserving parent heading breadcrumbs (# Title > ## Section) and ~100-rune sliding overlap
// across consecutive chunks in the same section.
func chunkMarkdownWithBreadcrumbs(docTitle, content string) []string {
	const (
		maxChunkRunes = 600
		overlapRunes  = 100
	)
	parts := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n")
	var chunks []string
	var cur strings.Builder
	activeHeading := ""

	flush := func(nextOverlap string) {
		body := strings.TrimSpace(cur.String())
		if body == "" {
			cur.Reset()
			return
		}
		breadcrumb := strings.TrimSpace(docTitle)
		if activeHeading != "" && !strings.HasPrefix(body, "#") {
			if breadcrumb != "" {
				breadcrumb = breadcrumb + " > " + activeHeading
			} else {
				breadcrumb = activeHeading
			}
		}
		if breadcrumb != "" && !strings.HasPrefix(body, "[") {
			chunks = append(chunks, "["+breadcrumb+"]\n"+body)
		} else {
			chunks = append(chunks, body)
		}
		cur.Reset()
		if nextOverlap != "" {
			cur.WriteString(nextOverlap)
		}
	}

	tailRunes := func(s string, n int) string {
		r := []rune(strings.TrimSpace(s))
		if len(r) <= n {
			return string(r)
		}
		return string(r[len(r)-n:])
	}

	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "#") {
			if cur.Len() > 0 {
				flush("")
			}
			firstLine, _, _ := strings.Cut(p, "\n")
			activeHeading = strings.TrimSpace(strings.TrimLeft(firstLine, "#"))
		}
		if len([]rune(cur.String()))+len([]rune(p)) > maxChunkRunes && cur.Len() > 0 {
			ov := tailRunes(cur.String(), overlapRunes)
			flush(ov)
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
	}
	if cur.Len() > 0 {
		flush("")
	}
	if len(chunks) == 0 {
		chunks = append(chunks, strings.TrimSpace(content))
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
