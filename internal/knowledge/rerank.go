package knowledge

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

// RerankOutcome classifies the second-stage Cross-Encoder rerank execution result.
type RerankOutcome string

const (
	RerankOutcomeOK                RerankOutcome = "ok"
	RerankOutcomeThresholdDegraded RerankOutcome = "threshold_degraded"
	RerankOutcomeFallbackTop1      RerankOutcome = "fallback_top1"
	RerankOutcomeAllBelowThreshold RerankOutcome = "all_below_threshold"
	RerankOutcomeModelError        RerankOutcome = "model_error"
	RerankOutcomeDisabled          RerankOutcome = "disabled"
	RerankOutcomeSkipped           RerankOutcome = "skipped"
)

// RerankOptions configures Cross-Encoder passage sizing and multi-stage relevance gating.
type RerankOptions struct {
	Threshold        float64
	DegradeFloor     float64
	DegradeFactor    float64
	FallbackMinScore float64
	MaxPassageRunes  int
}

// DefaultRerankOptions returns balanced production defaults calibrated for bge-reranker-v2-m3
// so weakly relevant hits trigger controlled degradation while clearly off-topic queries abstain.
func DefaultRerankOptions() RerankOptions {
	return RerankOptions{
		Threshold:        0.35,
		DegradeFloor:     0.22,
		DegradeFactor:    0.70,
		FallbackMinScore: 0.15,
		MaxPassageRunes:  1200,
	}
}

func normalizeRerankOptions(opts RerankOptions) RerankOptions {
	def := DefaultRerankOptions()
	if opts.Threshold <= 0 {
		opts.Threshold = def.Threshold
	}
	if opts.DegradeFloor <= 0 {
		opts.DegradeFloor = def.DegradeFloor
	}
	if opts.DegradeFactor <= 0 || opts.DegradeFactor > 1 {
		opts.DegradeFactor = def.DegradeFactor
	}
	if opts.FallbackMinScore <= 0 {
		opts.FallbackMinScore = def.FallbackMinScore
	}
	if opts.MaxPassageRunes <= 0 {
		opts.MaxPassageRunes = def.MaxPassageRunes
	}
	return opts
}

// RerankResult carries re-ordered search hits alongside gating outcome diagnostics.
type RerankResult struct {
	Hits               []SearchHit
	Outcome            RerankOutcome
	EffectiveThreshold float64
}

// Reranker calls an OpenAI/SiliconFlow-compatible /rerank cross-encoder endpoint
// (e.g., BAAI/bge-reranker-v2-m3) to re-score first-stage hybrid retrieval candidates.
type Reranker struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
	opts       RerankOptions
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
		opts: DefaultRerankOptions(),
	}
}

// SetOptions overrides rerank threshold and passage truncation settings.
func (r *Reranker) SetOptions(opts RerankOptions) {
	if r != nil {
		r.opts = normalizeRerankOptions(opts)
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

type scoredRerankHit struct {
	hit            SearchHit
	modelScore     float64
	compositeScore float64
	idx            int
}

// RerankDetailed scores all candidates through the Cross-Encoder, blends the model relevance
// score with normalized Stage-1 RRF score and authority weight, and applies relevance gating.
func (r *Reranker) RerankDetailed(ctx context.Context, query string, candidates []SearchHit, topK int) RerankResult {
	if !r.Enabled() {
		return RerankResult{Outcome: RerankOutcomeDisabled}
	}
	query = strings.TrimSpace(query)
	if len(candidates) == 0 || query == "" {
		return RerankResult{Outcome: RerankOutcomeSkipped}
	}

	opts := normalizeRerankOptions(r.opts)
	if topK <= 0 || topK > len(candidates) {
		topK = len(candidates)
	}

	docs := make([]string, len(candidates))
	for i, c := range candidates {
		docs[i] = fitRerankPassage(c, opts.MaxPassageRunes)
	}

	payload, err := json.Marshal(map[string]any{
		"model":            r.model,
		"query":            query,
		"documents":        docs,
		"top_n":            len(candidates),
		"return_documents": false,
	})
	if err != nil {
		return RerankResult{Outcome: RerankOutcomeModelError}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/rerank", bytes.NewReader(payload))
	if err != nil {
		return RerankResult{Outcome: RerankOutcomeModelError}
	}
	req.Header.Set("Content-Type", "application/json")
	if r.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.apiKey)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return RerankResult{Outcome: RerankOutcomeModelError}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RerankResult{Outcome: RerankOutcomeModelError}
	}

	var parsed struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Results) == 0 {
		return RerankResult{Outcome: RerankOutcomeModelError}
	}

	maxBaseScore := 0.0
	for _, c := range candidates {
		if c.Score > maxBaseScore {
			maxBaseScore = c.Score
		}
	}

	scored := make([]scoredRerankHit, 0, min(len(candidates), len(parsed.Results)))
	seen := make(map[int]bool, len(parsed.Results))
	for _, item := range parsed.Results {
		if item.Index < 0 || item.Index >= len(candidates) || seen[item.Index] {
			continue
		}
		seen[item.Index] = true
		cand := candidates[item.Index]
		baseNorm := 0.0
		if maxBaseScore > 0 {
			baseNorm = cand.Score / maxBaseScore
		}
		comp := computeCompositeScore(item.RelevanceScore, baseNorm, cand)
		scored = append(scored, scoredRerankHit{
			hit:            cand,
			modelScore:     item.RelevanceScore,
			compositeScore: comp,
			idx:            item.Index,
		})
	}
	if len(scored) == 0 {
		return RerankResult{Outcome: RerankOutcomeModelError}
	}

	slices.SortFunc(scored, func(a, b scoredRerankHit) int {
		if c := cmp.Compare(b.compositeScore, a.compositeScore); c != 0 {
			return c
		}
		if c := cmp.Compare(b.modelScore, a.modelScore); c != 0 {
			return c
		}
		return cmp.Compare(a.idx, b.idx)
	})

	hits, outcome, effThreshold := applyRerankThreshold(scored, opts, topK)
	return RerankResult{
		Hits:               hits,
		Outcome:            outcome,
		EffectiveThreshold: effThreshold,
	}
}

