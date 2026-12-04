package modelcatalog

import (
	"math"
	"testing"
)

func TestEstimateCostUSD(t *testing.T) {
	t.Parallel()

	// Semantic cache / zero tokens cost 0.
	if got := EstimateCostUSD("semantic_cache", 1000, 500); got != 0 {
		t.Fatalf("semantic_cache cost = %v, want 0", got)
	}
	if got := EstimateCostUSD("gpt-4o-mini", 0, 0); got != 0 {
		t.Fatalf("zero token cost = %v, want 0", got)
	}

	// gpt-4o-mini: $0.15/1M in, $0.60/1M out => 1M in + 1M out = $0.75
	gotMini := EstimateCostUSD("openai/gpt-4o-mini", 1_000_000, 1_000_000)
	if math.Abs(gotMini-0.75) > 1e-9 {
		t.Fatalf("gpt-4o-mini cost = %v, want 0.75", gotMini)
	}

	// deepseek-ai/DeepSeek-V3: $0.27/1M in, $1.10/1M out => 500k in + 200k out = 0.135 + 0.22 = 0.355
	gotDS := EstimateCostUSD("deepseek-ai/DeepSeek-V3", 500_000, 200_000)
	if math.Abs(gotDS-0.355) > 1e-9 {
		t.Fatalf("deepseek-v3 cost = %v, want 0.355", gotDS)
	}

	// Unknown model uses conservative fallback ($0.50 in / $1.50 out)
	gotUnknown := EstimateCostUSD("custom-internal-model", 1_000_000, 1_000_000)
	if math.Abs(gotUnknown-2.0) > 1e-9 {
		t.Fatalf("unknown fallback cost = %v, want 2.0", gotUnknown)
	}
}
