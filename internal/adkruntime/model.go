package adkruntime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/anthropicmodel"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/config"
)

// ProviderKind selects which native ADK model.LLM connector to construct.
type ProviderKind string

const (
	ProviderOpenAICompletions ProviderKind = "openai_completions"
	ProviderOpenAIResponses   ProviderKind = "openai_responses"
	ProviderAnthropic         ProviderKind = "anthropic"
	ProviderGemini            ProviderKind = "gemini"
)

// ModelConfig configures construction of a single native ADK model.LLM.
type ModelConfig struct {
	Provider      ProviderKind
	ModelName     string
	APIKey        string
	BaseURL       string
	HTTPClient    *http.Client
	MaxTokens     int
	OpenAIOptions []option.RequestOption
}

// NewProviderModel constructs a native ADK model.LLM for OpenAI-compatible, Anthropic, or Gemini providers.
// SDK retries are explicitly disabled (0) so ResilientRouter fails over immediately on transient errors.
func NewProviderModel(ctx context.Context, cfg ModelConfig) (model.LLM, error) {
	modelName := strings.TrimSpace(cfg.ModelName)
	if modelName == "" {
		return nil, errors.New("adkruntime: model name is required")
	}

	kind := normalizeProviderKind(cfg.Provider)
	apiKey := strings.TrimSpace(cfg.APIKey)
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if apiKey == "" && baseURL != "" {
		// OpenAI-compatible local endpoints (Ollama, vLLM, httptest mocks) and Anthropic custom base URLs
		// require an explicit credential value so SDKs do not fall back to ambient env vars or error out.
		apiKey = "sk-placeholder"
	}

	switch kind {
	case ProviderAnthropic:
		return anthropicmodel.NewModel(ctx, modelName, anthropicmodel.ClientConfig{
			APIKey:     apiKey,
			BaseURL:    baseURL,
			HTTPClient: cfg.HTTPClient,
			MaxTokens:  cfg.MaxTokens,
			MaxRetries: new(0),
		})

	case ProviderGemini:
		gcfg := &genai.ClientConfig{
			APIKey:     apiKey,
			HTTPClient: cfg.HTTPClient,
		}
		if apiKey != "" {
			gcfg.Backend = genai.BackendGeminiAPI
		}
		if baseURL != "" {
			gcfg.HTTPOptions = genai.HTTPOptions{BaseURL: baseURL}
		}
		return gemini.NewModel(ctx, modelName, gcfg)

	case ProviderOpenAIResponses:
		opts := make([]option.RequestOption, 0, 1+len(cfg.OpenAIOptions))
		opts = append(opts, option.WithMaxRetries(0))
		opts = append(opts, cfg.OpenAIOptions...)
		return openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
			API:        openaimodel.APIResponses,
			APIKey:     apiKey,
			BaseURL:    baseURL,
			HTTPClient: cfg.HTTPClient,
			Options:    opts,
		})

	default:
		opts := make([]option.RequestOption, 0, 1+len(cfg.OpenAIOptions))
		opts = append(opts, option.WithMaxRetries(0))
		opts = append(opts, cfg.OpenAIOptions...)
		return openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
			API:        openaimodel.APIChatCompletions,
			APIKey:     apiKey,
			BaseURL:    baseURL,
			HTTPClient: cfg.HTTPClient,
			Options:    opts,
		})
	}
}

func normalizeProviderKind(raw ProviderKind) ProviderKind {
	switch strings.ToLower(strings.TrimSpace(string(raw))) {
	case "anthropic", "claude":
		return ProviderAnthropic
	case "gemini", "google", "google_ai", "google_genai":
		return ProviderGemini
	case "openai_responses", "responses":
		return ProviderOpenAIResponses
	default:
		return ProviderOpenAICompletions
	}
}