// Rerank re-orders candidates by Cross-Encoder composite score and returns at most topK hits.
// ok is true when the model scored the batch (including AllBelowThreshold rejection with zero hits),
// and false on disabled/empty/upstream error so callers fall back cleanly to Stage-1 RRF.
func (r *Reranker) Rerank(ctx context.Context, query string, candidates []SearchHit, topK int) ([]SearchHit, bool) {
	res := r.RerankDetailed(ctx, query, candidates, topK)
	switch res.Outcome {
	case RerankOutcomeOK, RerankOutcomeThresholdDegraded, RerankOutcomeFallbackTop1, RerankOutcomeAllBelowThreshold:
		return res.Hits, true
	default:
		return nil, false
	}
}

func fitRerankPassage(h SearchHit, maxRunes int) string {
	text := strings.TrimSpace(strings.TrimSpace(h.Title) + "\n" + strings.TrimSpace(h.Content))
	if maxRunes <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "..."
}

func clamp01(v float64) float64 {
	return min(max(v, 0.0), 1.0)
}

func computeCompositeScore(modelScore, baseNorm float64, h SearchHit) float64 {
	ms := clamp01(modelScore)
	bn := clamp01(baseNorm)
	sw := 0.80
	switch normalizeDocKind(h.DocKind) {
	case DocKindRule:
		sw = 1.00
	case DocKindFAQ:
		sw = 0.90
	}
	if h.MatchType == "hybrid" {
		sw = min(sw+0.05, 1.0)
	}
	return 0.65*ms + 0.25*bn + 0.10*sw
}

func applyRerankThreshold(scored []scoredRerankHit, opts RerankOptions, topK int) ([]SearchHit, RerankOutcome, float64) {
	filterByMin := func(threshold float64) []scoredRerankHit {
		out := make([]scoredRerankHit, 0, len(scored))
		for _, item := range scored {
			if item.modelScore >= threshold {
				out = append(out, item)
			}
		}
		return out
	}

	accepted := filterByMin(opts.Threshold)
	outcome := RerankOutcomeOK
	eff := opts.Threshold

	if len(accepted) == 0 && opts.Threshold > opts.DegradeFloor {
		degraded := max(opts.Threshold*opts.DegradeFactor, opts.DegradeFloor)
		accepted = filterByMin(degraded)
		if len(accepted) > 0 {
			outcome = RerankOutcomeThresholdDegraded
			eff = degraded
		}
	}

	if len(accepted) == 0 {
		best := scored[0]
		for _, item := range scored[1:] {
			if item.modelScore > best.modelScore || (item.modelScore == best.modelScore && item.compositeScore > best.compositeScore) {
				best = item
			}
		}
		if best.modelScore >= opts.FallbackMinScore {
			accepted = []scoredRerankHit{best}
			outcome = RerankOutcomeFallbackTop1
			eff = opts.FallbackMinScore
		} else {
			return nil, RerankOutcomeAllBelowThreshold, opts.FallbackMinScore
		}
	}

	if len(accepted) > topK {
		accepted = accepted[:topK]
	}

	hits := make([]SearchHit, len(accepted))
	for i, item := range accepted {
		h := item.hit
		h.Score = item.compositeScore * 10.0
		h.MatchType = "reranked"
		hits[i] = h
	}
	return hits, outcome, eff
}
