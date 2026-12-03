package modelcatalog

import (
	"cmp"
	"slices"
	"strings"
)

// ModelSpec describes curated capability and limit metadata for an LLM model.
type ModelSpec struct {
	Provider           string `json:"provider"`
	ModelID            string `json:"model_id"`
	DisplayName        string `json:"display_name"`
	ContextWindow      int    `json:"context_window"`
	MaxOutputTokens    int    `json:"max_output_tokens"`
	SupportsVision     bool   `json:"supports_vision"`
	SupportsTools      bool   `json:"supports_tools"`
	SupportsStreaming  bool   `json:"supports_streaming"`
	SupportsThinking   bool   `json:"supports_thinking"`
	SupportsJSONSchema bool   `json:"supports_json_schema"`
	CostTier           string `json:"cost_tier"`
	Deprecated         bool   `json:"deprecated,omitzero"`
}

// ActiveSlotSummary describes a configured Vera model slot (primary, fast, fallback)
// paired with its matched catalog specification when known.
type ActiveSlotSummary struct {
	Role    string     `json:"role"`
	ModelID string     `json:"model_id"`
	Known   bool       `json:"known"`
	Spec    *ModelSpec `json:"spec,omitzero"`
}

// CatalogResponse is the JSON-ready payload rendered by /api/v1/desk/models/catalog.
type CatalogResponse struct {
	ActiveProvider string              `json:"active_provider"`
	Slots          []ActiveSlotSummary `json:"slots"`
	Providers      []string            `json:"providers"`
	Models         []ModelSpec         `json:"models"`
}

// Catalog is an immutable, concurrency-safe registry of curated LLM model specifications.
type Catalog struct {
	specs []ModelSpec
}

var defaultCatalog = New(curatedModels()...)

// Default returns the built-in curated model catalog.
func Default() *Catalog {
	return defaultCatalog
}

// New constructs a Catalog from specs. If no specs are passed, curated defaults are used.
func New(specs ...ModelSpec) *Catalog {
	if len(specs) == 0 {
		specs = curatedModels()
	}
	copied := make([]ModelSpec, len(specs))
	for i, s := range specs {
		s.Provider = NormalizeProvider(s.Provider)
		s.ModelID = strings.ToLower(strings.TrimSpace(s.ModelID))
		copied[i] = s
	}
	return &Catalog{specs: copied}
}

// NormalizeProvider maps provider configuration aliases (e.g., "openai_completions",
// "openai_responses", "google", "dashscope", "zhipu") to canonical catalog provider IDs.
func NormalizeProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "":
		return ""
	case "openai", "openai_completions", "openai_responses", "openai-compatible", "openai_compatible", "azure_openai":
		return "openai"
	case "anthropic", "claude":
		return "anthropic"
	case "gemini", "google", "google_genai", "vertex":
		return "gemini"
	case "deepseek":
		return "deepseek"
	case "qwen", "dashscope", "alibaba":
		return "qwen"
	case "glm", "zhipu", "bigmodel":
		return "glm"
	default:
		return strings.ToLower(strings.TrimSpace(provider))
	}
}

// Lookup resolves modelID (optionally restricted to provider) using exact match first,
// followed by longest normalized delimited-prefix fallback (e.g., "gpt-4o-2024-11-20" -> "gpt-4o").
func (c *Catalog) Lookup(provider, modelID string) (ModelSpec, bool) {
	if c == nil {
		return ModelSpec{}, false
	}
	normProvider := NormalizeProvider(provider)
	normModel := strings.ToLower(strings.TrimSpace(modelID))
	if normModel == "" {
		return ModelSpec{}, false
	}

	// Strip optional "models/" (Gemini) or "<provider>/" (OpenRouter/gateway) prefixes.
	if trimmed, ok := strings.CutPrefix(normModel, "models/"); ok {
		normModel = trimmed
		if normProvider == "" {
			normProvider = "gemini"
		}
	} else if prefix, rest, ok := strings.Cut(normModel, "/"); ok && rest != "" {
		if normProvider == "" {
			normProvider = NormalizeProvider(prefix)
		}
		normModel = rest
	}

	// 1. Exact match.
	for _, spec := range c.specs {
		if normProvider != "" && spec.Provider != normProvider {
			continue
		}
		if spec.ModelID == normModel {
			return spec, true
		}
	}

	// 2. Longest delimited prefix fallback (e.g. gpt-4o-mini-2024-07-18 -> gpt-4o-mini).
	var (
		best    ModelSpec
		bestLen int
		found   bool
	)
	for _, spec := range c.specs {
		if normProvider != "" && spec.Provider != normProvider {
			continue
		}
		if hasModelPrefix(normModel, spec.ModelID) && len(spec.ModelID) > bestLen {
			best = spec
			bestLen = len(spec.ModelID)
			found = true
		}
	}
	return best, found
}

