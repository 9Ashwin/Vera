package knowledge

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestPreviewChunksStructure(t *testing.T) {
	t.Parallel()

	title := "售后政策手册"
	content := "# 退货规则\n\n七天无理由退货需要商品完好，不影响二次销售。\n\n## 运费说明\n\n退货运费由买家承担，运费险可赔付首重。"
	wantRaw := buildIndexChunks(title, content, DocKindDocument, nil, nil, "")
	chunks := PreviewChunks(title, content, DocKindDocument, "")
	if len(chunks) != len(wantRaw) || len(chunks) == 0 {
		t.Fatalf("structure chunks = %d, want %d (>0)", len(chunks), len(wantRaw))
	}
	for i, chunk := range chunks {
		if chunk.Index != i {
			t.Errorf("chunk[%d].Index = %d, want %d", i, chunk.Index, i)
		}
		if chunk.Title != title {
			t.Errorf("chunk[%d].Title = %q, want %q", i, chunk.Title, title)
		}
		if chunk.Content != wantRaw[i] {
			t.Errorf("chunk[%d].Content differs from buildIndexChunks output", i)
		}
		if chunk.RuneCount != utf8.RuneCountInString(chunk.Content) {
			t.Errorf("chunk[%d].RuneCount = %d, want %d", i, chunk.RuneCount, utf8.RuneCountInString(chunk.Content))
		}
		if want := approximateTokens(chunk.Content); chunk.ApproxTokens != want {
			t.Errorf("chunk[%d].ApproxTokens = %d, want %d", i, chunk.ApproxTokens, want)
		}
		if chunk.ApproxTokens <= 0 {
			t.Errorf("chunk[%d].ApproxTokens must be positive", i)
		}
		if !strings.Contains(chunk.Content, title) {
			t.Errorf("chunk[%d] should carry title breadcrumb, got %q", i, chunk.Content)
		}
	}
}

func TestPreviewChunksStructureFAQAndModeFallback(t *testing.T) {
	t.Parallel()

	faq := PreviewChunks("拆封耳机可以退货吗", "请参考退货规则。", DocKindFAQ, "unknown-mode")
	if len(faq) == 0 {
		t.Fatal("expected at least one FAQ chunk")
	}
	if !strings.Contains(faq[0].Content, "Standard Question: 拆封耳机可以退货吗") {
		t.Errorf("FAQ chunk = %q, want Standard Question prefix", faq[0].Content)
	}
	if got := NormalizeChunkMode(" FIXED "); got != "fixed" {
		t.Errorf("NormalizeChunkMode(FIXED) = %q, want fixed", got)
	}
	if got := NormalizeChunkMode(""); got != "structure" {
		t.Errorf("NormalizeChunkMode(empty) = %q, want structure", got)
	}
}

func TestPreviewChunksFixedWindowAndOverlap(t *testing.T) {
	t.Parallel()

	content := strings.Repeat("测", 1000)
	chunks := PreviewChunks("固定窗口", content, DocKindDocument, "fixed")
	if len(chunks) != 3 {
		t.Fatalf("fixed chunks = %d, want 3", len(chunks))
	}
	wantSizes := []int{400, 400, 360}
	runeContent := []rune(content)
	for i, chunk := range chunks {
		if chunk.Index != i {
			t.Errorf("chunk[%d].Index = %d, want %d", i, chunk.Index, i)
		}
		if chunk.RuneCount != wantSizes[i] {
			t.Errorf("chunk[%d].RuneCount = %d, want %d", i, chunk.RuneCount, wantSizes[i])
		}
		if chunk.Title != "固定窗口" {
			t.Errorf("chunk[%d].Title = %q", i, chunk.Title)
		}
		if chunk.ApproxTokens != chunk.RuneCount {
			t.Errorf("chunk[%d].ApproxTokens = %d, want %d for CJK text", i, chunk.ApproxTokens, chunk.RuneCount)
		}
	}
	if got, want := chunks[0].Content, string(runeContent[:400]); got != want {
		t.Error("chunk[0] content mismatch")
	}
	if got, want := chunks[1].Content, string(runeContent[320:720]); got != want {
		t.Error("chunk[1] content mismatch")
	}
	if got, want := chunks[2].Content, string(runeContent[640:1000]); got != want {
		t.Error("chunk[2] content mismatch")
	}
	firstRunes := []rune(chunks[0].Content)
	secondRunes := []rune(chunks[1].Content)
	if string(secondRunes[:80]) != string(firstRunes[320:400]) {
		t.Error("chunk[1] should start with the last 80 runes of chunk[0]")
	}
	thirdRunes := []rune(chunks[2].Content)
	if string(thirdRunes[:80]) != string(secondRunes[320:400]) {
		t.Error("chunk[2] should start with the last 80 runes of chunk[1]")
	}
}

