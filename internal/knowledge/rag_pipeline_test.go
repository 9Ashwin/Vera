package knowledge

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func buildMinimalValidPDF(lines []string) []byte {
	var stream strings.Builder
	stream.WriteString("BT\n/F1 12 Tf\n72 720 Td\n")
	for i, l := range lines {
		if i > 0 {
			stream.WriteString("0 -18 Td\n")
		}
		escaped := strings.NewReplacer("\\", "\\\\", "(", "\\(", ")", "\\)").Replace(l)
		fmt.Fprintf(&stream, "(%s) Tj\n", escaped)
	}
	stream.WriteString("ET\n")
	content := stream.String()

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 6)

	writeObj := func(num int, body string) {
		offsets[num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))

	xrefOffset := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset)
	return buf.Bytes()
}

func buildMinimalDOCX(paragraphs []string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var docXML strings.Builder
	docXML.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	docXML.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		fmt.Fprintf(&docXML, `<w:p><w:r><w:t>%s</w:t></w:r></w:p>`, p)
	}
	docXML.WriteString(`</w:body></w:document>`)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte(docXML.String()))
	_ = zw.Close()
	return buf.Bytes()
}

func buildMinimalXLSX(rows [][]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	var shared []string
	indexOf := map[string]int{}
	for _, row := range rows {
		for _, cell := range row {
			if _, ok := indexOf[cell]; !ok {
				indexOf[cell] = len(shared)
				shared = append(shared, cell)
			}
		}
	}

	var sst strings.Builder
	sst.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	fmt.Fprintf(&sst, `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="%d" uniqueCount="%d">`, len(shared), len(shared))
	for _, s := range shared {
		fmt.Fprintf(&sst, `<si><t>%s</t></si>`, s)
	}
	sst.WriteString(`</sst>`)
	sw, _ := zw.Create("xl/sharedStrings.xml")
	_, _ = sw.Write([]byte(sst.String()))

	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for rIdx, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, rIdx+1)
		for cIdx, cell := range row {
			col := string(rune('A' + cIdx))
			fmt.Fprintf(&sheet, `<c r="%s%d" t="s"><v>%d</v></c>`, col, rIdx+1, indexOf[cell])
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	shw, _ := zw.Create("xl/worksheets/sheet1.xml")
	_, _ = shw.Write([]byte(sheet.String()))
	_ = zw.Close()
	return buf.Bytes()
}

