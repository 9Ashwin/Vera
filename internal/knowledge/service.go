package knowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/auth"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/9Ashwin/relaydesk/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SearchHit represents a ranked policy chunk returned by Retriever.
type SearchHit struct {
	ChunkID uuid.UUID `json:"chunk_id"`
	DocID   uuid.UUID `json:"doc_id"`
	Title   string    `json:"title"`
	Slug    string    `json:"slug"`
	Content string    `json:"content"`
	Score   float64   `json:"score"`
}

// Retriever is the pluggable knowledge search interface (BM25 default; optional pgvector hybrid RRF later).
type Retriever interface {
	Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) ([]SearchHit, error)
}

// Service manages workspace policy documents, chunking, and ParadeDB BM25 retrieval.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	authSvc *auth.Service
}

func NewService(pool *pgxpool.Pool, queries *sqlc.Queries, authSvc *auth.Service) *Service {
	return &Service{pool: pool, queries: queries, authSvc: authSvc}
}

type seedPolicy struct {
	slug    string
	title   string
	content string
}

var defaultPolicies = []seedPolicy{
	{
		slug:  "7-day-return-policy",
		title: "七天无理由退换货政策",
		content: `## 适用范围
自签收次日起 7 天内，商品完好、不影响二次销售（未拆封防伪标签、配件齐全），支持七天无理由退换货。

## 退款限额与审批规则
- 退款金额 <= 500 元：访客在对话中点击「确认申请」卡片后，系统自动发起原路退款，1-3 个工作日到账。
- 退款金额 > 500 元：需提交人工坐席审批，审核通过后原路退回。
- 超过签收 7 天无理由期限的订单不支持自助无理由退货；如属商品质量问题，请联系人工坐席核实凭证后处理。`,
	},
	{
		slug:  "shipping-insurance-policy",
		title: "运费险与退货运费规则",
		content: `## 运费承担规则
- 因商品质量问题、发错货或运输破损导致的退换货，往返运费全部由商家承担。
- 因个人喜好等非质量原因申请七天无理由退货：订单赠送运费险的，退货签收后保险公司自动赔付首重运费（最高 12 元）；未购运费险的由买家自行承担退回运费。

## 退货寄回地址
退货申请审核通过后，系统会自动推送标准售后仓寄回地址，请勿使用到付件。`,
	},
	{
		slug:  "damaged-item-claim-policy",
		title: "商品破损与少件理赔规则",
		content: `## 破损与少件处理流程
签收后 48 小时内如发现商品破损、漏发或少件，请保留外包装面单与商品破损照片。

## 理赔标准
- 破损商品优先安排免费补发或全额退款；
- 客服严禁在未核实凭证前口头承诺额外现金赔付或高额补偿券，特殊理赔必须转人工坐席定损处理。`,
	},
	{
		slug:  "invoice-policy",
		title: "电子发票与增值税专用发票开具规则",
		content: `## 电子普通发票
订单确认收货后 24 小时内，可自助申请开具电子普通发票（抬头支持个人或企业，需提供企业税号），系统发送至预留邮箱。

## 增值税专用发票与重开
- 如需开具增值税专用发票，需提供企业名称、纳税人识别号、开户行及账号、注册地址及电话，并由人工坐席核验开具。
- 超过确认收货 30 天的补开或换开发票需求，需转人工坐席协助处理。`,
	},
}

// SeedDefaultPolicies idempotently seeds the 4 after-sales policies for workspaceID.
func (s *Service) SeedDefaultPolicies(ctx context.Context, workspaceID uuid.UUID) error {
	for _, p := range defaultPolicies {
		if _, err := s.upsertDocInternal(ctx, workspaceID, p.title, p.slug, p.content, "seed"); err != nil {
			return fmt.Errorf("seed policy %s: %w", p.slug, err)
		}
	}
	return nil
}

// UpsertDocument creates or updates a knowledge document, re-chunks it, and records an audit entry.
func (s *Service) UpsertDocument(ctx context.Context, actor auth.Principal, title, slug, content string) (sqlc.KnowledgeDoc, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	if title == "" || content == "" {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_input", "title and content are required")
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		slug = "doc-" + uuid.NewString()[:8]
	}

	doc, err := s.upsertDocInternal(ctx, actor.WorkspaceID, title, slug, content, "manual")
	if err != nil {
		return sqlc.KnowledgeDoc{}, err
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.upsert", "knowledge_doc", uuid.UUID(doc.ID.Bytes).String(), map[string]any{
			"title": doc.Title,
			"slug":  doc.Slug,
		})
	}
	return doc, nil
}