// NewRouterFromAppConfig builds a ResilientRouter from Vera's application Config.
func NewRouterFromAppConfig(ctx context.Context, cfg config.Config, httpClient *http.Client) (*ResilientRouter, error) {
	provider := normalizeProviderKind(ProviderKind(cfg.LLMProvider))
	primaryName := cmp.Or(strings.TrimSpace(cfg.LLMPrimaryModel), "gpt-4o-mini")
	primary, err := NewProviderModel(ctx, ModelConfig{
		Provider:   provider,
		ModelName:  primaryName,
		APIKey:     cfg.LLMAPIKey,
		BaseURL:    cfg.LLMBaseURL,
		HTTPClient: httpClient,
	})
	if err != nil {
		return nil, fmt.Errorf("adkruntime: init primary model %q: %w", primaryName, err)
	}

	fast := primary
	if fastName := strings.TrimSpace(cfg.LLMFastModel); fastName != "" && fastName != primaryName {
		fast, err = NewProviderModel(ctx, ModelConfig{
			Provider:   provider,
			ModelName:  fastName,
			APIKey:     cfg.LLMAPIKey,
			BaseURL:    cfg.LLMBaseURL,
			HTTPClient: httpClient,
		})
		if err != nil {
			return nil, fmt.Errorf("adkruntime: init fast model %q: %w", fastName, err)
		}
	}

	var fallback model.LLM
	if fallbackName := strings.TrimSpace(cfg.LLMFallbackModel); fallbackName != "" {
		fallback, err = NewProviderModel(ctx, ModelConfig{
			Provider:   provider,
			ModelName:  fallbackName,
			APIKey:     cfg.LLMAPIKey,
			BaseURL:    cfg.LLMBaseURL,
			HTTPClient: httpClient,
		})
		if err != nil {
			return nil, fmt.Errorf("adkruntime: init fallback model %q: %w", fallbackName, err)
		}
	}

	return NewResilientRouter(ResilientRouterConfig{
		Provider: provider,
		Primary:  primary,
		Fast:     fast,
		Fallback: fallback,
	})
}

// ResilientRouterConfig configures a multi-tier ADK model.LLM failover router.
type ResilientRouterConfig struct {
	Provider         ProviderKind
	Primary          model.LLM
	Fast             model.LLM
	Fallback         model.LLM
	FailureThreshold int           // Consecutive transient failures required to open breaker (default 2).
	Cooldown         time.Duration // Duration a tripped breaker stays open before half-open probe (default 30s).
	Now              func() time.Time
}

// CircuitState represents a model breaker's state for observability snapshots.
type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half_open"
)

// ModelTierStatus reports health and circuit-breaker telemetry for one tier.
type ModelTierStatus struct {
	ModelName           string       `json:"model_name"`
	State               CircuitState `json:"state"`
	ConsecutiveFailures int          `json:"consecutive_failures"`
	OpenUntil           time.Time    `json:"open_until,omitzero"`
	LastFailureAt       time.Time    `json:"last_failure_at,omitzero"`
	LastSuccessAt       time.Time    `json:"last_success_at,omitzero"`
	LastError           string       `json:"last_error,omitempty"`
}

// RouterStatus is an immutable observability snapshot of ResilientRouter health.
type RouterStatus struct {
	ActiveModel string           `json:"active_model"`
	Primary     ModelTierStatus  `json:"primary"`
	Fast        *ModelTierStatus `json:"fast,omitempty"`
	Fallback    *ModelTierStatus `json:"fallback,omitempty"`
}

type modelBreaker struct {
	mu           sync.Mutex
	modelName    string
	threshold    int
	cooldown     time.Duration
	now          func() time.Time
	failures     int
	openUntil    time.Time
	lastFailure  time.Time
	lastSuccess  time.Time
	lastErrorMsg string
}

func newModelBreaker(modelName string, threshold int, cooldown time.Duration, now func() time.Time) *modelBreaker {
	return &modelBreaker{
		modelName: modelName,
		threshold: threshold,
		cooldown:  cooldown,
		now:       now,
	}
}

func (b *modelBreaker) isOpen() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.openUntil.IsZero() && b.now().Before(b.openUntil)
}

func (b *modelBreaker) recordFailure(err error) {
	if b == nil {
		return
	}
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	b.lastFailure = now
	if err != nil {
		b.lastErrorMsg = err.Error()
	}
	if b.failures >= b.threshold {
		b.openUntil = now.Add(b.cooldown)
	}
}

func (b *modelBreaker) recordSuccess() {
	if b == nil {
		return
	}
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = 0
	b.openUntil = time.Time{}
	b.lastSuccess = now
	b.lastErrorMsg = ""
}

func (b *modelBreaker) status() ModelTierStatus {
	if b == nil {
		return ModelTierStatus{State: CircuitClosed}
	}
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	state := CircuitClosed
	if !b.openUntil.IsZero() {
		if now.Before(b.openUntil) {
			state = CircuitOpen
		} else {
			state = CircuitHalfOpen
		}
	}
	return ModelTierStatus{
		ModelName:           b.modelName,
		State:               state,
		ConsecutiveFailures: b.failures,
		OpenUntil:           b.openUntil,
		LastFailureAt:       b.lastFailure,
		LastSuccessAt:       b.lastSuccess,
		LastError:           b.lastErrorMsg,
	}
}