func TestParseRealUploadedFormats_PDF_DOCX_XLSX_CSV_MD(t *testing.T) {
	t.Run("PDF", func(t *testing.T) {
		raw := buildMinimalValidPDF([]string{
			"Warranty Handbook 2026",
			"Electronics include a 12 month hardware warranty.",
			"Submit claims within 48 hours of delivery.",
		})
		doc, err := ParseUploadedFile("warranty-handbook.pdf", raw)
		if err != nil {
			t.Fatalf("ParseUploadedFile PDF: %v", err)
		}
		if doc.FileType != "pdf" || !strings.Contains(doc.Content, "12 month hardware warranty") {
			t.Fatalf("unexpected PDF parsed output: %+v", doc)
		}
		if _, err := exec.LookPath("pdftotext"); err == nil && !strings.Contains(doc.Content, "\n") {
			t.Fatalf("expected poppler PDF parser to preserve line breaks, got %q", doc.Content)
		}
	})

	t.Run("PDFGarbledGuard", func(t *testing.T) {
		garbled := "9HUD\x03÷\x0b9\x03\x15\x13\x15\x19\x03„®ïŒ\x1b —_2\x1e„®U(÷\x0b:œ—+iFX"
		if !isLikelyGarbledPDFText(garbled) {
			t.Fatalf("expected garbled CIDFont output to be rejected")
		}
		if isLikelyGarbledPDFText("Vera 旗舰店 2026 会员专属售后手册\n黑金会员享受 24 个月超长质保。") {
			t.Fatalf("expected clean Chinese PDF text to pass guard")
		}
		if isLikelyGarbledPDFText("Vera Global 2026 Return & Warranty Manual (14 days).") {
			t.Fatalf("expected clean English PDF text to pass guard")
		}
	})

	t.Run("RealSampleBilingualPDF", func(t *testing.T) {
		if _, err := exec.LookPath("pdftotext"); err != nil {
			t.Skip("pdftotext (poppler) not installed; skipping real CJK Identity-H PDF regression")
		}
		raw, err := os.ReadFile("../../examples/knowledge/vera-aftersales-guide.pdf")
		if err != nil {
			t.Fatalf("read sample PDF: %v", err)
		}
		doc, err := ParseUploadedFile("vera-aftersales-guide.pdf", raw)
		if err != nil {
			t.Fatalf("ParseUploadedFile sample CJK/EN PDF: %v", err)
		}
		if !strings.Contains(doc.Content, "24 个月官方硬件质保") || !strings.Contains(doc.Content, "Electronic VAT invoices") {
			t.Fatalf("expected bilingual CJK+EN content from sample PDF, got:\n%s", doc.Content)
		}
	})

	t.Run("DOCX", func(t *testing.T) {
		raw := buildMinimalDOCX([]string{
			"会员价保补差细则",
			"签收后 7 天内同款降价可申请价保补差，50 元以内自动到账。",
		})
		doc, err := ParseUploadedFile("price-protection.docx", raw)
		if err != nil {
			t.Fatalf("ParseUploadedFile DOCX: %v", err)
		}
		if doc.FileType != "docx" || !strings.Contains(doc.Content, "价保补差") {
			t.Fatalf("unexpected DOCX parsed output: %+v", doc)
		}
	})

	t.Run("XLSX", func(t *testing.T) {
		raw := buildMinimalXLSX([][]string{
			{"问题", "标准答复"},
			{"电子发票多久开出", "确认收货后 3 个工作日内发送至预留邮箱"},
		})
		doc, err := ParseUploadedFile("faq-sheet.xlsx", raw)
		if err != nil {
			t.Fatalf("ParseUploadedFile XLSX: %v", err)
		}
		if doc.FileType != "xlsx" || !strings.Contains(doc.Content, "电子发票多久开出") {
			t.Fatalf("unexpected XLSX parsed output: %+v", doc)
		}
	})

	t.Run("MD", func(t *testing.T) {
		doc, err := ParseUploadedFile("returns.md", []byte("# Return Guide\n\n7-day no-reason returns."))
		if err != nil {
			t.Fatalf("ParseUploadedFile MD: %v", err)
		}
		if doc.FileType != "markdown" || !strings.Contains(doc.Content, "7-day no-reason") {
			t.Fatalf("unexpected MD parsed output: %+v", doc)
		}
	})
}

func TestEmbedderRedisCacheAvoidsDuplicateHTTPCalls(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		vec := make([]float32, 8)
		vec[0] = 0.8
		vec[1] = 0.6
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"embedding": vec}},
		})
	}))
	defer srv.Close()

	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6380"})
	defer rdb.Close()
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		t.Skipf("local redis unavailable: %v", err)
	}

	emb := NewEmbedder(srv.URL, "test-key", "test-embed-model-"+uuid.NewString()[:8])
	emb.SetCache(rdb)

	query := "unique-cache-probe-" + uuid.NewString()
	v1 := emb.Embed(context.Background(), query)
	v2 := emb.Embed(context.Background(), query)

	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 remote HTTP call with Redis cache, got %d", calls.Load())
	}
	if len(v1.Slice()) != embeddingDims || v1.Slice()[0] != v2.Slice()[0] {
		t.Fatalf("cached embedding vector mismatch")
	}
}

