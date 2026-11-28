package knowledge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/pgvector/pgvector-go"
	"github.com/redis/go-redis/v9"
)

const (
	embeddingDims     = 1536
	embeddingCacheTTL = 24 * time.Hour
)

// Embedder produces 1536-dim vectors for pgvector cosine retrieval.
// When an external OpenAI-compatible embedding endpoint & model are configured, it calls /embeddings
// (with optional Redis vector caching keyed by model + SHA-256 of normalized text);
// otherwise (or on upstream failure) it falls back to a deterministic semantic-concept + CJK n-gram projection
// so hybrid retrieval never breaks even offline.
type Embedder struct {
	baseURL    string
	apiKey     string
	model      string
	httpClient *http.Client
	cache      *redis.Client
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

// Model returns the configured remote embedding model name or "local-semantic-fallback".
func (e *Embedder) Model() string {
	if e != nil && e.baseURL != "" && e.model != "" {
		return e.model
	}
	return "local-semantic-fallback"
}

func (e *Embedder) cacheKey(text string) string {
	sum := sha256.Sum256([]byte(e.model + "\x00" + text))
	return "vera:emb:v1:" + hex.EncodeToString(sum[:16])
}

func (e *Embedder) Embed(ctx context.Context, text string) pgvector.Vector {
	text = strings.TrimSpace(text)
	if text == "" {
		return pgvector.NewVector(make([]float32, embeddingDims))
	}
	if e != nil && e.baseURL != "" && e.model != "" {
		if e.cache != nil {
			if raw, err := e.cache.Get(ctx, e.cacheKey(text)).Bytes(); err == nil && len(raw) > 0 {
				var vals []float32
				if json.Unmarshal(raw, &vals) == nil && len(vals) == embeddingDims {
					return pgvector.NewVector(vals)
				}
			}
		}
		if vec, ok := e.callRemote(ctx, text); ok {
			if e.cache != nil {
				if encoded, err := json.Marshal(vec.Slice()); err == nil {
					_ = e.cache.Set(ctx, e.cacheKey(text), encoded, embeddingCacheTTL).Err()
				}
			}
			return vec
		}
	}
	return localSemanticVector(text)
}

func (e *Embedder) callRemote(ctx context.Context, text string) (pgvector.Vector, bool) {
	body, err := json.Marshal(map[string]any{
		"model": e.model,
		"input": text,
	})
	if err != nil {
		return pgvector.Vector{}, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return pgvector.Vector{}, false
	}
	req.Header.Set("Content-Type", "application/json")
	if e.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.apiKey)
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return pgvector.Vector{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return pgvector.Vector{}, false
	}
	var parsed struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Data) == 0 {
		return pgvector.Vector{}, false
	}
	raw := parsed.Data[0].Embedding
	if len(raw) == 0 {
		return pgvector.Vector{}, false
	}
	// Fit into 1536 dimensions (pad or truncate) + L2 normalize.
	out := make([]float32, embeddingDims)
	copy(out, raw)
	normalizeL2(out)
	return pgvector.NewVector(out), true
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
