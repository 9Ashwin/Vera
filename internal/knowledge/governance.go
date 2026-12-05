package knowledge

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

const (
	DocKindRule     = "rule"
	DocKindDocument = "document"
	DocKindFAQ      = "faq"
)

func normalizeDocKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case DocKindRule:
		return DocKindRule
	case DocKindFAQ:
		return DocKindFAQ
	default:
		return DocKindDocument
	}
}

func cleanStringSlice(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func parseJSONStringSlice(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var parsed []string
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	return cleanStringSlice(parsed)
}

func marshalJSONStringSlice(items []string) []byte {
	cleaned := cleanStringSlice(items)
	if cleaned == nil {
		cleaned = []string{}
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return []byte("[]")
	}
	return encoded
}

// applyAuthorityAndDiversity enforces Meituan AIDE authority tiering (mandatory rules above reference docs/FAQs)
// while preserving MMR diversity within each authority tier.
func applyAuthorityAndDiversity(hits []SearchHit, topK int, lambda float64) []SearchHit {
	if len(hits) == 0 || topK <= 0 {
		return nil
	}
	var rules, refs []SearchHit
	for _, h := range hits {
		if strings.EqualFold(h.DocKind, DocKindRule) {
			rules = append(rules, h)
		} else {
			refs = append(refs, h)
		}
	}
	slices.SortStableFunc(rules, func(a, b SearchHit) int {
		return cmp.Compare(b.Score, a.Score)
	})
	selectedRules := SelectMMR(rules, topK, lambda)
	if len(selectedRules) >= topK || len(refs) == 0 {
		return selectedRules
	}
	selectedRefs := SelectMMR(refs, topK-len(selectedRules), lambda)
	return append(selectedRules, selectedRefs...)
}