// List returns a copy of curated models, optionally filtered by provider.
func (c *Catalog) List(provider string) []ModelSpec {
	if c == nil {
		return nil
	}
	normProvider := NormalizeProvider(provider)
	if normProvider == "" {
		return slices.Clone(c.specs)
	}
	out := make([]ModelSpec, 0, len(c.specs))
	for _, spec := range c.specs {
		if spec.Provider == normProvider {
			out = append(out, spec)
		}
	}
	return out
}

// Providers returns the sorted unique provider identifiers present in c.
func (c *Catalog) Providers() []string {
	if c == nil {
		return nil
	}
	seen := make(map[string]struct{}, 8)
	var providers []string
	for _, spec := range c.specs {
		if _, ok := seen[spec.Provider]; ok {
			continue
		}
		seen[spec.Provider] = struct{}{}
		providers = append(providers, spec.Provider)
	}
	slices.Sort(providers)
	return providers
}

// SummaryForConfig builds a CatalogResponse combining active model slots with curated model specs.
// If a configured model is not found under activeProvider (e.g. OpenAI-compatible gateways
// serving DeepSeek/Qwen/GLM models), Lookup falls back to a provider-agnostic search.
func (c *Catalog) SummaryForConfig(activeProvider, primary, fast, fallback string) CatalogResponse {
	normActive := NormalizeProvider(activeProvider)
	buildSlot := func(role, modelID string) ActiveSlotSummary {
		trimmed := strings.TrimSpace(modelID)
		slot := ActiveSlotSummary{
			Role:    role,
			ModelID: trimmed,
		}
		if trimmed == "" {
			return slot
		}
		spec, ok := c.Lookup(normActive, trimmed)
		if !ok && normActive != "" {
			spec, ok = c.Lookup("", trimmed)
		}
		if ok {
			slot.Known = true
			slot.Spec = new(spec)
		}
		return slot
	}

	slots := []ActiveSlotSummary{
		buildSlot("primary", primary),
		buildSlot("fast", fast),
		buildSlot("fallback", fallback),
	}

	return CatalogResponse{
		ActiveProvider: cmp.Or(normActive, strings.TrimSpace(activeProvider)),
		Slots:          slots,
		Providers:      c.Providers(),
		Models:         c.List(""),
	}
}

// Package-level helpers operating on Default().

// Lookup resolves modelID in Default().
func Lookup(provider, modelID string) (ModelSpec, bool) {
	return defaultCatalog.Lookup(provider, modelID)
}

// List returns curated models from Default(), optionally filtered by provider.
func List(provider string) []ModelSpec {
	return defaultCatalog.List(provider)
}

// SummaryForConfig builds a CatalogResponse from Default().
func SummaryForConfig(activeProvider, primary, fast, fallback string) CatalogResponse {
	return defaultCatalog.SummaryForConfig(activeProvider, primary, fast, fallback)
}

func hasModelPrefix(modelID, baseID string) bool {
	if len(modelID) <= len(baseID) || !strings.HasPrefix(modelID, baseID) {
		return false
	}
	switch modelID[len(baseID)] {
	case '-', ':', '@', '.', '/':
		return true
	default:
		return false
	}
}

