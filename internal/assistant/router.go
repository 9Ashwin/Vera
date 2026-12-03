package assistant

import (
	"cmp"
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"google.golang.org/adk/v2/model"
)

// ModelSlot identifies a logical model routing role.
type ModelSlot string

const (
	SlotPrimary  ModelSlot = "primary"
	SlotFast     ModelSlot = "fast"
	SlotFallback ModelSlot = "fallback"
)

// ProviderType selects which native ADK model.LLM connector NewModelRouter constructs.
type ProviderType string

const (
	ProviderOpenAICompletions ProviderType = "openai_completions"
	ProviderOpenAIResponses   ProviderType = "openai_responses"
	ProviderAnthropic         ProviderType = "anthropic"
	ProviderGoogle            ProviderType = "google"
	ProviderGemini            ProviderType = "gemini"
)

// RouterConfig configures provider backend, endpoints, and model names for each slot.
type RouterConfig struct {
	ProviderType  ProviderType
	BaseURL       string
	APIKey        string
	PrimaryModel  string
	FastModel     string
	FallbackModel string
	HTTPClient    *http.Client

	// Optional pre-built ADK model.LLM / ResilientRouter overrides (used by boot and unit tests).
	ResilientRouter *adkruntime.ResilientRouter
	PrimaryLLM      model.LLM
	FastLLM         model.LLM
	FallbackLLM     model.LLM
}

// ModelRouter routes requests across primary, fast, and fallback ADK model.LLM slots with circuit-breaker failover.
type ModelRouter struct {
	providerKind  adkruntime.ProviderKind
	resilient     *adkruntime.ResilientRouter
	primaryLLM    model.LLM
	fastLLM       model.LLM
	fallbackLLM   model.LLM
	primaryModel  string
	fastModel     string
	fallbackModel string

	mu           sync.Mutex
	primaryFails int
	openUntil    time.Time
}

// NewModelRouter builds a ModelRouter backed by ADK-Go v2 model.LLM connectors and adkruntime.ResilientRouter.
func NewModelRouter(cfg RouterConfig) *ModelRouter {
	if cfg.ResilientRouter != nil {
		primary := cfg.ResilientRouter.PrimaryModel()
		fast := cfg.ResilientRouter.FastModel()
		fallback := cfg.ResilientRouter.FallbackModel()
		fallbackName := ""
		if fallback != nil {
			fallbackName = fallback.Name()
		}
		return &ModelRouter{
			providerKind:  mapProviderKind(cfg.ProviderType),
			resilient:     cfg.ResilientRouter,
			primaryLLM:    primary,
			fastLLM:       fast,
			fallbackLLM:   fallback,
			primaryModel:  primary.Name(),
			fastModel:     fast.Name(),
			fallbackModel: fallbackName,
		}
	}

	kind := mapProviderKind(cfg.ProviderType)
	primaryName := cmp.Or(strings.TrimSpace(cfg.PrimaryModel), "gpt-4o-mini")
	fastName := cmp.Or(strings.TrimSpace(cfg.FastModel), primaryName)
	fallbackName := strings.TrimSpace(cfg.FallbackModel)

	ctx := context.Background()
	primaryLLM := cfg.PrimaryLLM
	if primaryLLM == nil {
		primaryLLM = mustBuildADKModel(ctx, adkruntime.ModelConfig{
			Provider:   kind,
			ModelName:  primaryName,
			APIKey:     cfg.APIKey,
			BaseURL:    cfg.BaseURL,
			HTTPClient: cfg.HTTPClient,
		})
	} else {
		primaryName = cmp.Or(primaryLLM.Name(), primaryName)
	}

	fastLLM := cfg.FastLLM
	if fastLLM == nil {
		if fastName == primaryName {
			fastLLM = primaryLLM
		} else if cfg.PrimaryLLM != nil {
			fastLLM = primaryLLM
		} else {
			fastLLM = mustBuildADKModel(ctx, adkruntime.ModelConfig{
				Provider:   kind,
				ModelName:  fastName,
				APIKey:     cfg.APIKey,
				BaseURL:    cfg.BaseURL,
				HTTPClient: cfg.HTTPClient,
			})
		}
	} else {
		fastName = cmp.Or(fastLLM.Name(), fastName)
	}

	fallbackLLM := cfg.FallbackLLM
	if fallbackLLM == nil && fallbackName != "" && cfg.PrimaryLLM == nil {
		fallbackLLM = mustBuildADKModel(ctx, adkruntime.ModelConfig{
			Provider:   kind,
			ModelName:  fallbackName,
			APIKey:     cfg.APIKey,
			BaseURL:    cfg.BaseURL,
			HTTPClient: cfg.HTTPClient,
		})
	} else if fallbackLLM != nil {
		fallbackName = cmp.Or(fallbackLLM.Name(), fallbackName)
	}

	resilient, _ := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary:  primaryLLM,
		Fast:     fastLLM,
		Fallback: fallbackLLM,
	})

	return &ModelRouter{
		providerKind:  kind,
		resilient:     resilient,
		primaryLLM:    primaryLLM,
		fastLLM:       fastLLM,
		fallbackLLM:   fallbackLLM,
		primaryModel:  primaryName,
		fastModel:     fastName,
		fallbackModel: fallbackName,
	}
}

func mapProviderKind(pt ProviderType) adkruntime.ProviderKind {
	switch strings.ToLower(strings.TrimSpace(string(pt))) {
	case "anthropic", "claude":
		return adkruntime.ProviderAnthropic
	case "google", "gemini", "google_ai", "google_genai":
		return adkruntime.ProviderGemini
	case "openai_responses", "responses":
		return adkruntime.ProviderOpenAIResponses
	default:
		return adkruntime.ProviderOpenAICompletions
	}
}

func mustBuildADKModel(ctx context.Context, cfg adkruntime.ModelConfig) model.LLM {
	if strings.TrimSpace(cfg.APIKey) == "" {
		cfg.APIKey = "sk-placeholder"
	}
	llm, err := adkruntime.NewProviderModel(ctx, cfg)
	if err != nil {
		panic("assistant: build ADK provider model: " + err.Error())
	}
	return llm
}

// ProviderKind returns the canonical ADK provider kind configured on this router.
func (r *ModelRouter) ProviderKind() adkruntime.ProviderKind {
	return r.providerKind
}

// ResilientRouter returns the underlying ADK adkruntime.ResilientRouter.
func (r *ModelRouter) ResilientRouter() *adkruntime.ResilientRouter {
	return r.resilient
}

// PrimaryLLM returns the configured primary ADK model.LLM.
func (r *ModelRouter) PrimaryLLM() model.LLM {
	return r.primaryLLM
}

// FastLLM returns the configured fast ADK model.LLM (falling back to primary).
func (r *ModelRouter) FastLLM() model.LLM {
	if r.fastLLM != nil {
		return r.fastLLM
	}
	return r.primaryLLM
}

// FallbackLLM returns the configured fallback ADK model.LLM, or nil if unset.
func (r *ModelRouter) FallbackLLM() model.LLM {
	return r.fallbackLLM
}

// ModelForSlot returns the ADK model.LLM corresponding to slot.
func (r *ModelRouter) ModelForSlot(slot ModelSlot) model.LLM {
	switch slot {
	case SlotFast:
		return r.FastLLM()
	case SlotFallback:
		if r.fallbackLLM != nil {
			return r.fallbackLLM
		}
		return r.primaryLLM
	default:
		return r.primaryLLM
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
