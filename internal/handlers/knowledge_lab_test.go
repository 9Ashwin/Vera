package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/knowledge"
)

func postJSON(t *testing.T, handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/desk/knowledge/lab", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestKnowledgeHandlerPreviewChunksValidation(t *testing.T) {
	t.Parallel()

	h := NewKnowledgeHandler(nil)

	if rec := postJSON(t, h.PreviewChunks, "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid json status = %d, want 400", rec.Code)
	}
	if rec := postJSON(t, h.PreviewChunks, `{"content":"   "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty content status = %d, want 400", rec.Code)
	}

	oversized, err := json.Marshal(map[string]any{"content": strings.Repeat("a", chunkPreviewMaxContentRunes+1)})
	if err != nil {
		t.Fatalf("marshal oversized payload: %v", err)
	}
	if rec := postJSON(t, h.PreviewChunks, string(oversized)); rec.Code != http.StatusBadRequest {
		t.Errorf("oversized content status = %d, want 400", rec.Code)
	}

	rec := postJSON(t, h.PreviewChunks, `{"title":"退货规则","content":"# 标题\n\n正文内容","doc_kind":"document","mode":"fixed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid preview status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Chunks      []knowledge.ChunkPreview `json:"chunks"`
		Mode        string                   `json:"mode"`
		TotalChunks int                      `json:"total_chunks"`
		TotalRunes  int                      `json:"total_runes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode preview response: %v", err)
	}
	if resp.Mode != "fixed" {
		t.Errorf("mode = %q, want fixed", resp.Mode)
	}
	if len(resp.Chunks) == 0 || resp.TotalChunks != len(resp.Chunks) {
		t.Errorf("chunks = %d, total_chunks = %d", len(resp.Chunks), resp.TotalChunks)
	}
	sum := 0
	for _, c := range resp.Chunks {
		sum += c.RuneCount
	}
	if resp.TotalRunes != sum {
		t.Errorf("total_runes = %d, want %d", resp.TotalRunes, sum)
	}
	if resp.Chunks[0].Index != 0 || resp.Chunks[0].Title != "退货规则" {
		t.Errorf("first chunk = %+v", resp.Chunks[0])
	}

	rec = postJSON(t, h.PreviewChunks, `{"title":"默认模式","content":"# 标题\n\n正文内容"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("default mode status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"mode":"structure"`) {
		t.Errorf("default mode response = %s, want structure", rec.Body.String())
	}
}

func TestKnowledgeHandlerSearchLabValidation(t *testing.T) {
	t.Parallel()

	h := NewKnowledgeHandler(nil)

	if rec := postJSON(t, h.SearchLab, "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid json status = %d, want 400", rec.Code)
	}
	if rec := postJSON(t, h.SearchLab, `{"query":"   "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty query status = %d, want 400", rec.Code)
	}

	rec := postJSON(t, h.SearchLab, `{"query":"  退货  ","top_k":99,"category":" returns "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid search status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp knowledge.SearchLabResult
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode search lab response: %v", err)
	}
	if resp.Query != "退货" {
		t.Errorf("query = %q, want trimmed 退货", resp.Query)
	}
	if resp.TopK != 10 {
		t.Errorf("top_k = %d, want clamped 10", resp.TopK)
	}
	if resp.Category != "returns" {
		t.Errorf("category = %q, want returns", resp.Category)
	}
	if resp.Keyword == nil || resp.Vector == nil || resp.Hybrid == nil {
		t.Error("keyword/vector/hybrid must be non-nil arrays")
	}
	if _, ok := resp.LatencyMS["hybrid"]; !ok {
		t.Error("latency_ms missing hybrid key")
	}
	if resp.RetrievalStatus.EmbeddingMode != knowledge.EmbeddingModeLocalFallback {
		t.Errorf("retrieval_status.embedding_mode = %q, want %q", resp.RetrievalStatus.EmbeddingMode, knowledge.EmbeddingModeLocalFallback)
	}
	if !resp.RetrievalStatus.VectorDegraded || !resp.RetrievalStatus.VectorEnabled {
		t.Errorf("retrieval_status = %+v, want vector_enabled=true vector_degraded=true", resp.RetrievalStatus)
	}
	if !strings.Contains(rec.Body.String(), `"retrieval_status"`) {
		t.Errorf("response missing retrieval_status: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"keyword":null`) {
		t.Errorf("response must serialize empty slices as [] not null: %s", rec.Body.String())
	}
}

func TestKnowledgeHandlerGetRetrievalStatus(t *testing.T) {
	t.Parallel()

	getStatus := func(t *testing.T, h *KnowledgeHandler) knowledge.RetrievalStatus {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/desk/knowledge/retrieval-status", nil)
		rec := httptest.NewRecorder()
		h.GetRetrievalStatus(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status code = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var resp knowledge.RetrievalStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode retrieval status: %v", err)
		}
		return resp
	}

	svc := knowledge.NewService(nil, nil, nil, knowledge.NewEmbedder("https://embed.example/v1", "key", "BAAI/bge-m3"))
	svc.SetReranker(knowledge.NewReranker("https://rerank.example/v1", "key", "BAAI/bge-reranker-v2-m3"))
	remote := getStatus(t, NewKnowledgeHandler(svc))
	if remote.EmbeddingMode != knowledge.EmbeddingModeRemote || remote.EmbeddingModel != "BAAI/bge-m3" {
		t.Errorf("remote status = %+v, want remote BAAI/bge-m3", remote)
	}
	if !remote.RerankEnabled || remote.RerankModel != "BAAI/bge-reranker-v2-m3" {
		t.Errorf("remote rerank = %+v, want enabled BAAI/bge-reranker-v2-m3", remote)
	}
	if !remote.VectorEnabled || remote.VectorDegraded {
		t.Errorf("remote vector = %+v, want enabled and not degraded", remote)
	}

	fallback := getStatus(t, NewKnowledgeHandler(nil))
	if fallback.EmbeddingMode != knowledge.EmbeddingModeLocalFallback || fallback.EmbeddingModel != knowledge.LocalFallbackEmbeddingModel {
		t.Errorf("fallback status = %+v, want local fallback model", fallback)
	}
	if !fallback.VectorEnabled || !fallback.VectorDegraded || fallback.RerankEnabled || fallback.RerankModel != "" {
		t.Errorf("fallback status = %+v, want degraded vector and disabled rerank", fallback)
	}
}
