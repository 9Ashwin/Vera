package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/9Ashwin/vera/internal/knowledge"
)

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
