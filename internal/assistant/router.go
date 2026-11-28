package assistant

import (
	"cmp"
	"net/http"
	"sync"
	"time"

	"github.com/felinics/twilight/provider/openai/completions"
	"github.com/felinics/twilight/sdk"
)

// ModelSlot identifies a logical model routing role.
type ModelSlot string

const (
	SlotPrimary  ModelSlot = "primary"
	SlotFast     ModelSlot = "fast"
	SlotFallback ModelSlot = "fallback"
)

// RouterConfig configures OpenAI-compatible endpoints and model names for each slot.
type RouterConfig struct {
	BaseURL       string
	APIKey        string
	PrimaryModel  string
	FastModel     string
	FallbackModel string
	HTTPClient    *http.Client
	Provider      sdk.Provider // Optional custom sdk.Provider override (e.g. Anthropic, Gemini, or unit-test stub).
}

// ModelRouter routes requests across primary, fast, and fallback model slots with circuit-breaker failover.
type ModelRouter struct {
	provider      sdk.Provider
	primaryModel  string
	fastModel     string
	fallbackModel string

	mu           sync.Mutex
	primaryFails int
	openUntil    time.Time
}

func NewModelRouter(cfg RouterConfig) *ModelRouter {
	prov := cfg.Provider
	if prov == nil {
		opts := []completions.Option{
			completions.WithAPIKey(cmp.Or(cfg.APIKey, "sk-placeholder")),
		}
		if cfg.BaseURL != "" {
			opts = append(opts, completions.WithBaseURL(cfg.BaseURL))
		}
		if cfg.HTTPClient != nil {
			opts = append(opts, completions.WithHTTPClient(cfg.HTTPClient))
		}
		prov = completions.New(opts...)
	}

	primary := cmp.Or(cfg.PrimaryModel, "gpt-4o-mini")
	fast := cmp.Or(cfg.FastModel, primary)

	return &ModelRouter{
		provider:      prov,
		primaryModel:  primary,
		fastModel:     fast,
		fallbackModel: cfg.FallbackModel,
	}
}

// Provider returns the underlying Twilight SDK provider.
func (r *ModelRouter) Provider() sdk.Provider {
	return r.provider
}

// ChatModel binds a model ID to the router's provider for streaming or non-streaming calls.
func (r *ModelRouter) ChatModel(modelID string) *sdk.Model {
	return &sdk.Model{
		ID:       modelID,
		Provider: r.provider,
	}
}

// Resolve picks the active slot and model name, honoring the primary circuit breaker.
func (r *ModelRouter) Resolve(preferred ModelSlot) (ModelSlot, string) {
	if preferred == SlotFast {
		return SlotFast, r.fastModel
	}
	if preferred == SlotFallback && r.fallbackModel != "" {
		return SlotFallback, r.fallbackModel
	}

	r.mu.Lock()
	open := time.Now().Before(r.openUntil)
	r.mu.Unlock()

	if open && r.fallbackModel != "" {
		return SlotFallback, r.fallbackModel
	}
	return SlotPrimary, r.primaryModel
}

// FallbackModel returns the configured fallback model name, or empty string if unset.
func (r *ModelRouter) FallbackModel() string {
	return r.fallbackModel
}

// RecordPrimaryFailure increments failure count and opens the circuit briefly after repeated errors.
func (r *ModelRouter) RecordPrimaryFailure() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.primaryFails++
	if r.primaryFails >= 2 {
		r.openUntil = time.Now().Add(30 * time.Second)
	}
}

// RecordPrimarySuccess resets the primary circuit breaker.
func (r *ModelRouter) RecordPrimarySuccess() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.primaryFails = 0
	r.openUntil = time.Time{}
}
