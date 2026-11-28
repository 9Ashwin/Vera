package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Reranker calls an OpenAI/SiliconFlow-compatible /rerank cross-encoder endpoint
// (e.g., BAAI/bge-reranker-v2-m3) to re-score first-stage hybrid retrieval candidates.
type Reranker struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
}

// NewReranker builds a cross-encoder Reranker. When baseURL or model is empty, Enabled() returns false.
func NewReranker(baseURL, apiKey, model string) *Reranker {
	return &Reranker{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		model:   strings.TrimSpace(model),
		httpClient: &http.Client{
			Timeout: 3500 * time.Millisecond,
		},
	}
}

// Enabled reports whether remote cross-encoder reranking is configured.
func (r *Reranker) Enabled() bool {
	return r != nil && r.baseURL != "" && r.model != ""
}

// Model returns the configured cross-encoder model name.
func (r *Reranker) Model() string {
	if r == nil {
		return ""
	}
	return r.model
}

// Rerank re-orders candidates by cross-encoder relevance score and returns at most topK hits.
// Returns (nil, false) when disabled, empty, or on upstream timeout/error so callers fall back cleanly to RRF.
func (r *Reranker) Rerank(ctx context.Context, query string, candidates []SearchHit, topK int) ([]SearchHit, bool) {
	if !r.Enabled() || len(candidates) <= 1 || strings.TrimSpace(query) == "" {
		return nil, false
	}
	if topK <= 0 || topK > len(candidates) {
		topK = len(candidates)
	}

	docs := make([]string, len(candidates))
	for i, c := range candidates {
		docs[i] = c.Title + "\n" + c.Content
	}

	payload, err := json.Marshal(map[string]any{
		"model":            r.model,
		"query":            query,
		"documents":        docs,
		"top_n":            topK,
		"return_documents": false,
	})
	if err != nil {
		return nil, false
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/rerank", bytes.NewReader(payload))
	if err != nil {
		return nil, false
	}
	req.Header.Set("Content-Type", "application/json")
	if r.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.apiKey)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}

	var parsed struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Results) == 0 {
		return nil, false
	}

	out := make([]SearchHit, 0, min(topK, len(parsed.Results)))
	seen := make(map[int]bool, len(parsed.Results))
	for _, item := range parsed.Results {
		if item.Index < 0 || item.Index >= len(candidates) || seen[item.Index] {
			continue
		}
		seen[item.Index] = true
		h := candidates[item.Index]
		h.Score = item.RelevanceScore * 10.0
		h.MatchType = "reranked"
		out = append(out, h)
		if len(out) >= topK {
			break
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}