func TestRerankerReordersAndFallsBackOnError(t *testing.T) {
	candidates := []SearchHit{
		{ChunkID: uuid.New(), Title: "Doc A", Content: "general info", Score: 8.5, MatchType: "hybrid"},
		{ChunkID: uuid.New(), Title: "Doc B", Content: "exact price protection rule", Score: 5.0, MatchType: "semantic"},
		{ChunkID: uuid.New(), Title: "Doc C", Content: "unrelated", Score: 4.0, MatchType: "keyword"},
	}

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"index": 1, "relevance_score": 0.96},
				{"index": 0, "relevance_score": 0.42},
			},
		})
	}))
	defer okSrv.Close()

	rr := NewReranker(okSrv.URL, "test-key", "BAAI/bge-reranker-v2-m3")
	reranked, ok := rr.Rerank(context.Background(), "买贵了退差价", candidates, 2)
	if !ok || len(reranked) != 2 {
		t.Fatalf("expected rerank success with 2 hits, got ok=%v len=%d", ok, len(reranked))
	}
	if reranked[0].Title != "Doc B" || reranked[0].MatchType != "reranked" {
		t.Fatalf("expected Doc B ranked first as reranked, got %+v", reranked[0])
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	rrFail := NewReranker(errSrv.URL, "test-key", "BAAI/bge-reranker-v2-m3")
	if _, ok := rrFail.Rerank(context.Background(), "test", candidates, 2); ok {
		t.Fatalf("expected rerank failure to return ok=false for graceful RRF fallback")
	}
}

func TestChunkMarkdownWithBreadcrumbsAndOverlap(t *testing.T) {
	p1 := strings.Repeat("这是第一段七天无理由退换货适用范围的详细条款说明。", 12)
	p2 := strings.Repeat("这是第二段关于商品完好与防伪标签要求的详细条款说明。", 12)
	p3 := strings.Repeat("这是第三段关于超期质量问题转人工核验凭证的详细说明。", 12)
	doc := "## 适用范围\n\n" + p1 + "\n\n" + p2 + "\n\n" + p3
	chunks := chunkMarkdownWithBreadcrumbs("售后政策手册", doc)
	if len(chunks) < 2 {
		t.Fatalf("expected >= 2 chunks for long section, got %d", len(chunks))
	}
	if !strings.HasPrefix(chunks[0], "[售后政策手册]") || !strings.Contains(chunks[0], "适用范围") {
		t.Fatalf("expected title breadcrumb and heading on chunk 0, got %q", chunks[0][:min(60, len(chunks[0]))])
	}
	if !strings.HasPrefix(chunks[1], "[售后政策手册 > 适用范围]") {
		t.Fatalf("expected parent section breadcrumb preserved on continuation chunk 1, got %q", chunks[1][:min(60, len(chunks[1]))])
	}
}

func TestFormatRetrievedPoliciesAndFollowUpDisambiguation(t *testing.T) {
	formatted := FormatRetrievedPolicies([]RetrievedPolicy{
		{
			SourceName:      "Refund Redline",
			SourceLink:      "/desk/knowledge/refund-redline",
			DocKind:         DocKindRule,
			ApplicableScope: "Orders > 500 RMB",
			LinkedTools:     []string{"query_order", "create_refund"},
			VersionNo:       2,
			Text:            "Escalate high-value refunds to human approval.",
		},
		{SourceName: "Return Policy", SourceLink: "/desk/knowledge/return", DocKind: DocKindDocument, Text: "7-day return window"},
	})
	if !strings.Contains(formatted, "<mandatory_rule") || !strings.Contains(formatted, `version="v2"`) || !strings.Contains(formatted, `scope="Orders > 500 RMB"`) || !strings.Contains(formatted, `tools="query_order,create_refund"`) {
		t.Fatalf("expected mandatory_rule tag with CARE/AIDE metadata, got:\n%s", formatted)
	}
	if strings.Index(formatted, "<mandatory_rule") > strings.Index(formatted, "<retrieved_policy") {
		t.Fatalf("expected mandatory_rule emitted ahead of retrieved_policy, got:\n%s", formatted)
	}
	if !strings.Contains(formatted, "<retrieved_policy") || !strings.Contains(formatted, "</retrieved_policy>") {
		t.Fatalf("expected XML structural framing around retrieved policies, got:\n%s", formatted)
	}

	enriched := DisambiguateFollowUpQuery("那这个能退吗？", "我刚签收了订单 ORD-10086 的降噪耳机")
	if !strings.Contains(enriched, "ORD-10086") || !strings.Contains(enriched, "那这个能退吗") {
		t.Fatalf("expected follow-up query to carry prior context, got %q", enriched)
	}

	standalone := "Can you explain the exact corporate VAT invoice issuance window and required billing details for electronics?"
	if got := DisambiguateFollowUpQuery(standalone, "previous unrelated order"); got != standalone {
		t.Fatalf("expected long standalone query to remain untouched, got %q", got)
	}
}