func TestPreviewChunksFixedUTF8Safe(t *testing.T) {
	t.Parallel()

	content := strings.Repeat("退货😀 policy 规则 ", 120)
	if utf8.RuneCountInString(content) <= fixedChunkWindowRunes {
		t.Fatalf("test content too short: %d runes", utf8.RuneCountInString(content))
	}
	chunks := PreviewChunks("UTF-8", content, DocKindDocument, "fixed")
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	for i, chunk := range chunks {
		if !utf8.ValidString(chunk.Content) {
			t.Errorf("chunk[%d] is not valid UTF-8", i)
		}
		if strings.ContainsRune(chunk.Content, utf8.RuneError) {
			t.Errorf("chunk[%d] contains replacement rune", i)
		}
		if chunk.RuneCount != utf8.RuneCountInString(chunk.Content) {
			t.Errorf("chunk[%d].RuneCount = %d, want %d", i, chunk.RuneCount, utf8.RuneCountInString(chunk.Content))
		}
		if chunk.RuneCount > fixedChunkWindowRunes {
			t.Errorf("chunk[%d].RuneCount = %d, want <= %d", i, chunk.RuneCount, fixedChunkWindowRunes)
		}
	}
}

func TestPreviewChunksEmptyContent(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"structure", "fixed", ""} {
		for _, content := range []string{"", "   \n\t  "} {
			chunks := PreviewChunks("空文档", content, DocKindDocument, mode)
			if chunks == nil {
				t.Errorf("mode=%q content=%q returned nil slice, want empty slice", mode, content)
			}
			if len(chunks) != 0 {
				t.Errorf("mode=%q content=%q returned %d chunks, want 0", mode, content, len(chunks))
			}
		}
	}
}

