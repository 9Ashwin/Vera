package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// SemanticCacheHit represents a verified cache hit for a general policy query.
type SemanticCacheHit struct {
	EntryID      string
	ResponseText string
	Citations    []map[string]any
	Exact        bool
}

// SemanticCacheStore provides read-only FAQ/policy semantic cache storage scoped by workspace, profile, and kb_generation.
type SemanticCacheStore interface {
	Lookup(ctx context.Context, workspaceID uuid.UUID, profileSlug string, kbGen int, query string) (SemanticCacheHit, bool)
	Store(ctx context.Context, workspaceID uuid.UUID, profileSlug string, kbGen int, query, response string, citations []map[string]any) error
}

var (
	personalOrderOrAccountRe = regexp.MustCompile(`(?i)\b(?:ord|trk|sf|yt|zt)[a-z0-9\-]{3,}\b|\d{5,}`)
	cacheEmailOrPhoneRe      = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}|1[3-9]\d{9}`)
)

var cacheDisallowedMarkers = []string{
	"我的", "我这单", "这单", "那单", "查一下", "帮我查", "帮我退", "帮我换",
	"退款", "退钱", "退货申请", "取消订单", "催单", "投诉", "理赔", "破损", "漏发", "少件",
	"转人工", "人工客服", "订单号", "快递单号", "运单",
	"my order", "this order", "that order", "refund me", "cancel order", "cancel my",
	"track ", "tracking", "damaged", "missing", "complaint", "human agent", "specialist",
}

// IsCacheEligibleQuery conservatively restricts semantic caching strictly to general,
// stateless policy/FAQ questions so personalized order/refund/handoff turns never serve stale answers.
func IsCacheEligibleQuery(query string) bool {
	trimmed := strings.TrimSpace(query)
	runeCount := len([]rune(trimmed))
	if runeCount < 4 || runeCount > 200 {
		return false
	}
	if personalOrderOrAccountRe.MatchString(trimmed) || cacheEmailOrPhoneRe.MatchString(trimmed) {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, m := range cacheDisallowedMarkers {
		if strings.Contains(lower, m) {
			return false
		}
	}
	return true
}

// NormalizeCacheQuery canonicalizes whitespace and case for exact cache hash matching.
func NormalizeCacheQuery(query string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range strings.TrimSpace(strings.ToLower(query)) {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// HashNormalizedCacheQuery computes a deterministic SHA-256 hash of NormalizeCacheQuery(query).
func HashNormalizedCacheQuery(query string) string {
	sum := sha256.Sum256([]byte(NormalizeCacheQuery(query)))
	return hex.EncodeToString(sum[:])
}
