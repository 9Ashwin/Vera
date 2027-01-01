package knowledge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/pgvector/pgvector-go"
	"github.com/redis/go-redis/v9"
)

const (
	embeddingDims      = 1536
	embeddingCacheTTL  = 24 * time.Hour
	embeddingBatchSize = 16

	// EmbeddingModeRemote reports that a remote embedding endpoint + model are configured.
	EmbeddingModeRemote = "remote"
	// EmbeddingModeLocalFallback reports that retrieval uses the built-in local semantic projection.
	EmbeddingModeLocalFallback = "local_fallback"
	// LocalFallbackEmbeddingModel is the model name reported when no remote embedding is configured.
	LocalFallbackEmbeddingModel = "local-semantic-fallback"
)

// Embedder produces 1536-dim vectors for pgvector cosine retrieval.
// When an external OpenAI-compatible embedding endpoint & model are configured, it calls /embeddings
// (with optional Redis vector caching keyed by model + SHA-256 of normalized text);
// otherwise (or on upstream failure) it falls back to a deterministic semantic-concept + CJK n-gram projection
// so hybrid retrieval never breaks even offline.
type Embedder struct {
	baseURL     string
	apiKey      string
	model       string
	httpClient  *http.Client
	cache       *redis.Client
	dimWarnOnce sync.Once
}

