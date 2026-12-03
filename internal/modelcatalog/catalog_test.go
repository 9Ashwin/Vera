package modelcatalog_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/9Ashwin/vera/internal/modelcatalog"
)

func TestExactLookupAllCuratedModels(t *testing.T) {
	expected := map[string][]string{
		"openai":    {"gpt-5", "gpt-5-mini", "gpt-4.1", "gpt-4.1-mini", "gpt-4o", "gpt-4o-mini", "o3-mini"},
		"anthropic": {"claude-sonnet-4-5", "claude-sonnet-4-20250514", "claude-3-7-sonnet", "claude-3-5-haiku"},
		"gemini":    {"gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.0-flash"},
		"deepseek":  {"deepseek-chat", "deepseek-reasoner"},
		"qwen":      {"qwen-plus", "qwen-max", "qwen-turbo"},
		"glm":       {"glm-4-plus", "glm-4-flash"},
	}

	for provider, models := range expected {
		for _, id := range models {
			spec, ok := modelcatalog.Lookup(provider, id)
			if !ok {
				t.Fatalf("Lookup(%q, %q) = not found", provider, id)
			}
			if spec.Provider != provider || spec.ModelID != id {
				t.Fatalf("Lookup(%q, %q) = (%q, %q)", provider, id, spec.Provider, spec.ModelID)
			}
			if spec.ContextWindow <= 0 || spec.MaxOutputTokens <= 0 || spec.DisplayName == "" {
				t.Fatalf("incomplete spec for %s/%s: %+v", provider, id, spec)
			}
		}
	}
}

func TestPrefixSnapshotFallbackLookup(t *testing.T) {
	cases := []struct {
		provider string
		input    string
		wantID   string
		wantOK   bool
	}{
		{provider: "openai", input: "gpt-4o-2024-11-20", wantID: "gpt-4o", wantOK: true},
		{provider: "openai_completions", input: "gpt-4o-mini-2024-07-18", wantID: "gpt-4o-mini", wantOK: true},
		{provider: "openai", input: "gpt-5-2025-08-07", wantID: "gpt-5", wantOK: true},
		{provider: "anthropic", input: "claude-3-7-sonnet-20250219", wantID: "claude-3-7-sonnet", wantOK: true},
		{provider: "gemini", input: "models/gemini-2.5-flash-preview-05-20", wantID: "gemini-2.5-flash", wantOK: true},
		{provider: "", input: "openai/gpt-4.1-mini-2025-04-14", wantID: "gpt-4.1-mini", wantOK: true},
		{provider: "anthropic", input: "gpt-4o", wantID: "", wantOK: false},
		{provider: "openai", input: "gpt-4other", wantID: "", wantOK: false},
		{provider: "", input: "unknown-model-xyz", wantID: "", wantOK: false},
	}

	for _, tc := range cases {
		spec, ok := modelcatalog.Lookup(tc.provider, tc.input)
		if ok != tc.wantOK {
			t.Errorf("Lookup(%q, %q) ok = %v, want %v", tc.provider, tc.input, ok, tc.wantOK)
			continue
		}
		if ok && spec.ModelID != tc.wantID {
			t.Errorf("Lookup(%q, %q) model_id = %q, want %q", tc.provider, tc.input, spec.ModelID, tc.wantID)
		}
	}
}

func TestListProviderFiltering(t *testing.T) {
	all := modelcatalog.List("")
	if len(all) < 21 {
		t.Fatalf("List(\"\") returned %d models, want >= 21", len(all))
	}

	openai := modelcatalog.List("openai_responses")
	if len(openai) != 7 {
		t.Fatalf("List(\"openai_responses\") returned %d models, want 7", len(openai))
	}
	for _, m := range openai {
		if m.Provider != "openai" {
			t.Fatalf("unexpected provider %q in openai list", m.Provider)
		}
	}

	// Mutating returned slice must not affect catalog.
	openai[0].DisplayName = "MUTATED"
	fresh, _ := modelcatalog.Lookup("openai", openai[0].ModelID)
	if fresh.DisplayName == "MUTATED" {
		t.Fatal("List returned uncopied backing slice")
	}
}

func TestSummaryForConfig(t *testing.T) {
	resp := modelcatalog.SummaryForConfig(
		"openai_completions",
		"gpt-4o-2024-11-20",
		"deepseek-chat",
		"custom-internal-model",
	)

	if resp.ActiveProvider != "openai" {
		t.Fatalf("ActiveProvider = %q, want openai", resp.ActiveProvider)
	}
	if len(resp.Slots) != 3 {
		t.Fatalf("len(Slots) = %d, want 3", len(resp.Slots))
	}

	// Primary matched via snapshot prefix under openai.
	if !resp.Slots[0].Known || resp.Slots[0].Spec == nil || resp.Slots[0].Spec.ModelID != "gpt-4o" {
		t.Fatalf("primary slot = %+v, want matched gpt-4o", resp.Slots[0])
	}
	// Fast matched via cross-provider fallback for OpenAI-compatible gateway.
	if !resp.Slots[1].Known || resp.Slots[1].Spec == nil || resp.Slots[1].Spec.ModelID != "deepseek-chat" {
		t.Fatalf("fast slot = %+v, want matched deepseek-chat", resp.Slots[1])
	}
	// Fallback unknown model preserves slot without crashing.
	if resp.Slots[2].Known || resp.Slots[2].Spec != nil || resp.Slots[2].ModelID != "custom-internal-model" {
		t.Fatalf("fallback slot = %+v, want unknown custom-internal-model", resp.Slots[2])
	}

	for _, p := range []string{"anthropic", "deepseek", "gemini", "glm", "openai", "qwen"} {
		if !slices.Contains(resp.Providers, p) {
			t.Fatalf("Providers missing %q: %v", p, resp.Providers)
		}
	}

	// Verify clean JSON serialization.
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("json.Marshal(CatalogResponse) failed: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("empty JSON output")
	}
}
