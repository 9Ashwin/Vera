package knowledge

import (
	"slices"
	"strings"
	"unicode"
)

const defaultMMRLambda = 0.7

// SelectMMR reorders retrieved search hits using Maximal Marginal Relevance so redundant
// chunks from the same section do not crowd out complementary policies.
func SelectMMR(hits []SearchHit, limit int, lambda float64) []SearchHit {
	if limit <= 0 || len(hits) <= 1 || len(hits) <= limit {
		if limit > 0 && len(hits) > limit {
			return slices.Clone(hits[:limit])
		}
		return slices.Clone(hits)
	}
	if lambda <= 0 || lambda > 1 {
		lambda = defaultMMRLambda
	}

	maxScore := 0.0
	for _, h := range hits {
		if h.Score > maxScore {
			maxScore = h.Score
		}
	}

	tokenSets := make([]map[string]struct{}, len(hits))
	normScores := make([]float64, len(hits))
	for i, h := range hits {
		tokenSets[i] = mmrFeatureSet(h.Title + "\n" + h.Content)
		if maxScore > 0 {
			normScores[i] = h.Score / maxScore
		}
	}

	selected := make([]int, 0, limit)
	used := make([]bool, len(hits))
	selected = append(selected, 0)
	used[0] = true

	for len(selected) < limit {
		bestIdx := -1
		bestMMR := -1e9
		for i := range hits {
			if used[i] {
				continue
			}
			maxSim := 0.0
			for _, selIdx := range selected {
				sim := jaccardSimilarity(tokenSets[i], tokenSets[selIdx])
				if sim > maxSim {
					maxSim = sim
				}
			}
			mmrScore := lambda*normScores[i] - (1-lambda)*maxSim
			if mmrScore > bestMMR {
				bestMMR = mmrScore
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			break
		}
		selected = append(selected, bestIdx)
		used[bestIdx] = true
	}

	out := make([]SearchHit, 0, len(selected))
	for _, idx := range selected {
		out = append(out, hits[idx])
	}
	return out
}

func mmrFeatureSet(text string) map[string]struct{} {
	set := make(map[string]struct{})
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return set
	}
	for _, field := range strings.Fields(lower) {
		trimmed := strings.TrimFunc(field, func(r rune) bool {
			return unicode.IsPunct(r) || unicode.IsSymbol(r)
		})
		if trimmed != "" {
			set[trimmed] = struct{}{}
		}
	}
	var cjk []rune
	for _, r := range lower {
		if isCJK(r) {
			cjk = append(cjk, r)
		} else {
			addCJKGrams(set, cjk)
			cjk = cjk[:0]
		}
	}
	addCJKGrams(set, cjk)
	return set
}

func addCJKGrams(dst map[string]struct{}, runes []rune) {
	for i := 0; i+1 < len(runes); i++ {
		dst[string(runes[i:i+2])] = struct{}{}
	}
}

func jaccardSimilarity(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
