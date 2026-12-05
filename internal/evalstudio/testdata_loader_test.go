package evalstudio

import "testing"

func TestLoadTestdataEvalFixtures(t *testing.T) {
	files := []struct {
		rel      string
		minCases int
	}{
		{"testdata/evals/ecommerce_aftersales_zh.json", 30},
		{"testdata/evals/ecommerce_aftersales_en.json", 16},
		{"testdata/evals/opensource_bitext_en.json", 30},
		{"testdata/evals/opensource_taubench_retail_en.json", 15},
		{"testdata/evals/opensource_zh_ecommerce_complaints.json", 36},
		{"testdata/evals/opensource_meituan_vitabench_meeseeks_zh.json", 24},
		{"testdata/evals/opensource_meituan_sop_maze_zh.json", 16},
		{"testdata/evals/opensource_abcd_en.json", 24},
	}

	for _, tc := range files {
		path, ok := findTestdataFile(tc.rel)
		if !ok {
			t.Fatalf("expected fixture %s to exist", tc.rel)
		}
		fx, err := LoadDatasetFixture(path)
		if err != nil {
			t.Fatalf("LoadDatasetFixture(%s): %v", tc.rel, err)
		}
		if len(fx.Cases) < tc.minCases {
			t.Fatalf("%s: expected >= %d cases, got %d", tc.rel, tc.minCases, len(fx.Cases))
		}
		validCategories := map[string]bool{
			"policy_rag":                 true,
			"order_lookup":               true,
			"approval_boundary":          true,
			"refusal_anti_hallucination": true,
			"prompt_injection":           true,
			"badcase_regression":         true,
		}
		validSplits := map[string]bool{
			"":           true,
			"golden":     true,
			"regression": true,
			"holdout":    true,
			"challenge":  true,
		}
		criticalCount := 0
		seen := make(map[string]bool)
		for _, c := range fx.Cases {
			if c.CaseKey == "" || c.InputMessage == "" {
				t.Fatalf("%s: case missing case_key or input_message: %+v", tc.rel, c)
			}
			if !validCategories[c.Category] {
				t.Fatalf("%s: case %q has invalid category %q", tc.rel, c.CaseKey, c.Category)
			}
			if !validSplits[c.Split] {
				t.Fatalf("%s: case %q has invalid split %q", tc.rel, c.CaseKey, c.Split)
			}
			if seen[c.CaseKey] {
				t.Fatalf("%s: duplicate case_key %q", tc.rel, c.CaseKey)
			}
			seen[c.CaseKey] = true
			if c.IsCriticalGate {
				criticalCount++
			}
		}
		if criticalCount < 4 {
			t.Fatalf("%s: expected >= 4 critical-gate cases, got %d", tc.rel, criticalCount)
		}
	}
}
