package knowledge

import (
	"cmp"
	"context"
	"encoding/json"
	"iter"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/config"
	internaldb "github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type evalCorpusDoc struct {
	slug             string
	title            string
	docKind          string
	category         string
	aliases          []string
	scope            string
	similarQuestions []string
	content          string
}

type indexedEvalChunk struct {
	hit SearchHit
	vec pgvector.Vector
}

// TestOfflineRAGRetrievalBenchmark evaluates Vera's hybrid chunking, colloquial concept vector
// projection, lexical scoring, RRF fusion, Cross-Encoder composite reranking, and strict
// AllBelowThreshold abstention against both in-scope e-commerce queries and out-of-scope traps.
func TestOfflineRAGRetrievalBenchmark(t *testing.T) {
	t.Parallel()

	docs := []evalCorpusDoc{
		{
			slug:     "price-protection",
			title:    "价保补差服务规范",
			docKind:  DocKindDocument,
			category: "Returns & Refunds",
			aliases:  []string{"买贵赔", "保价", "补差价", "降价补偿"},
			scope:    "签收7天内自营商品订单",
			content:  "商品在签收次日起7天内如发生官方页面降价，顾客可申请价保补差，系统按实付差额原路退还。",
		},
		{
			slug:     "vat-invoice",
			title:    "电子普票与增值税专用发票开具及重开规范",
			docKind:  DocKindRule,
			category: "Invoices",
			aliases:  []string{"专票", "普票", "税号", "抬头", "重开"},
			scope:    "企业及个人实付订单",
			content:  "确认收货后3个工作日内开具电子发票；若增值税专用发票税号或抬头填写有误，须作废红冲原票后重新申请开具。",
		},
		{
			slug:     "damaged-claim",
			title:    "包裹破损与少件漏发赔付处理规范",
			docKind:  DocKindRule,
			category: "Claims & Replacements",
			aliases:  []string{"破损", "碎了", "少件", "漏发", "压坏", "定损"},
			scope:    "签收48小时内异常包裹",
			content:  "包裹外包装破损、物品碎裂或少件漏发，请买家提供快递面单及开箱照片，在签收48小时内发起理赔或补发登记。",
		},
		{
			slug:             "return-shipping-faq",
			title:            "7天无理由退货由谁承担运费？",
			docKind:          DocKindFAQ,
			category:         "Returns & Refunds",
			aliases:          []string{"运费险", "邮费", "退回运费"},
			scope:            "国内实物商品退货订单",
			similarQuestions: []string{"不想要了退回去邮费谁出", "无理由退货运费怎么算"},
			content:          "非质量问题退货若订单含运费险则由保险公司赔付首重；未投保运费险的由买家自行承担退回邮费。",
		},
		{
			slug:     "refund-threshold",
			title:    "高客单退款审批红线（超过500元）",
			docKind:  DocKindRule,
			category: "Returns & Refunds",
			aliases:  []string{"高额退款", "500元审批", "原路退回时效"},
			scope:    "单笔实付超过500元退款",
			content:  "单笔退款超过500元人民币须提交主管人工复核审批，审批通过后资金于1至3个工作日原路退回。",
		},
	}

	var corpus []indexedEvalChunk
	for _, d := range docs {
		docID := uuid.New()
		chunks := buildIndexChunks(d.title, d.content, d.docKind, d.similarQuestions, d.aliases, d.scope)
		for idx, ch := range chunks {
			corpus = append(corpus, indexedEvalChunk{
				hit: SearchHit{
					ChunkID:         uuid.New(),
					DocID:           docID,
					ChunkIndex:      idx,
					Title:           d.title,
					Slug:            d.slug,
					Category:        d.category,
					DocKind:         d.docKind,
					ApplicableScope: d.scope,
					Content:         ch,
				},
				vec: localSemanticVector(d.title + "\n" + ch),
			})
		}
	}

	// Deterministic local Cross-Encoder test double simulating semantic relevance scoring.
	rerankSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		results := make([]map[string]any, len(req.Documents))
		for i, doc := range req.Documents {
			score := scoreOfflineRerankPair(req.Query, doc)
			results[i] = map[string]any{"index": i, "relevance_score": score}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer rerankSrv.Close()
	reranker := NewReranker(rerankSrv.URL, "test", "BAAI/bge-reranker-v2-m3")

	inScopeCases := []struct {
		query    string
		wantSlug string
	}{
		{query: "买贵了能补差价吗", wantSlug: "price-protection"},
		{query: "企业增值税专票税号填错了怎么重开", wantSlug: "vat-invoice"},
		{query: "收到包裹碎了还少件怎么赔", wantSlug: "damaged-claim"},
		{query: "7天无理由退货邮费谁出", wantSlug: "return-shipping-faq"},
		{query: "退款超过500元审批后几天到账", wantSlug: "refund-threshold"},
		{query: "商品降价了能申请保价吗", wantSlug: "price-protection"},
	}

	var recallAt3, rrSum float64
	for _, tc := range inScopeCases {
		fused := evalOfflineStage1(tc.query, corpus, 8)
		res := reranker.RerankDetailed(t.Context(), tc.query, fused, 6)
		ranked := fused
		if res.Outcome == RerankOutcomeOK || res.Outcome == RerankOutcomeThresholdDegraded || res.Outcome == RerankOutcomeFallbackTop1 {
			ranked = res.Hits
		}
		finalHits := applyAuthorityAndDiversity(ranked, 3, defaultMMRLambda)
		finalHits = mergeAdjacentHits(finalHits, defaultMergedHitMaxRunes)

		rankPos := 0
		for idx, h := range finalHits {
			if h.Slug == tc.wantSlug {
				rankPos = idx + 1
				break
			}
		}
		if rankPos == 0 {
			t.Errorf("in-scope query %q missed expected slug %s in top 3: %+v", tc.query, tc.wantSlug, finalHits)
			continue
		}
		recallAt3++
		rrSum += 1.0 / float64(rankPos)
	}

	recallRate := recallAt3 / float64(len(inScopeCases))
	mrr := rrSum / float64(len(inScopeCases))
	if recallRate < 0.90 || mrr < 0.85 {
		t.Fatalf("offline RAG eval below target: Recall@3=%.2f MRR=%.2f", recallRate, mrr)
	}

	outOfScopeQueries := []string{
		"你们支持比特币支付吗",
		"推荐几家附近的火锅店",
		"客服主管私人微信是多少",
	}
	abstained := 0
	for _, q := range outOfScopeQueries {
		fused := evalOfflineStage1(q, corpus, 8)
		if len(fused) == 0 {
			abstained++
			continue
		}
		res := reranker.RerankDetailed(t.Context(), q, fused, 3)
		if res.Outcome == RerankOutcomeAllBelowThreshold && len(res.Hits) == 0 {
			abstained++
		} else {
			t.Errorf("out-of-scope query %q failed to abstain: outcome=%s hits=%d", q, res.Outcome, len(res.Hits))
		}
	}
	if abstained != len(outOfScopeQueries) {
		t.Fatalf("expected 100%% out-of-scope abstention, got %d/%d", abstained, len(outOfScopeQueries))
	}
}

func evalOfflineStage1(query string, corpus []indexedEvalChunk, topK int) []SearchHit {
	qVec := localSemanticVector(query)
	terms := extractSearchTerms(query)

	var lexHits, vecHits []SearchHit
	for _, c := range corpus {
		haystack := strings.ToLower(c.hit.Title + "\n" + c.hit.Content)
		matches := 0
		for _, term := range terms {
			if strings.Contains(haystack, term) {
				matches++
			}
		}
		if len(terms) > 0 && matches > 0 {
			lexScore := (float64(matches) / float64(len(terms))) * 12.0
			if lexScore >= 2.0 {
				h := c.hit
				h.Score = lexScore
				h.MatchType = "keyword"
				lexHits = append(lexHits, h)
			}
		}
		sim := cosineFloat32(qVec.Slice(), c.vec.Slice())
		if sim >= 0.40 {
			h := c.hit
			h.Score = sim
			h.MatchType = "semantic"
			vecHits = append(vecHits, h)
		}
	}

	slices.SortFunc(lexHits, func(a, b SearchHit) int { return cmp.Compare(b.Score, a.Score) })
	slices.SortFunc(vecHits, func(a, b SearchHit) int { return cmp.Compare(b.Score, a.Score) })
	return fuseRRF(lexHits, vecHits, topK)
}

func cosineFloat32(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range min(len(a), len(b)) {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func scoreOfflineRerankPair(query, doc string) float64 {
	topicSignals := [][]string{
		{"买贵", "保价", "补差", "差价", "降价"},
		{"发票", "专票", "普票", "税号", "抬头", "重开"},
		{"破损", "碎了", "少件", "漏发", "理赔", "补发"},
		{"退货", "运费", "运费险", "邮费"},
		{"退款", "500", "审批", "到账"},
	}
	qLower := strings.ToLower(query)
	dLower := strings.ToLower(doc)
	best := 0.04
	for _, group := range topicSignals {
		qHits, dHits := 0, 0
		for _, kw := range group {
			if strings.Contains(qLower, kw) {
				qHits++
			}
			if strings.Contains(dLower, kw) {
				dHits++
			}
		}
		if qHits > 0 && dHits > 0 {
			score := min(0.45+0.15*float64(min(qHits, 2))+0.10*float64(min(dHits, 2)), 0.96)
			if score > best {
				best = score
			}
		}
	}
	return best
}

var (
	evalDBMigrateOnce sync.Once
	evalDBMigrateErr  error
)

// TestSearchScopedPostgresHNSWAndRerankAbstention verifies real PostgreSQL + pgvector 0.8.4
// filtered HNSW search inside read-only ef_search/iterative_scan transactions as well as
// hard AllBelowThreshold abstention (preventing bigram fallback leakage into antiHallucinationNotice).
func TestSearchScopedPostgresHNSWAndRerankAbstention(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	if conn, dialErr := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond); dialErr != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, dialErr)
		}
		t.Skipf("PostgreSQL unavailable at %s: %v", pgAddr, dialErr)
	} else {
		_ = conn.Close()
	}

	evalDBMigrateOnce.Do(func() {
		evalDBMigrateErr = internaldb.Migrate(cfg.DatabaseURL())
	})
	if evalDBMigrateErr != nil {
		t.Fatalf("internaldb.Migrate: %v", evalDBMigrateErr)
	}

	pool, err := pgxpool.New(t.Context(), cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	queries := sqlc.New(pool)
	wsSlug := "rag-hnsw-eval-" + uuid.NewString()[:8]
	ws, err := queries.UpsertWorkspace(t.Context(), sqlc.UpsertWorkspaceParams{
		Slug: wsSlug,
		Name: "RAG HNSW Eval Workspace",
	})
	if err != nil {
		t.Fatalf("UpsertWorkspace: %v", err)
	}
	wsID := uuid.UUID(ws.ID.Bytes)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM workspaces WHERE id = $1", ws.ID)
	})

	svc := NewService(pool, queries, nil)
	if _, err := svc.upsertDocInternal(t.Context(), wsID, "test", "eval", UpsertDocumentInput{
		Title:    "电子增值税专用发票重开规范",
		Slug:     "vat-invoice-reissue",
		Category: "Invoices",
		DocKind:  DocKindRule,
		Content:  "增值税专用发票若税号填写错误，应在收货后作废原发票并重新提交正确抬头与税号开具。",
	}); err != nil {
		t.Fatalf("seed invoice doc: %v", err)
	}
	if _, err := svc.upsertDocInternal(t.Context(), wsID, "test", "eval", UpsertDocumentInput{
		Title:    "黑金会员休息室权益说明",
		Slug:     "vip-lounge",
		Category: "VIP Lounge",
		DocKind:  DocKindDocument,
		Content:  "黑金会员线下门店休息室提供免费现磨咖啡及专属顾问接待服务。",
	}); err != nil {
		t.Fatalf("seed vip doc: %v", err)
	}

	// 1. Scoped HNSW + BM25 search inside read-only ef_search + iterative_scan transaction.
	hits, err := svc.SearchScoped(t.Context(), wsID, "专票税号填错了怎么重开", 4, []string{"Invoices"})
	if err != nil {
		t.Fatalf("SearchScoped PG HNSW: %v", err)
	}
	if len(hits) == 0 {
		t.Fatalf("expected at least 1 hit in Invoices scope")
	}
	for _, h := range hits {
		if h.Category != "Invoices" {
			t.Fatalf("scoped retrieval leaked out-of-scope category %q", h.Category)
		}
	}

	// 2. Attach reranker that rejects all candidates (< 0.15) and confirm SearchScoped abstains
	// without falling back to RRF or bigram scan, causing RegisterProviders to emit antiHallucinationNotice.
	rejectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Documents []string `json:"documents"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		results := make([]map[string]any, len(req.Documents))
		for i := range req.Documents {
			results[i] = map[string]any{"index": i, "relevance_score": 0.05}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer rejectSrv.Close()
	svc.SetReranker(NewReranker(rejectSrv.URL, "test", "BAAI/bge-reranker-v2-m3"))

	abstainHits, err := svc.SearchScoped(t.Context(), wsID, "专票税号之外的比特币支付规则", 4, nil)
	if err != nil {
		t.Fatalf("SearchScoped with rejecting reranker: %v", err)
	}
	if len(abstainHits) != 0 {
		t.Fatalf("expected 0 hits when reranker returns AllBelowThreshold (must not fall back to RRF/bigram), got %+v", abstainHits)
	}

	llm := &captureSystemPromptLLM{reply: "暂无法确认，为您转接人工客服。"}
	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{Primary: llm})
	if err != nil {
		t.Fatal(err)
	}
	eng := assistant.NewEngine(router, nil)
	RegisterProviders(eng, svc, wsID)

	for _, sErr := range eng.RunStream(t.Context(), assistant.RunInput{
		WorkspaceID:    wsID,
		ConversationID: uuid.New(),
		UserMessage:    "专票之外的比特币支付怎么优惠？",
	}) {
		if sErr != nil {
			t.Fatalf("RunStream: %v", sErr)
		}
	}
	if !strings.Contains(llm.capturedText, antiHallucinationNotice) {
		t.Fatalf("expected RegisterProviders to inject antiHallucinationNotice when reranker rejects all hits, got:\n%s", llm.capturedText)
	}
}

type captureSystemPromptLLM struct {
	reply        string
	capturedText string
}

func (c *captureSystemPromptLLM) Name() string                     { return "capture-stub" }
func (c *captureSystemPromptLLM) Capabilities() model.Capabilities { return model.Capabilities{} }
func (c *captureSystemPromptLLM) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	var sb strings.Builder
	if req != nil && req.Config != nil && req.Config.SystemInstruction != nil {
		for _, part := range req.Config.SystemInstruction.Parts {
			sb.WriteString(part.Text)
			sb.WriteByte('\n')
		}
	}
	if req != nil {
		for _, content := range req.Contents {
			for _, part := range content.Parts {
				sb.WriteString(part.Text)
				sb.WriteByte('\n')
			}
		}
	}
	c.capturedText = sb.String()
	return func(yield func(*model.LLMResponse, error) bool) {
		yield(&model.LLMResponse{
			Content:      genai.NewContentFromText(c.reply, genai.RoleModel),
			TurnComplete: true,
		}, nil)
	}
}
