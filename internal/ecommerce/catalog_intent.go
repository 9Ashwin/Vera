package ecommerce

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/assistant"
)

var catalogQuantityPattern = regexp.MustCompile(`(?i)(\d+|[零一二两三四五六七八九十百]+)\s*(?:台|件|个|只|副|套|份|瓶|盒|把|支|条|包|箱|units?|pieces?|pcs|sets?)`)

var catalogEnglishStopTokens = map[string]struct{}{
	"pro": {}, "max": {}, "mini": {}, "ultra": {}, "plus": {}, "air": {}, "se": {}, "lite": {},
	"with": {}, "for": {}, "and": {}, "the": {}, "set": {}, "pack": {}, "kit": {},
}

// prepareCatalogIntent reads deterministic purchase intent from the visitor's
// current message before budget normalization. Only recommendation calls are
// touched, so ordinary catalog lookups keep the model's explicit arguments.
func prepareCatalogIntent(ctx context.Context, in *queryCatalogInput, items []CatalogItem) (string, map[string]any) {
	if in == nil || !in.Recommend {
		return "", nil
	}
	tc, ok := assistant.TurnContextFrom(ctx)
	if !ok {
		return "", nil
	}
	query := strings.TrimSpace(tc.CurrentUserQuery)
	if query == "" {
		query = strings.TrimSpace(tc.RecentUserQuery)
	}
	if query == "" {
		return "", nil
	}
	args := map[string]any{}
	applyCatalogQuantityIntent(in, query, args)
	if len(items) > 0 {
		applyCatalogKeywordIntent(in, items, query, args)
	}
	if len(args) == 0 {
		return query, nil
	}
	return query, args
}

func applyCatalogQuantityIntent(in *queryCatalogInput, userQuery string, changed map[string]any) {
	qty := parseRequestedCatalogQuantity(userQuery)
	if qty <= 0 || qty > 99 {
		return
	}
	if in.MinAvailable != qty {
		in.MinAvailable = qty
		changed["min_available"] = qty
	}
}

func applyCatalogKeywordIntent(in *queryCatalogInput, items []CatalogItem, userQuery string, changed map[string]any) {
	if strings.TrimSpace(in.Keyword) != "" {
		return
	}
	kw := inferCatalogKeyword(items, userQuery)
	if kw != "" {
		in.Keyword = kw
		changed["keyword"] = kw
	}
}

func parseRequestedCatalogQuantity(text string) int {
	match := catalogQuantityPattern.FindStringSubmatch(text)
	if len(match) < 2 {
		return 0
	}
	raw := strings.TrimSpace(match[1])
	if raw == "" {
		return 0
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	if len([]rune(raw)) > 4 {
		return 0
	}
	return parseCatalogChineseNumber(raw)
}

func parseCatalogChineseNumber(raw string) int {
	digits := map[rune]int{'零': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	total, current := 0, 0
	for _, r := range raw {
		if r == '十' {
			if current == 0 {
				current = 1
			}
			total += current * 10
			current = 0
			continue
		}
		if r == '百' {
			if current == 0 {
				current = 1
			}
			total += current * 100
			current = 0
			continue
		}
		d, ok := digits[r]
		if !ok {
			return 0
		}
		current = d
	}
	return total + current
}

func inferCatalogKeyword(items []CatalogItem, userQuery string) string {
	query := normalizeCatalogMatchText(userQuery)
	if query == "" {
		return ""
	}
	best := ""
	bestLen := 0
	for _, item := range items {
		name := normalizeCatalogMatchText(item.ItemName)
		if name == "" {
			continue
		}
		candidate := longestCatalogCommonSubstring(query, name)
		if !validCatalogKeywordCandidate(candidate) {
			continue
		}
		if n := utf8.RuneCountInString(candidate); n > bestLen {
			best = candidate
			bestLen = n
		}
	}
	return best
}

func normalizeCatalogMatchText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func validCatalogKeywordCandidate(s string) bool {
	if s == "" {
		return false
	}
	runeLen := utf8.RuneCountInString(s)
	if runeLen < 2 {
		return false
	}
	hasCJK := false
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			hasCJK = true
			break
		}
	}
	if !hasCJK {
		if runeLen < 3 {
			return false
		}
		if _, stop := catalogEnglishStopTokens[s]; stop {
			return false
		}
	}
	return true
}

// longestCatalogCommonSubstring finds the longest contiguous shared rune
// sequence between query and product name (catalog names are short).
func longestCatalogCommonSubstring(a, b string) string {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 || len(br) == 0 {
		return ""
	}
	prev := make([]int, len(br)+1)
	bestLen, bestEnd := 0, 0
	for i := 1; i <= len(ar); i++ {
		cur := make([]int, len(br)+1)
		for j := 1; j <= len(br); j++ {
			if ar[i-1] != br[j-1] {
				continue
			}
			cur[j] = prev[j-1] + 1
			if cur[j] > bestLen {
				bestLen = cur[j]
				bestEnd = i
			}
		}
		prev = cur
	}
	if bestLen == 0 {
		return ""
	}
	return string(ar[bestEnd-bestLen : bestEnd])
}