func TestSelectMMRDeduplicatesAndPreservesComplement(t *testing.T) {
	hits := []SearchHit{
		{
			ChunkID: uuid.New(),
			DocID:   uuid.New(),
			Title:   "7天无理由退货政策",
			Content: "自签收次日起7天内商品完好可申请无理由退货，运费由买家承担或使用退货包运费。",
			Score:   9.8,
		},
		{
			ChunkID: uuid.New(),
			DocID:   uuid.New(),
			Title:   "7天无理由退货政策",
			Content: "自签收次日起7天内商品完好可申请无理由退货，运费由买家承担（含退货包运费服务）。",
			Score:   9.5,
		},
		{
			ChunkID: uuid.New(),
			DocID:   uuid.New(),
			Title:   "企业增值税发票开具时效",
			Content: "确认收货后3个工作日内系统自动开具电子增值税普通发票并发送至下单邮箱。",
			Score:   8.0,
		},
	}

	selected := SelectMMR(hits, 2, 0.7)
	if len(selected) != 2 {
		t.Fatalf("expected 2 MMR hits, got %d", len(selected))
	}
	if selected[0].ChunkID != hits[0].ChunkID {
		t.Fatalf("first MMR hit should be top relevance, got %s", selected[0].Title)
	}
	if selected[1].Title != "企业增值税发票开具时效" {
		t.Fatalf("second MMR hit should favor complementary topic over near-duplicate chunk, got %q", selected[1].Title)
	}
}

func TestBuildIndexChunksFAQQuestionOnlyAndCategoryScope(t *testing.T) {
	chunks := buildIndexChunks(
		"7天无理由退货由谁承担运费？",
		"这是很长的答案正文：若购买时含运费险则由保险公司赔付首重，其余场景按平台规则计算。",
		"faq",
		[]string{"退货运费谁出", "无理由退货包邮吗"},
		[]string{"运费险", "邮费赔付"},
		"国内商城实物订单",
	)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 question-only FAQ chunk, got %d", len(chunks))
	}
	if !strings.Contains(chunks[0], "Standard Question: 7天无理由退货由谁承担运费？") || !strings.Contains(chunks[0], "退货运费谁出") {
		t.Fatalf("expected standard & similar questions in FAQ chunk, got %q", chunks[0])
	}
	if !strings.Contains(chunks[0], "Aliases: 运费险, 邮费赔付") || !strings.Contains(chunks[0], "Scope: 国内商城实物订单") {
		t.Fatalf("expected AIDE aliases and scope in FAQ index chunk, got %q", chunks[0])
	}
	if strings.Contains(chunks[0], "这是很长的答案正文") {
		t.Fatalf("FAQ index chunk must stay question-only without answer noise, got %q", chunks[0])
	}

	hydrated := formatHydratedFAQ("7天无理由退货由谁承担运费？", "按官方运费规则赔付。")
	if !strings.Contains(hydrated, "Standard Question:") || !strings.Contains(hydrated, "Answer:\n按官方运费规则赔付。") {
		t.Fatalf("unexpected hydrated FAQ format: %q", hydrated)
	}

	// Category scoping rules for agentic tools
	cats, err := resolveToolCategories([]string{"Returns & Refunds", "Claims & Replacements"}, "")
	if err != nil || len(cats) != 2 {
		t.Fatalf("expected profile categories returned, got %v, err=%v", cats, err)
	}
	if _, err := resolveToolCategories([]string{"Returns & Refunds"}, "VIP Lounge"); err == nil {
		t.Fatal("expected error when requested category escapes profile scope")
	}
}

type mockScopedRetriever struct {
	calledScoped bool
	lastCats     []string
}