func curatedModels() []ModelSpec {
	return []ModelSpec{
		// OpenAI
		{
			Provider:           "openai",
			ModelID:            "gpt-5",
			DisplayName:        "GPT-5",
			ContextWindow:      400000,
			MaxOutputTokens:    128000,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "high",
		},
		{
			Provider:           "openai",
			ModelID:            "gpt-5-mini",
			DisplayName:        "GPT-5 mini",
			ContextWindow:      400000,
			MaxOutputTokens:    128000,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
		{
			Provider:           "openai",
			ModelID:            "gpt-4.1",
			DisplayName:        "GPT-4.1",
			ContextWindow:      1047576,
			MaxOutputTokens:    32768,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "openai",
			ModelID:            "gpt-4.1-mini",
			DisplayName:        "GPT-4.1 mini",
			ContextWindow:      1047576,
			MaxOutputTokens:    32768,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
		{
			Provider:           "openai",
			ModelID:            "gpt-4o",
			DisplayName:        "GPT-4o",
			ContextWindow:      128000,
			MaxOutputTokens:    16384,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "openai",
			ModelID:            "gpt-4o-mini",
			DisplayName:        "GPT-4o mini",
			ContextWindow:      128000,
			MaxOutputTokens:    16384,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
		{
			Provider:           "openai",
			ModelID:            "o3-mini",
			DisplayName:        "o3-mini",
			ContextWindow:      200000,
			MaxOutputTokens:    100000,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},

		// Anthropic
		{
			Provider:           "anthropic",
			ModelID:            "claude-sonnet-4-5",
			DisplayName:        "Claude Sonnet 4.5",
			ContextWindow:      200000,
			MaxOutputTokens:    64000,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "anthropic",
			ModelID:            "claude-sonnet-4-20250514",
			DisplayName:        "Claude Sonnet 4",
			ContextWindow:      200000,
			MaxOutputTokens:    64000,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "anthropic",
			ModelID:            "claude-3-7-sonnet",
			DisplayName:        "Claude 3.7 Sonnet",
			ContextWindow:      200000,
			MaxOutputTokens:    64000,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "anthropic",
			ModelID:            "claude-3-5-haiku",
			DisplayName:        "Claude 3.5 Haiku",
			ContextWindow:      200000,
			MaxOutputTokens:    8192,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},

		// Gemini
		{
			Provider:           "gemini",
			ModelID:            "gemini-2.5-pro",
			DisplayName:        "Gemini 2.5 Pro",
			ContextWindow:      1048576,
			MaxOutputTokens:    65536,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "high",
		},
		{
			Provider:           "gemini",
			ModelID:            "gemini-2.5-flash",
			DisplayName:        "Gemini 2.5 Flash",
			ContextWindow:      1048576,
			MaxOutputTokens:    65536,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
		{
			Provider:           "gemini",
			ModelID:            "gemini-2.0-flash",
			DisplayName:        "Gemini 2.0 Flash",
			ContextWindow:      1048576,
			MaxOutputTokens:    8192,
			SupportsVision:     true,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},

		// DeepSeek
		{
			Provider:           "deepseek",
			ModelID:            "deepseek-chat",
			DisplayName:        "DeepSeek Chat",
			ContextWindow:      128000,
			MaxOutputTokens:    8192,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
		{
			Provider:           "deepseek",
			ModelID:            "deepseek-reasoner",
			DisplayName:        "DeepSeek Reasoner",
			ContextWindow:      128000,
			MaxOutputTokens:    65536,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},

		// Qwen
		{
			Provider:           "qwen",
			ModelID:            "qwen-plus",
			DisplayName:        "Qwen Plus",
			ContextWindow:      131072,
			MaxOutputTokens:    8192,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   true,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
		{
			Provider:           "qwen",
			ModelID:            "qwen-max",
			DisplayName:        "Qwen Max",
			ContextWindow:      32768,
			MaxOutputTokens:    8192,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "qwen",
			ModelID:            "qwen-turbo",
			DisplayName:        "Qwen Turbo",
			ContextWindow:      1000000,
			MaxOutputTokens:    8192,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},

		// GLM
		{
			Provider:           "glm",
			ModelID:            "glm-4-plus",
			DisplayName:        "GLM-4 Plus",
			ContextWindow:      128000,
			MaxOutputTokens:    4096,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "medium",
		},
		{
			Provider:           "glm",
			ModelID:            "glm-4-flash",
			DisplayName:        "GLM-4 Flash",
			ContextWindow:      128000,
			MaxOutputTokens:    4096,
			SupportsVision:     false,
			SupportsTools:      true,
			SupportsStreaming:  true,
			SupportsThinking:   false,
			SupportsJSONSchema: true,
			CostTier:           "low",
		},
	}
}