// ResilientRouter implements model.LLM with per-tier circuit breakers and immediate failover
// from Primary to Fallback on transient errors (5xx/503/429/timeout) before output is streamed.
type ResilientRouter struct {
	providerKind ProviderKind
	primary      model.LLM
	fast         model.LLM
	fallback     model.LLM

	primaryBreaker  *modelBreaker
	fastBreaker     *modelBreaker
	fallbackBreaker *modelBreaker
}

var (
	_ model.LLM                  = (*ResilientRouter)(nil)
	_ model.RunHTTPOptionsFilter = (*ResilientRouter)(nil)
	_ model.RunLabelsFilter      = (*ResilientRouter)(nil)
)

// NewResilientRouter constructs a ResilientRouter over the supplied ADK model.LLM tiers.
func NewResilientRouter(cfg ResilientRouterConfig) (*ResilientRouter, error) {
	if cfg.Primary == nil {
		return nil, errors.New("adkruntime: primary model is required")
	}
	threshold := cfg.FailureThreshold
	if threshold <= 0 {
		threshold = 2
	}
	cooldown := cfg.Cooldown
	if cooldown <= 0 {
		cooldown = 30 * time.Second
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	fast := cfg.Fast
	if fast == nil {
		fast = cfg.Primary
	}

	r := &ResilientRouter{
		providerKind:   normalizeProviderKind(cfg.Provider),
		primary:        cfg.Primary,
		fast:           fast,
		fallback:       cfg.Fallback,
		primaryBreaker: newModelBreaker(cfg.Primary.Name(), threshold, cooldown, nowFn),
	}
	if fast != cfg.Primary {
		r.fastBreaker = newModelBreaker(fast.Name(), threshold, cooldown, nowFn)
	}
	if cfg.Fallback != nil {
		r.fallbackBreaker = newModelBreaker(cfg.Fallback.Name(), threshold, cooldown, nowFn)
	}
	return r, nil
}

// Name implements model.LLM by returning the currently active model name.
func (r *ResilientRouter) Name() string {
	return r.ActiveModelName()
}

// Capabilities implements model.LLM by delegating to the currently active tier.
func (r *ResilientRouter) Capabilities() model.Capabilities {
	return r.activeModel().Capabilities()
}

// RunHTTPOptions implements model.RunHTTPOptionsFilter by forwarding to the active tier when supported.
func (r *ResilientRouter) RunHTTPOptions(opts *genai.HTTPOptions) *genai.HTTPOptions {
	if f, ok := r.activeModel().(model.RunHTTPOptionsFilter); ok {
		return f.RunHTTPOptions(opts)
	}
	return opts
}

// RunLabels implements model.RunLabelsFilter by forwarding to the active tier when supported.
func (r *ResilientRouter) RunLabels(labels map[string]string) map[string]string {
	if f, ok := r.activeModel().(model.RunLabelsFilter); ok {
		return f.RunLabels(labels)
	}
	return labels
}

func (r *ResilientRouter) activeModel() model.LLM {
	if r.fallback != nil && r.primaryBreaker.isOpen() {
		return r.fallback
	}
	return r.primary
}

// ActiveModelName returns the model name that will be selected for the next primary request.
func (r *ResilientRouter) ActiveModelName() string {
	return r.activeModel().Name()
}

// ProviderKind returns the canonical ADK provider kind configured for this router.
func (r *ResilientRouter) ProviderKind() ProviderKind {
	if r == nil {
		return ProviderOpenAICompletions
	}
	return r.providerKind
}

// PrimaryModel returns the configured primary tier model.
func (r *ResilientRouter) PrimaryModel() model.LLM {
	return r.primary
}

// FastModel returns the configured fast tier model (falling back to Primary if unset).
func (r *ResilientRouter) FastModel() model.LLM {
	return r.fast
}

// FallbackModel returns the configured fallback tier model, or nil if unset.
func (r *ResilientRouter) FallbackModel() model.LLM {
	return r.fallback
}

// IsPrimaryCircuitOpen reports whether the primary tier circuit breaker is currently open.
func (r *ResilientRouter) IsPrimaryCircuitOpen() bool {
	return r != nil && r.primaryBreaker.isOpen()
}

// RecordPrimaryFailure records a transient failure on the primary tier circuit breaker.
func (r *ResilientRouter) RecordPrimaryFailure(err error) {
	if r == nil {
		return
	}
	r.primaryBreaker.recordFailure(err)
}

// RecordPrimarySuccess resets the primary tier circuit breaker after a successful turn.
func (r *ResilientRouter) RecordPrimarySuccess() {
	if r == nil {
		return
	}
	r.primaryBreaker.recordSuccess()
}

// SnapshotStatus returns the current circuit-breaker health status across tiers.
func (r *ResilientRouter) SnapshotStatus() RouterStatus {
	status := RouterStatus{
		ActiveModel: r.ActiveModelName(),
		Primary:     r.primaryBreaker.status(),
	}
	if r.fastBreaker != nil {
		s := r.fastBreaker.status()
		status.Fast = &s
	} else if r.fast != nil {
		s := status.Primary
		s.ModelName = r.fast.Name()
		status.Fast = &s
	}
	if r.fallbackBreaker != nil {
		s := r.fallbackBreaker.status()
		status.Fallback = &s
	}
	return status
}

// GenerateContent implements model.LLM with circuit-breaker routing and immediate failover to Fallback.
func (r *ResilientRouter) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		if r.fallback != nil && r.primaryBreaker.isOpen() {
			r.streamTarget(ctx, r.fallback, r.fallbackBreaker, req, stream, yield)
			return
		}

		emittedAny := false
		var primaryErr error
		primaryReq := cloneRequestForModel(req, r.primary.Name())
		for resp, err := range r.primary.GenerateContent(ctx, primaryReq, stream) {
			if err != nil {
				primaryErr = err
				break
			}
			emittedAny = true
			if !yield(resp, nil) {
				return
			}
		}

		if primaryErr == nil {
			r.primaryBreaker.recordSuccess()
			return
		}

		transient := IsTransientModelError(ctx, primaryErr)
		if transient {
			r.primaryBreaker.recordFailure(primaryErr)
		}

		if !emittedAny && transient && r.fallback != nil {
			r.streamTarget(ctx, r.fallback, r.fallbackBreaker, req, stream, yield)
			return
		}

		yield(nil, primaryErr)
	}
}