func (m *mockScopedRetriever) Search(_ context.Context, _ uuid.UUID, _ string, _ int) ([]SearchHit, error) {
	return nil, nil
}

func (m *mockScopedRetriever) SearchScoped(_ context.Context, _ uuid.UUID, _ string, _ int, categories []string) ([]SearchHit, error) {
	m.calledScoped = true
	m.lastCats = categories
	return []SearchHit{
		{
			ChunkID: uuid.New(),
			DocID:   uuid.New(),
			Title:   "Damaged Item Claim",
			Slug:    "damaged-claim",
			Content: "48h report window.",
			Score:   9.0,
		},
	}, nil
}

func TestScopedRAGContextProviderReadsTurnContext(t *testing.T) {
	llm := &kbTestStubLLM{answer: "Damaged items can be claimed within 48 hours."}
	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{Primary: llm})
	if err != nil {
		t.Fatal(err)
	}
	eng := assistant.NewEngine(router, nil)
	ret := &mockScopedRetriever{}
	wsID := uuid.New()
	RegisterProviders(eng, ret, wsID)

	var sawCitations bool
	for ev, sErr := range eng.RunStream(context.Background(), assistant.RunInput{
		WorkspaceID:    wsID,
		ConversationID: uuid.New(),
		KBCategories:   []string{"Claims & Replacements"},
		UserMessage:    "damaged item",
	}) {
		if sErr != nil {
			t.Fatalf("RunStream error: %v", sErr)
		}
		if ev.Type == "CUSTOM" && ev.Name == "CITATIONS" {
			sawCitations = true
		}
	}

	if !ret.calledScoped || len(ret.lastCats) != 1 || ret.lastCats[0] != "Claims & Replacements" {
		t.Fatalf("expected RAG ContextProvider to forward KBCategories into SearchScoped, got %+v", ret)
	}
	if !sawCitations {
		t.Fatal("expected CITATIONS event emitted by scoped RAG ContextProvider")
	}
}

type kbTestStubLLM struct {
	answer string
}

func (s *kbTestStubLLM) Name() string { return "kb-stub" }
func (s *kbTestStubLLM) Capabilities() model.Capabilities {
	return model.Capabilities{}
}
func (s *kbTestStubLLM) GenerateContent(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		yield(&model.LLMResponse{
			Content:      genai.NewContentFromText(s.answer, genai.RoleModel),
			TurnComplete: true,
		}, nil)
	}
}

func TestAuthorityHierarchyAndRuleChunkIndexing(t *testing.T) {
	ruleChunks := buildIndexChunks(
		"高客单赔付红线",
		"严禁未经审批承诺现金赔付。",
		DocKindRule,
		nil,
		[]string{"赔付红线", "高额补偿"},
		"全站实付超过 500 元订单",
	)
	if len(ruleChunks) != 1 || !strings.Contains(ruleChunks[0], "Aliases: 赔付红线, 高额补偿") || !strings.Contains(ruleChunks[0], "Scope: 全站实付超过 500 元订单") {
		t.Fatalf("expected AIDE aliases & scope injected into rule chunk, got %+v", ruleChunks)
	}

	hits := []SearchHit{
		{ChunkID: uuid.New(), DocID: uuid.New(), DocKind: DocKindDocument, Title: "常规退货流程", Content: "支持 7 天退货", Score: 9.8},
		{ChunkID: uuid.New(), DocID: uuid.New(), DocKind: DocKindFAQ, Title: "运费谁承担", Content: "含运费险赔付首重", Score: 9.2},
		{ChunkID: uuid.New(), DocID: uuid.New(), DocKind: DocKindRule, Title: "退款审批红线", Content: "超过 500 元必须人工审批", Score: 6.1},
	}
	ranked := applyAuthorityAndDiversity(hits, 2, defaultMMRLambda)
	if len(ranked) != 2 || ranked[0].DocKind != DocKindRule || ranked[0].Title != "退款审批红线" {
		t.Fatalf("expected mandatory rule promoted first despite lower raw score, got %+v", ranked)
	}
}
