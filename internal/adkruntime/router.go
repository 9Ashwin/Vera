package adkruntime

import (
	"context"
	"errors"
	"io"
	"iter"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/anthropicmodel"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"
)

const (
	defaultRouterRetryDelay = 250 * time.Millisecond
	maxRouterRetryDelay     = 2 * time.Second
)

// ErrEmptyModelResponse indicates a model completed normally without substantive content or tool calls.
var ErrEmptyModelResponse = errors.New("adkruntime: model returned empty response")

// ResilientRouterConfig configures a multi-tier ADK model.LLM failover router.
type ResilientRouterConfig struct {
	Provider         ProviderKind
	Primary          model.LLM
	Fast             model.LLM
	Fallback         model.LLM
	FailureThreshold int           // Consecutive transient failures required to open breaker (default 2).
	Cooldown         time.Duration // Duration a tripped breaker stays open before half-open probe (default 30s).
	RetryBaseDelay   time.Duration // Delay before single transient primary retry on 429/timeout (default 250ms).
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

type routeOutcomeKey struct{}

// RouteOutcome records which logical slot and concrete model handled an ADK call through ResilientRouter.
type RouteOutcome struct {
	mu        sync.Mutex
	slot      string
	modelName string
}

// WithRouteOutcome binds out to ctx so callers observe the final slot/model after automatic failover.
func WithRouteOutcome(ctx context.Context, out *RouteOutcome) context.Context {
	if out == nil {
		return ctx
	}
	return context.WithValue(ctx, routeOutcomeKey{}, out)
}

func (o *RouteOutcome) set(slot, modelName string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.slot = slot
	o.modelName = modelName
	o.mu.Unlock()
}

// Snapshot returns the latest recorded slot and model name.
func (o *RouteOutcome) Snapshot() (slot, modelName string) {
	if o == nil {
		return "", ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.slot, o.modelName
}

func routeOutcomeFromContext(ctx context.Context) *RouteOutcome {
	if ctx == nil {
		return nil
	}
	out, _ := ctx.Value(routeOutcomeKey{}).(*RouteOutcome)
	return out
}

func recordRouteFromContext(ctx context.Context, slot, modelName string) {
	if out := routeOutcomeFromContext(ctx); out != nil {
		out.set(slot, modelName)
	}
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

// ResilientRouter implements model.LLM with single transient retry, per-tier circuit breakers,
// and immediate failover from Primary to Fallback before output is streamed.
type ResilientRouter struct {
	providerKind   ProviderKind
	primary        model.LLM
	fast           model.LLM
	fastTracked    model.LLM
	fallback       model.LLM
	retryBaseDelay time.Duration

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
	retryDelay := cfg.RetryBaseDelay
	if retryDelay <= 0 {
		retryDelay = defaultRouterRetryDelay
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	primary := NewStreamHygieneModel(cfg.Primary)
	fast := NewStreamHygieneModel(cfg.Fast)
	if fast == nil {
		fast = primary
	}
	fallback := NewStreamHygieneModel(cfg.Fallback)

	r := &ResilientRouter{
		providerKind:   normalizeProviderKind(cfg.Provider),
		primary:        primary,
		fast:           fast,
		fallback:       fallback,
		retryBaseDelay: retryDelay,
		primaryBreaker: newModelBreaker(primary.Name(), threshold, cooldown, nowFn),
	}
	if fast != primary {
		r.fastBreaker = newModelBreaker(fast.Name(), threshold, cooldown, nowFn)
		r.fastTracked = &trackedTierModel{inner: fast, breaker: r.fastBreaker}
	} else {
		r.fastTracked = fast
	}
	if fallback != nil {
		r.fallbackBreaker = newModelBreaker(fallback.Name(), threshold, cooldown, nowFn)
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

// ActiveSlot returns the logical slot ("primary" or "fallback") that will be selected next.
func (r *ResilientRouter) ActiveSlot() string {
	if r != nil && r.fallback != nil && r.primaryBreaker.isOpen() {
		return "fallback"
	}
	return "primary"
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
	return r.fastTracked
}

// FallbackModel returns the configured fallback tier model, or nil if unset.
func (r *ResilientRouter) FallbackModel() model.LLM {
	return r.fallback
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

// GenerateContent implements model.LLM with transient retry, circuit-breaker routing, and immediate failover to Fallback.
func (r *ResilientRouter) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		if r.fallback != nil {
			pinnedSlot, _ := routeOutcomeFromContext(ctx).Snapshot()
			if r.primaryBreaker.isOpen() || pinnedSlot == "fallback" {
				r.streamTarget(ctx, "fallback", r.fallback, r.fallbackBreaker, req, stream, yield)
				return
			}
		}

		recordRouteFromContext(ctx, "primary", r.primary.Name())
		primaryReq := cloneRequestForModel(req, r.primary.Name())

		var (
			emittedAny bool
			primaryErr error
		)
		for attempt := 0; ; attempt++ {
			emittedAny = false
			primaryErr = nil
			for resp, err := range r.primary.GenerateContent(ctx, primaryReq, stream) {
				if err != nil {
					primaryErr = err
					break
				}
				if !emittedAny && !hasSubstantiveLLMContent(resp) {
					continue
				}
				emittedAny = true
				if !yield(resp, nil) {
					return
				}
			}
			if primaryErr == nil && !emittedAny {
				primaryErr = ErrEmptyModelResponse
			}
			if primaryErr == nil {
				r.primaryBreaker.recordSuccess()
				return
			}
			if attempt < 1 && !emittedAny {
				if delay, retry := classifyPrimaryRetryDelay(ctx, primaryErr, r.retryBaseDelay, r.fallback != nil); retry {
					slog.WarnContext(ctx, "adkruntime: primary model call failed transiently, retrying",
						"attempt", attempt+1, "model", r.primary.Name(), "delay_ms", delay.Milliseconds(), "error", primaryErr)
					if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
						yield(nil, sleepErr)
						return
					}
					continue
				}
			}
			break
		}

		failoverEligible := isEmptyModelResponse(primaryErr) || IsTransientModelError(ctx, primaryErr)
		if failoverEligible {
			r.primaryBreaker.recordFailure(primaryErr)
		}

		if !emittedAny && failoverEligible && r.fallback != nil {
			r.streamTarget(ctx, "fallback", r.fallback, r.fallbackBreaker, req, stream, yield)
			return
		}

		yield(nil, primaryErr)
	}
}

func (r *ResilientRouter) streamTarget(
	ctx context.Context,
	slot string,
	target model.LLM,
	breaker *modelBreaker,
	req *model.LLMRequest,
	stream bool,
	yield func(*model.LLMResponse, error) bool,
) {
	recordRouteFromContext(ctx, slot, target.Name())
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

type trackedTierModel struct {
	inner   model.LLM
	breaker *modelBreaker
}

var (
	_ model.LLM                  = (*trackedTierModel)(nil)
	_ model.RunHTTPOptionsFilter = (*trackedTierModel)(nil)
	_ model.RunLabelsFilter      = (*trackedTierModel)(nil)
)

func (m *trackedTierModel) Name() string {
	return m.inner.Name()
}

func (m *trackedTierModel) Capabilities() model.Capabilities {
	return m.inner.Capabilities()
}

func (m *trackedTierModel) RunHTTPOptions(opts *genai.HTTPOptions) *genai.HTTPOptions {
	if f, ok := m.inner.(model.RunHTTPOptionsFilter); ok {
		return f.RunHTTPOptions(opts)
	}
	return opts
}

func (m *trackedTierModel) RunLabels(labels map[string]string) map[string]string {
	if f, ok := m.inner.(model.RunLabelsFilter); ok {
		return f.RunLabels(labels)
	}
	return labels
}

func (m *trackedTierModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for resp, err := range m.inner.GenerateContent(ctx, req, stream) {
			if err != nil {
				if IsTransientModelError(ctx, err) {
					m.breaker.recordFailure(err)
				}
				yield(nil, err)
				return
			}
			if !yield(resp, nil) {
				return
			}
		}
		m.breaker.recordSuccess()
	}
}

func hasSubstantiveLLMContent(resp *model.LLMResponse) bool {
	if resp == nil || resp.Content == nil {
		return false
	}
	for _, p := range resp.Content.Parts {
		if p == nil {
			continue
		}
		if p.FunctionCall != nil || p.FunctionResponse != nil || p.InlineData != nil || p.FileData != nil {
			return true
		}
		if resp.Partial {
			if p.Text != "" {
				return true
			}
		} else if strings.TrimSpace(p.Text) != "" {
			return true
		}
	}
	return false
}

func classifyPrimaryRetryDelay(ctx context.Context, err error, baseDelay time.Duration, hasFallback bool) (time.Duration, bool) {
	if err == nil || errors.Is(err, ErrEmptyModelResponse) || errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return 0, false
	}
	if statusCode, ok := ExtractHTTPStatusCode(err); ok {
		switch {
		case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusBadRequest:
			return 0, false
		case statusCode == http.StatusTooManyRequests:
			return min(baseDelay, maxRouterRetryDelay), true
		case statusCode >= 500 && statusCode <= 599:
			// When a fallback model is configured, fail over immediately on 5xx instead of waiting on a degraded primary.
			if hasFallback {
				return 0, false
			}
			return min(baseDelay, maxRouterRetryDelay), true
		default:
			return 0, false
		}
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return min(baseDelay, maxRouterRetryDelay), true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests") {
		return min(baseDelay, maxRouterRetryDelay), true
	}
	if !hasFallback && (strings.Contains(msg, "503") || strings.Contains(msg, "502") || strings.Contains(msg, "500") || strings.Contains(msg, "overloaded")) {
		return min(baseDelay, maxRouterRetryDelay), true
	}
	return 0, false
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isEmptyModelResponse(err error) bool {
	return errors.Is(err, ErrEmptyModelResponse) ||
		errors.Is(err, openaimodel.ErrEmptyResponse) ||
		errors.Is(err, openaimodel.ErrNoOutputItems) ||
		errors.Is(err, openaimodel.ErrNoTextOrToolContent)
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
	if code, ok := ExtractHTTPStatusCode(err); ok {
		return isTransientHTTPStatus(code)
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"status 429", "429 too many requests", "rate limit", "too many requests",
		"status 500", "status 502", "status 503", "status 504", "status 529",
		"500 internal server error", "502 bad gateway", "503 service unavailable", "503 unavailable", "504 gateway timeout",
		"service unavailable", "overloaded", "connection reset", "connection refused",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// ExtractHTTPStatusCode extracts an upstream HTTP status code from OpenAI, Anthropic, or Gemini SDK errors.
func ExtractHTTPStatusCode(err error) (int, bool) {
	if oaiErr, ok := errors.AsType[*openai.Error](err); ok && oaiErr != nil && oaiErr.StatusCode > 0 {
		return oaiErr.StatusCode, true
	}
	if antErr, ok := errors.AsType[*anthropicmodel.APIError](err); ok && antErr != nil && antErr.StatusCode > 0 {
		return antErr.StatusCode, true
	}
	if gErr, ok := errors.AsType[genai.APIError](err); ok && gErr.Code > 0 {
		return gErr.Code, true
	}
	if gErrPtr, ok := errors.AsType[*genai.APIError](err); ok && gErrPtr != nil && gErrPtr.Code > 0 {
		return gErrPtr.Code, true
	}
	return 0, false
}

func isTransientHTTPStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= 500 && code <= 599)
}