func (r *ResilientRouter) streamTarget(
	ctx context.Context,
	target model.LLM,
	breaker *modelBreaker,
	req *model.LLMRequest,
	stream bool,
	yield func(*model.LLMResponse, error) bool,
) {
	targetReq := cloneRequestForModel(req, target.Name())
	for resp, err := range target.GenerateContent(ctx, targetReq, stream) {
		if err != nil {
			if IsTransientModelError(ctx, err) {
				breaker.recordFailure(err)
			}
			yield(nil, err)
			return
		}
		if !yield(resp, nil) {
			return
		}
	}
	breaker.recordSuccess()
}

func cloneRequestForModel(req *model.LLMRequest, modelName string) *model.LLMRequest {
	if req == nil {
		return &model.LLMRequest{Model: modelName}
	}
	copied := *req
	copied.Model = modelName
	return &copied
}

// IsTransientModelError classifies whether an upstream LLM error warrants immediate failover
// and circuit-breaker accounting (HTTP 429, 5xx/529, network timeouts, unexpected EOF).
func IsTransientModelError(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ctx == nil || ctx.Err() == nil
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return true
	}
	if oaiErr, ok := errors.AsType[*openai.Error](err); ok {
		return isTransientHTTPStatus(oaiErr.StatusCode)
	}
	if antErr, ok := errors.AsType[*anthropicmodel.APIError](err); ok {
		return isTransientHTTPStatus(antErr.StatusCode)
	}
	if gErr, ok := errors.AsType[genai.APIError](err); ok {
		return isTransientHTTPStatus(gErr.Code)
	}
	if gErrPtr, ok := errors.AsType[*genai.APIError](err); ok && gErrPtr != nil {
		return isTransientHTTPStatus(gErrPtr.Code)
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"status 429", "429 too many requests",
		"status 500", "status 502", "status 503", "status 504", "status 529",
		"500 internal server error", "502 bad gateway", "503 service unavailable", "504 gateway timeout",
		"service unavailable", "overloaded", "connection reset", "connection refused",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func isTransientHTTPStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= 500 && code <= 599)
}
