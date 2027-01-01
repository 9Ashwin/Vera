package knowledge

import "testing"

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