func (s *Service) upsertDocInternal(ctx context.Context, workspaceID uuid.UUID, title, slug, content, source string) (sqlc.KnowledgeDoc, error) {
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	doc, err := s.queries.UpsertKnowledgeDoc(ctx, sqlc.UpsertKnowledgeDocParams{
		WorkspaceID: wsUUID,
		Title:       title,
		Slug:        slug,
		Content:     content,
		Source:      source,
	})
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("upsert knowledge doc", err)
	}

	if err := s.queries.DeleteChunksByDocID(ctx, doc.ID); err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("clear old chunks", err)
	}

	chunks := chunkMarkdown(content)
	for i, chunk := range chunks {
		if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
			WorkspaceID: wsUUID,
			DocID:       doc.ID,
			ChunkIndex:  int32(i),
			Title:       title,
			Content:     chunk,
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

// Search executes ParadeDB pg_search BM25 retrieval over knowledge_chunks with a CJK substring fallback.
func (s *Service) Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) (resultHits []SearchHit, resultErr error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	ctx, span := telemetry.StartChildObservation(ctx, "paradedb-bm25-search", "retriever", query, "")
	defer func() {
		titles := make([]string, 0, len(resultHits))
		for _, h := range resultHits {
			titles = append(titles, fmt.Sprintf("%s (%.2f)", h.Title, h.Score))
		}
		telemetry.FinishChildObservation(span, strings.Join(titles, "; "), resultErr)
	}()

	// Primary: ParadeDB native Chinese BM25 search via pg_search jieba index + Top-K pushdown.
	bm25Query := sanitizeBM25Query(query)
	if bm25Query != "" {
		rows, err := s.pool.Query(ctx, `
			SELECT c.id, c.doc_id, c.title, d.slug, c.content, pdb.score(c.id)::float8
			FROM knowledge_chunks c
			JOIN knowledge_docs d ON d.id = c.doc_id
			WHERE c.workspace_id = $1
			  AND (c.content ||| $2 OR c.title ||| $2)
			ORDER BY pdb.score(c.id) DESC
			LIMIT $3
		`, workspaceID, bm25Query, topK)
		if err == nil {
			defer rows.Close()
			var hits []SearchHit
			for rows.Next() {
				var h SearchHit
				if scanErr := rows.Scan(&h.ChunkID, &h.DocID, &h.Title, &h.Slug, &h.Content, &h.Score); scanErr == nil {
					hits = append(hits, h)
				}
			}
			if len(hits) > 0 {
				return hits, nil
			}
		}
	}

	// Fallback for unsegmented CJK phrases (e.g. "运费险怎么赔" matching "运费险"):
	// extract 2-4 char CJK bigrams/keywords and score by match count.
	terms := extractSearchTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.doc_id, c.title, d.slug, c.content
		FROM knowledge_chunks c
		JOIN knowledge_docs d ON d.id = c.doc_id
		WHERE c.workspace_id = $1
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("fallback knowledge scan: %w", err)
	}
	defer rows.Close()

	var scored []SearchHit
	for rows.Next() {
		var h SearchHit
		if scanErr := rows.Scan(&h.ChunkID, &h.DocID, &h.Title, &h.Slug, &h.Content); scanErr != nil {
			continue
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
			if h.Score >= 0.35 {
				scored = append(scored, h)
			}
		}
	}

	// Sort descending by score (small list).
	for i := range len(scored) {
		for j := i + 1; j < len(scored); j++ {
			if scored[j].Score > scored[i].Score {
				scored[i], scored[j] = scored[j], scored[i]
			}
		}
	}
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

	// ASCII words
	for word := range strings.FieldsSeq(clean) {
		if len(word) >= 2 && isASCII(word) {
			if _, ok := seen[word]; !ok {
				seen[word] = struct{}{}
				terms = append(terms, word)
			}
		}
	}

	// CJK 2-grams (excluding common stop particles)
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
