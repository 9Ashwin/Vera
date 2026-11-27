package assistant

import (
	"cmp"
	"net/http"
	"sync"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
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
}

// ModelRouter routes requests across primary, fast, and fallback model slots with simple circuit-breaker failover.
type ModelRouter struct {
	client        openai.Client
	primaryModel  string
	fastModel     string
	fallbackModel string

	mu            sync.Mutex
	primaryFails  int
	openUntil     time.Time
}

func NewModelRouter(cfg RouterConfig) *ModelRouter {
	opts := []option.RequestOption{
		option.WithAPIKey(cmp.Or(cfg.APIKey, "sk-placeholder")),
		option.WithMaxRetries(0), // Router handles deterministic fallback explicitly.
	}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	client := openai.NewClient(opts...)
	primary := cmp.Or(cfg.PrimaryModel, "gpt-4o-mini")
	fast := cmp.Or(cfg.FastModel, primary)

	return &ModelRouter{
		client:        client,
		primaryModel:  primary,
		fastModel:     fast,
		fallbackModel: cfg.FallbackModel,
	}
}

// Client returns the underlying OpenAI-compatible SDK client.
func (r *ModelRouter) Client() openai.Client {
	return r.client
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