func TestApproximateTokens(t *testing.T) {
	t.Parallel()

	cases := []struct {
		text string
		want int
	}{
		{"", 0},
		{"a", 1},
		{"hell", 1},
		{"hello", 2},
		{"hello world", 3},
		{"你好", 2},
		{"你好hello", 4},
		{"，。", 2},
		{"中文abc", 3},
	}
	for _, tc := range cases {
		if got := approximateTokens(tc.text); got != tc.want {
			t.Errorf("approximateTokens(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

func TestSearchLabEmptyQueryAndNormalization(t *testing.T) {
	t.Parallel()

	svc := NewService(nil, nil, nil, NewEmbedder("", "", ""))
	ws := uuid.New()
	cases := []struct {
		name      string
		query     string
		topK      int
		category  string
		wantQuery string
		wantTopK  int
		wantCat   string
	}{
		{name: "empty query", query: "   ", topK: 5, category: "returns", wantQuery: "", wantTopK: 5, wantCat: "returns"},
		{name: "default topk", query: "退货政策", topK: 0, wantQuery: "退货政策", wantTopK: 5},
		{name: "negative topk", query: "退货政策", topK: -3, wantQuery: "退货政策", wantTopK: 5},
		{name: "clamp topk", query: "退货政策", topK: 99, category: "  returns  ", wantQuery: "退货政策", wantTopK: 10, wantCat: "returns"},
		{name: "keep topk", query: "  退货  ", topK: 3, category: "   ", wantQuery: "退货", wantTopK: 3, wantCat: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := svc.SearchLab(context.Background(), ws, tc.query, tc.topK, tc.category)
			if err != nil {
				t.Fatalf("SearchLab error: %v", err)
			}
			if res.Query != tc.wantQuery {
				t.Errorf("Query = %q, want %q", res.Query, tc.wantQuery)
			}
			if res.TopK != tc.wantTopK {
				t.Errorf("TopK = %d, want %d", res.TopK, tc.wantTopK)
			}
			if res.Category != tc.wantCat {
				t.Errorf("Category = %q, want %q", res.Category, tc.wantCat)
			}
			if res.Keyword == nil || res.Vector == nil || res.Hybrid == nil {
				t.Error("Keyword/Vector/Hybrid must be non-nil slices")
			}
			if len(res.Keyword) != 0 || len(res.Vector) != 0 || len(res.Hybrid) != 0 {
				t.Errorf("expected no hits without a pool, got keyword=%d vector=%d hybrid=%d",
					len(res.Keyword), len(res.Vector), len(res.Hybrid))
			}
			for _, key := range []string{"keyword", "vector", "hybrid"} {
				if _, ok := res.LatencyMS[key]; !ok {
					t.Errorf("LatencyMS missing key %q", key)
				}
			}
		})
	}
}

func TestSearchLabNilWorkspaceAndNilService(t *testing.T) {
	t.Parallel()

	svc := NewService(nil, nil, nil, NewEmbedder("", "", ""))
	res, err := svc.SearchLab(context.Background(), uuid.Nil, "退货", 5, "")
	if err != nil {
		t.Fatalf("SearchLab nil workspace error: %v", err)
	}
	if res.Query != "退货" || res.TopK != 5 {
		t.Errorf("nil workspace result = %+v", res)
	}
	if len(res.Keyword) != 0 || len(res.Vector) != 0 || len(res.Hybrid) != 0 {
		t.Errorf("nil workspace should return no hits")
	}

	var nilSvc *Service
	res, err = nilSvc.SearchLab(context.Background(), uuid.New(), "退货", 5, "")
	if err != nil {
		t.Fatalf("SearchLab nil service error: %v", err)
	}
	if res.Keyword == nil || res.Vector == nil || res.Hybrid == nil || res.LatencyMS == nil {
		t.Errorf("nil service result should still be initialized: %+v", res)
	}
	if len(res.Keyword) != 0 {
		t.Errorf("nil service should return no hits")
	}
}

func TestSearchLabIncludesRetrievalStatus(t *testing.T) {
	t.Parallel()

	svc := NewService(nil, nil, nil, NewEmbedder("", "", ""))
	res, err := svc.SearchLab(context.Background(), uuid.Nil, "", 5, "")
	if err != nil {
		t.Fatalf("SearchLab empty query error: %v", err)
	}
	if res.RetrievalStatus != svc.RetrievalStatus() {
		t.Errorf("RetrievalStatus = %+v, want %+v", res.RetrievalStatus, svc.RetrievalStatus())
	}
	if !res.RetrievalStatus.VectorDegraded || res.RetrievalStatus.RerankEnabled {
		t.Errorf("empty lab result should still report degraded retrieval: %+v", res.RetrievalStatus)
	}

	var nilSvc *Service
	res, err = nilSvc.SearchLab(context.Background(), uuid.New(), "退货", 5, "")
	if err != nil {
		t.Fatalf("nil service SearchLab error: %v", err)
	}
	if res.RetrievalStatus.EmbeddingMode != EmbeddingModeLocalFallback {
		t.Errorf("nil service EmbeddingMode = %q, want %q", res.RetrievalStatus.EmbeddingMode, EmbeddingModeLocalFallback)
	}
}

func TestRetrievalStatusLocalFallback(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		svc  *Service
	}{
		{name: "default service", svc: NewService(nil, nil, nil)},
		{name: "unconfigured embedder", svc: NewService(nil, nil, nil, NewEmbedder("", "", ""))},
		{name: "model without base url", svc: NewService(nil, nil, nil, NewEmbedder("", "key", "BAAI/bge-m3"))},
		{name: "base url without model", svc: NewService(nil, nil, nil, NewEmbedder("https://embed.example/v1", "key", ""))},
		{name: "nil service", svc: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status := tc.svc.RetrievalStatus()
			if status.EmbeddingMode != EmbeddingModeLocalFallback {
				t.Errorf("EmbeddingMode = %q, want %q", status.EmbeddingMode, EmbeddingModeLocalFallback)
			}
			if status.EmbeddingModel != LocalFallbackEmbeddingModel {
				t.Errorf("EmbeddingModel = %q, want %q", status.EmbeddingModel, LocalFallbackEmbeddingModel)
			}
			if !status.VectorEnabled {
				t.Error("VectorEnabled = false, want true (local fallback still produces vectors)")
			}
			if !status.VectorDegraded {
				t.Error("VectorDegraded = false, want true for local fallback")
			}
			if status.RerankEnabled {
				t.Error("RerankEnabled = true, want false")
			}
			if status.RerankModel != "" {
				t.Errorf("RerankModel = %q, want empty", status.RerankModel)
			}
		})
	}
}

func TestRetrievalStatusRemoteAndRerank(t *testing.T) {
	t.Parallel()

	svc := NewService(nil, nil, nil, NewEmbedder("https://embed.example/v1", "key", "BAAI/bge-m3"))
	svc.SetReranker(NewReranker("https://rerank.example/v1", "key", "BAAI/bge-reranker-v2-m3"))
	status := svc.RetrievalStatus()
	if status.EmbeddingMode != EmbeddingModeRemote {
		t.Errorf("EmbeddingMode = %q, want %q", status.EmbeddingMode, EmbeddingModeRemote)
	}
	if status.EmbeddingModel != "BAAI/bge-m3" {
		t.Errorf("EmbeddingModel = %q, want BAAI/bge-m3", status.EmbeddingModel)
	}
	if !status.VectorEnabled || status.VectorDegraded {
		t.Errorf("VectorEnabled = %v, VectorDegraded = %v, want true/false", status.VectorEnabled, status.VectorDegraded)
	}
	if !status.RerankEnabled {
		t.Error("RerankEnabled = false, want true")
	}
	if status.RerankModel != "BAAI/bge-reranker-v2-m3" {
		t.Errorf("RerankModel = %q, want BAAI/bge-reranker-v2-m3", status.RerankModel)
	}

	// A reranker model without a base URL is not enabled and reports no rerank model.
	svcPartial := NewService(nil, nil, nil, NewEmbedder("https://embed.example/v1", "key", "BAAI/bge-m3"))
	svcPartial.SetReranker(NewReranker("", "key", "BAAI/bge-reranker-v2-m3"))
	partial := svcPartial.RetrievalStatus()
	if partial.RerankEnabled {
		t.Error("partially configured reranker should not be enabled")
	}
	if partial.RerankModel != "" {
		t.Errorf("RerankModel = %q, want empty when rerank disabled", partial.RerankModel)
	}
	if partial.VectorDegraded {
		t.Error("remote embedder should not be marked degraded even without rerank")
	}
}

func TestToLabHitsMapsAndTruncates(t *testing.T) {
	t.Parallel()

	docID, chunkID := uuid.New(), uuid.New()
	longContent := strings.Repeat("中", 2500)
	hits := []SearchHit{
		{
			DocID:     docID,
			ChunkID:   chunkID,
			Slug:      "return-policy",
			Title:     "退货政策",
			Category:  "returns",
			DocKind:   DocKindRule,
			Content:   longContent,
			Score:     9.5,
			MatchType: "keyword",
		},
		{DocID: uuid.New(), ChunkID: uuid.New(), Title: "第二篇", Content: "短内容"},
		{DocID: uuid.New(), ChunkID: uuid.New(), Title: "第三篇", Content: "超出 limit"},
	}

	out := toLabHits(hits, 2)
	if len(out) != 2 {
		t.Fatalf("toLabHits limit = %d, want 2", len(out))
	}
	first := out[0]
	if first.DocID != docID.String() || first.ChunkID != chunkID.String() {
		t.Errorf("DocID/ChunkID = %q/%q, want %q/%q", first.DocID, first.ChunkID, docID.String(), chunkID.String())
	}
	if first.Slug != "return-policy" || first.Title != "退货政策" || first.Category != "returns" ||
		first.DocKind != DocKindRule || first.Score != 9.5 || first.MatchType != "keyword" {
		t.Errorf("field mapping mismatch: %+v", first)
	}
	if got := utf8.RuneCountInString(first.Content); got != labContentMaxRunes {
		t.Errorf("truncated content runes = %d, want %d", got, labContentMaxRunes)
	}
	if !strings.HasPrefix(first.Content, strings.Repeat("中", labContentMaxRunes-1)) {
		t.Error("truncated content should keep the beginning of the original content")
	}
	if !utf8.ValidString(first.Content) {
		t.Error("truncated content must remain valid UTF-8")
	}

	if got := toLabHits(nil, 5); got == nil || len(got) != 0 {
		t.Errorf("toLabHits(nil) = %#v, want non-nil empty slice", got)
	}
	if got := toLabHits(hits, 0); len(got) != 0 {
		t.Errorf("toLabHits(limit=0) = %d hits, want 0", len(got))
	}
}