func NewEmbedder(baseURL, apiKey, model string) *Embedder {
	return &Embedder{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		model:   strings.TrimSpace(model),
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

// SetCache attaches an optional Redis client for caching remote embedding vectors.
func (e *Embedder) SetCache(rdb *redis.Client) {
	if e != nil {
		e.cache = rdb
	}
}

// RemoteConfigured reports whether both a remote embedding base URL and model are configured.
func (e *Embedder) RemoteConfigured() bool {
	return e != nil && e.baseURL != "" && e.model != ""
}

// Mode returns "remote" when a remote embedding provider is configured, otherwise "local_fallback".
func (e *Embedder) Mode() string {
	if e.RemoteConfigured() {
		return EmbeddingModeRemote
	}
	return EmbeddingModeLocalFallback
}

// Model returns the configured remote embedding model name or "local-semantic-fallback".
func (e *Embedder) Model() string {
	if e.RemoteConfigured() {
		return e.model
	}
	return LocalFallbackEmbeddingModel
}

func (e *Embedder) cacheKey(text string) string {
	sum := sha256.Sum256([]byte(e.model + "\x00" + text))
	return "vera:emb:v1:" + hex.EncodeToString(sum[:16])
}

// Embed returns the 1536-dim vector for text (cached in Redis when configured,
// falling back to local semantic projection if no remote endpoint is available or on error).
func (e *Embedder) Embed(ctx context.Context, text string) pgvector.Vector {
	return e.EmbedBatch(ctx, []string{text})[0]
}

// EmbedBatch returns one 1536-dim vector per input text, consulting Redis cache first,
// deduplicating repeated texts, and batching uncached texts in chunks of 16 to /embeddings.
func (e *Embedder) EmbedBatch(ctx context.Context, texts []string) []pgvector.Vector {
	out := make([]pgvector.Vector, len(texts))
	if len(texts) == 0 {
		return out
	}

	remoteEnabled := e.RemoteConfigured()
	slotsByText := make(map[string][]int, len(texts))
	uniqueTexts := make([]string, 0, len(texts))

	for i, raw := range texts {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			out[i] = pgvector.NewVector(make([]float32, embeddingDims))
			continue
		}
		if !remoteEnabled {
			out[i] = localSemanticVector(trimmed)
			continue
		}
		if _, exists := slotsByText[trimmed]; !exists {
			uniqueTexts = append(uniqueTexts, trimmed)
		}
		slotsByText[trimmed] = append(slotsByText[trimmed], i)
	}
	if !remoteEnabled || len(uniqueTexts) == 0 {
		return out
	}

	uncached := make([]string, 0, len(uniqueTexts))
	for _, txt := range uniqueTexts {
		if e.cache != nil {
			if raw, err := e.cache.Get(ctx, e.cacheKey(txt)).Bytes(); err == nil && len(raw) > 0 {
				var vals []float32
				if json.Unmarshal(raw, &vals) == nil && len(vals) == embeddingDims {
					vec := pgvector.NewVector(vals)
					for _, idx := range slotsByText[txt] {
						out[idx] = vec
					}
					continue
				}
			}
		}
		uncached = append(uncached, txt)
	}

	for start := 0; start < len(uncached); start += embeddingBatchSize {
		end := min(start+embeddingBatchSize, len(uncached))
		batch := uncached[start:end]
		vecs, reason, ok := e.requestRemoteEmbeddings(ctx, batch)
		if !ok {
			slog.WarnContext(ctx, "remote embedding failed; falling back to local vector",
				"model", e.model,
				"batch_size", len(batch),
				"reason", reason,
			)
			for _, txt := range batch {
				localVec := localSemanticVector(txt)
				for _, idx := range slotsByText[txt] {
					out[idx] = localVec
				}
			}
			continue
		}
		for i, txt := range batch {
			vec := vecs[i]
			if e.cache != nil {
				if encoded, err := json.Marshal(vec.Slice()); err == nil {
					_ = e.cache.Set(ctx, e.cacheKey(txt), encoded, embeddingCacheTTL).Err()
				}
			}
			for _, idx := range slotsByText[txt] {
				out[idx] = vec
			}
		}
	}
	return out
}

func (e *Embedder) fitEmbeddingVector(ctx context.Context, raw []float32) pgvector.Vector {
	if len(raw) > embeddingDims && e != nil {
		e.dimWarnOnce.Do(func() {
			slog.WarnContext(ctx, "remote embedding vector exceeds pgvector column dims; truncating tail dimensions",
				"model", e.model,
				"source_dims", len(raw),
				"target_dims", embeddingDims,
			)
		})
	}
	// Fit into 1536 dimensions (pad or truncate) + L2 normalize.
	out := make([]float32, embeddingDims)
	copy(out, raw)
	normalizeL2(out)
	return pgvector.NewVector(out)
}

func (e *Embedder) requestRemoteEmbeddings(ctx context.Context, texts []string) ([]pgvector.Vector, string, bool) {
	if len(texts) == 0 {
		return nil, "empty_batch", false
	}
	var inputPayload any = texts
	if len(texts) == 1 {
		inputPayload = texts[0]
	}
	body, err := json.Marshal(map[string]any{
		"model": e.model,
		"input": inputPayload,
	})
	if err != nil {
		return nil, "marshal_error", false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, "build_request_error", false
	}
	req.Header.Set("Content-Type", "application/json")
	if e.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.apiKey)
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return nil, err.Error(), false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Status, false
	}
	var parsed struct {
		Data []struct {
			Index     *int      `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Data) == 0 {
		return nil, "decode_or_empty_data", false
	}

	vecs := make([]pgvector.Vector, len(texts))
	filled := make([]bool, len(texts))
	for i, item := range parsed.Data {
		if len(item.Embedding) == 0 {
			continue
		}
		targetIdx := i
		if item.Index != nil {
			targetIdx = *item.Index
		}
		if targetIdx < 0 || targetIdx >= len(texts) || filled[targetIdx] {
			continue
		}
		vecs[targetIdx] = e.fitEmbeddingVector(ctx, item.Embedding)
		filled[targetIdx] = true
	}
	for _, ok := range filled {
		if !ok {
			return nil, "incomplete_embedding_batch", false
		}
	}
	return vecs, "", true
}

// synonymConcepts maps colloquial customer phrasing to canonical after-sales concepts
// so dense cosine retrieval bridges vocabulary gaps (e.g., "买贵了补差价" <-> "价保/保价").
var synonymConcepts = []struct {
	concept string
	terms   []string
}{
	{"concept:return_7day", []string{"退货", "换货", "退换", "无理由", "七天", "7天", "不想买", "不想要", "拆封", "二次销售", "原路退"}},
	{"concept:shipping_ins", []string{"运费", "运费险", "邮费", "快递费", "首重", "到付", "退回运费", "寄回", "往返运费"}},
	{"concept:damaged_claim", []string{"破损", "碎了", "坏了", "少件", "漏发", "缺货", "缺件", "压坏", "理赔", "补发", "外包装", "面单", "定损"}},
	{"concept:invoice", []string{"发票", "电子发票", "普票", "专票", "增值税", "税号", "抬头", "开票", "补开", "换开", "报销"}},
	{"concept:price_protect", []string{"价保", "保价", "降价", "买贵", "补差", "差价", "活动价", "便宜了"}},
	{"concept:refund_limit", []string{"退款", "退钱", "限额", "500", "审批", "确认", "到账", "工作日"}},
	{"concept:logistics", []string{"物流", "快递", "派送", "停滞", "揽收", "签收", "运单", "没收到", "丢件", "在途"}},
	{"concept:human_handoff", []string{"人工", "转人工", "客服", "投诉", "理赔", "专员"}},
}

func localSemanticVector(text string) pgvector.Vector {
	vec := make([]float32, embeddingDims)
	lower := strings.ToLower(sanitizeBM25Query(text))

	// 1. High-weight canonical concept projection (bridges colloquial synonyms).
	for _, sc := range synonymConcepts {
		for _, t := range sc.terms {
			if strings.Contains(lower, t) {
				addHashedFeature(vec, sc.concept, 3.0)
			}
		}
	}

	// 2. ASCII word features.
	for w := range strings.FieldsSeq(lower) {
		if len(w) >= 2 && isASCII(w) {
			addHashedFeature(vec, "w:"+w, 1.5)
		}
	}

	// 3. CJK character bigrams and trigrams (skip bare unigrams so unrelated sentences don't collide on common particles).
	runes := []rune(lower)
	for i := range len(runes) {
		if !isCJK(runes[i]) {
			continue
		}
		if i+1 < len(runes) && isCJK(runes[i+1]) {
			g2 := string(runes[i : i+2])
			if !isCJKStopGram(g2) {
				addHashedFeature(vec, "c2:"+g2, 1.6)
			}
		}
		if i+2 < len(runes) && isCJK(runes[i+1]) && isCJK(runes[i+2]) {
			g3 := string(runes[i : i+3])
			addHashedFeature(vec, "c3:"+g3, 1.2)
		}
	}

	normalizeL2(vec)
	return pgvector.NewVector(vec)
}

func addHashedFeature(vec []float32, feature string, weight float32) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(feature))
	sum := h.Sum64()
	idx1 := int(sum % uint64(len(vec)))
	idx2 := int((sum >> 17) % uint64(len(vec)))
	sign1 := float32(1.0)
	if (sum>>33)&1 == 1 {
		sign1 = -1.0
	}
	sign2 := float32(1.0)
	if (sum>>47)&1 == 1 {
		sign2 = -1.0
	}
	vec[idx1] += sign1 * weight
	vec[idx2] += sign2 * (weight * 0.5)
}

func normalizeL2(v []float32) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return
	}
	norm := float32(math.Sqrt(sum))
	for i := range v {
		v[i] /= norm
	}
}
