package knowledge

import (
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestValidateSearchStrategyNormalization(t *testing.T) {
	strategy, warnings := ValidateSearchStrategy("退货运费险怎么赔付", SearchStrategy{
		Mode:               "custom",
		BM25Weight:         -1,
		VectorWeight:       0,
		TopK:               99,
		RuleAdjacentWindow: 5,
		Categories:         []string{" Returns ", "returns", ""},
	})
	if strategy.TopK != 10 {
		t.Fatalf("top_k = %d, want 10", strategy.TopK)
	}
	if strategy.KeywordQuery == "" || strategy.SemanticQuery == "" {
		t.Fatalf("expected raw query fallback for empty queries, got %+v", strategy)
	}
	if math.Abs(strategy.BM25Weight+strategy.VectorWeight-1.0) > 0.002 {
		t.Fatalf("expected normalized weights summing to 1.0, got %.3f + %.3f", strategy.BM25Weight, strategy.VectorWeight)
	}
	if strategy.RuleAdjacentWindow != maxAdjacentWindow {
		t.Fatalf("rule_adjacent_window = %d, want %d", strategy.RuleAdjacentWindow, maxAdjacentWindow)
	}
	if len(strategy.Categories) != 1 || strategy.Categories[0] != "Returns" {
		t.Fatalf("unexpected normalized categories: %v", strategy.Categories)
	}
	if len(warnings) == 0 {
		t.Fatalf("expected normalization warnings")
	}
}

func TestBuildAutoSearchStrategyAdaptsWeights(t *testing.T) {
	exact := BuildAutoSearchStrategy("请问 48小时内破损理赔怎么算 ORD-50001", 4, nil)
	if exact.BM25Weight <= exact.VectorWeight {
		t.Fatalf("expected higher BM25 weight for exact anchor query, got %+v", exact)
	}
	if strings.Contains(exact.KeywordQuery, "请问") {
		t.Fatalf("expected filler stripped from keyword_query, got %q", exact.KeywordQuery)
	}
	if exact.RuleAdjacentWindow != 1 || exact.ParentPromoteHitThreshold != 2 {
		t.Fatalf("expected rule adjacent expansion & parent promotion enabled, got %+v", exact)
	}

	colloquial := BuildAutoSearchStrategy("耳机刚买回来感觉音质发闷戴久了耳朵不舒服怎么办", 4, nil)
	if colloquial.VectorWeight <= colloquial.BM25Weight {
		t.Fatalf("expected higher vector weight for colloquial query, got %+v", colloquial)
	}
}

func TestFuseWeightedRRFPreservesRuleBoostAndWeights(t *testing.T) {
	docA := uuid.New()
	docB := uuid.New()
	cA := uuid.New()
	cB := uuid.New()

	bm25 := []SearchHit{{ChunkID: cA, DocID: docA, Title: "Rule A", DocKind: DocKindRule, Score: 12}}
	vec := []SearchHit{{ChunkID: cB, DocID: docB, Title: "Doc B", DocKind: "guide", Score: 0.9}}

	bm25Heavy := fuseWeightedRRF(bm25, vec, 4, 0.8, 0.2)
	if len(bm25Heavy) != 2 || bm25Heavy[0].ChunkID != cA {
		t.Fatalf("expected cA first under bm25-heavy weights, got %+v", bm25Heavy)
	}

	// Default 0.545/0.455 matches legacy 1.2/1.0 weighting closely.
	legacy := fuseRRF(bm25, vec, 4)
	weighted := fuseWeightedRRF(bm25, vec, 4, 1.2/2.2, 1.0/2.2)
	if math.Abs(legacy[0].Score-weighted[0].Score) > 0.01 {
		t.Fatalf("score drift between legacy (%.4f) and weighted RRF (%.4f)", legacy[0].Score, weighted[0].Score)
	}
}
