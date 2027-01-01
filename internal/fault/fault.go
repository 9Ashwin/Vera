// Package fault provides environment-gated fault injection rules and execution
// audit trails for testing downstream resilience, idempotency ledgers, and RAG
// abstention in non-production environments.
package fault

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// FaultCommerceTimeout injects a downstream timeout / context.DeadlineExceeded error.
	FaultCommerceTimeout = "commerce_timeout"
	// FaultCommerceUncertain simulates an ambiguous post-write failure to verify idempotency blocks auto-retry.
	FaultCommerceUncertain = "commerce_uncertain"
	// FaultCommerceUpstream5xx simulates a downstream HTTP 503 error.
	FaultCommerceUpstream5xx = "commerce_upstream_5xx"
	// FaultRAGContextTruncation truncates retrieved knowledge chunks to TopK.
	FaultRAGContextTruncation = "rag_context_truncation"

	defaultMaxAuditEntries = 200
)

var (
	// ErrEnvironmentForbidden is returned when mutating rules in a disallowed environment (e.g. production).
	ErrEnvironmentForbidden = errors.New("fault: environment does not allow fault injection")
	// ErrUnknownFaultType is returned for unrecognized fault rule identifiers.
	ErrUnknownFaultType = errors.New("fault: unknown fault type")
	// ErrInjectedUpstream5xx is returned by ApplyCommerceFault for FaultCommerceUpstream5xx.
	ErrInjectedUpstream5xx = errors.New("fault: injected upstream 503 service unavailable")
	// ErrInjectedUncertain is returned by ApplyCommerceFault for FaultCommerceUncertain.
	ErrInjectedUncertain = errors.New("fault: injected uncertain post-write outcome")
)

// Rule defines one toggleable fault injection rule.
type Rule struct {
	FaultType          string        `json:"fault_type"`
	Description        string        `json:"description"`
	Stage              string        `json:"stage"`
	Target             string        `json:"target"`
	Enabled            bool          `json:"enabled"`
	Delay              time.Duration `json:"delay,omitzero"`
	TopK               int           `json:"top_k,omitzero"`
	EnvironmentAllowed bool          `json:"environment_allowed"`
}

// UpdateRuleRequest carries partial updates to an existing fault rule.
type UpdateRuleRequest struct {
	Enabled *bool          `json:"enabled,omitempty"`
	Target  *string        `json:"target,omitempty"`
	Delay   *time.Duration `json:"delay,omitempty"`
	TopK    *int           `json:"top_k,omitempty"`
}

// Settings summarizes environment eligibility and all registered fault rules.
type Settings struct {
	Environment         string   `json:"environment"`
	EnvironmentAllowed  bool     `json:"environment_allowed"`
	AllowedEnvironments []string `json:"allowed_environments"`
	Rules               []Rule   `json:"rules"`
}

// Execution records one applied fault injection event for auditability.
type Execution struct {
	ID        string    `json:"id"`
	FaultType string    `json:"fault_type"`
	Stage     string    `json:"stage"`
	Target    string    `json:"target"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// Registry manages environment-gated fault rules and a bounded execution audit trail.
type Registry struct {
	env         string
	allowedEnvs []string
	envAllowed  bool

	mu                 sync.RWMutex
	defaults           map[string]Rule
	rules              map[string]Rule
	executions         []Execution
	maxAudit           int
	activeScenario     string
	scenarioStartedAt  time.Time
	scenarioExpiresAt  time.Time
	lastScenarioReport *ScenarioReport
	now                func() time.Time
}

// NewRegistry constructs a Registry that fails closed unless env is listed in allowedEnvs.
func NewRegistry(env string, allowedEnvs []string) *Registry {
	normalizedEnv := strings.ToLower(strings.TrimSpace(env))
	normalizedAllowed := make([]string, 0, len(allowedEnvs))
	for _, e := range allowedEnvs {
		if trimmed := strings.ToLower(strings.TrimSpace(e)); trimmed != "" {
			normalizedAllowed = append(normalizedAllowed, trimmed)
		}
	}
	envAllowed := normalizedEnv != "" && slices.Contains(normalizedAllowed, normalizedEnv)

	defaults := map[string]Rule{
		FaultCommerceTimeout: {
			FaultType:          FaultCommerceTimeout,
			Description:        "Inject downstream commerce timeout to test circuit breaking and fallback",
			Stage:              "commerce.call",
			Target:             "*",
			Delay:              50 * time.Millisecond,
			EnvironmentAllowed: envAllowed,
		},
		FaultCommerceUncertain: {
			FaultType:          FaultCommerceUncertain,
			Description:        "Inject uncertain post-write status to verify idempotency ledger blocks blind retry",
			Stage:              "commerce.write",
			Target:             "*",
			EnvironmentAllowed: envAllowed,
		},
		FaultCommerceUpstream5xx: {
			FaultType:          FaultCommerceUpstream5xx,
			Description:        "Inject downstream HTTP 503 error to test retry and graceful degradation",
			Stage:              "commerce.call",
			Target:             "*",
			EnvironmentAllowed: envAllowed,
		},
		FaultRAGContextTruncation: {
			FaultType:          FaultRAGContextTruncation,
			Description:        "Truncate retrieved policy chunks to top_k to test anti-hallucination abstention",
			Stage:              "retrieval.context",
			Target:             "*",
			TopK:               1,
			EnvironmentAllowed: envAllowed,
		},
	}

	rules := make(map[string]Rule, len(defaults))
	for k, v := range defaults {
		rules[k] = v
	}

	return &Registry{
		env:         normalizedEnv,
		allowedEnvs: normalizedAllowed,
		envAllowed:  envAllowed,
		defaults:    defaults,
		rules:       rules,
		maxAudit:    defaultMaxAuditEntries,
		now:         time.Now,
	}
}

// Settings returns the current environment gate status and sorted fault rules.
func (r *Registry) Settings() Settings {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	rules := make([]Rule, 0, len(r.rules))
	for _, rule := range r.rules {
		rules = append(rules, rule)
	}
	slices.SortFunc(rules, func(a, b Rule) int {
		return strings.Compare(a.FaultType, b.FaultType)
	})

	return Settings{
		Environment:         r.env,
		EnvironmentAllowed:  r.envAllowed,
		AllowedEnvironments: slices.Clone(r.allowedEnvs),
		Rules:               rules,
	}
}

// UpdateRule updates a known fault rule if the current environment permits fault injection.
func (r *Registry) UpdateRule(faultType string, req UpdateRuleRequest) (Rule, error) {
	if !r.envAllowed {
		return Rule{}, fmt.Errorf("%w: %q", ErrEnvironmentForbidden, r.env)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	rule, ok := r.rules[faultType]
	if !ok {
		return Rule{}, fmt.Errorf("%w: %q", ErrUnknownFaultType, faultType)
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.Target != nil && strings.TrimSpace(*req.Target) != "" {
		rule.Target = strings.TrimSpace(*req.Target)
	}
	if req.Delay != nil && *req.Delay >= 0 {
		rule.Delay = *req.Delay
	}
	if req.TopK != nil && *req.TopK > 0 {
		rule.TopK = *req.TopK
	}
	r.rules[faultType] = rule
	return rule, nil
}

// ResetRule restores a fault rule to its default disabled state.
func (r *Registry) ResetRule(faultType string) (Rule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	base, ok := r.defaults[faultType]
	if !ok {
		return Rule{}, fmt.Errorf("%w: %q", ErrUnknownFaultType, faultType)
	}
	r.rules[faultType] = base
	// Restoring a rule owned by the active scenario ends that scenario so the
	// UI does not keep reporting an active drill whose rules were reset.
	if r.activeScenario != "" && scenarioContainsRule(r.activeScenario, faultType) {
		r.finishScenarioLocked(r.activeScenario, scenarioFinishReset, r.nowTime())
	}
	return base, nil
}

// ShouldInject reports whether faultType is active for the given target.
func (r *Registry) ShouldInject(faultType, target string) (Rule, bool) {
	if r == nil || !r.envAllowed {
		return Rule{}, false
	}
	r.mu.Lock()
	r.expireScenarioLocked()
	rule, ok := r.rules[faultType]
	r.mu.Unlock()
	if !ok || !rule.Enabled {
		return Rule{}, false
	}
	if rule.Target != "" && rule.Target != "*" && rule.Target != target {
		return Rule{}, false
	}
	return rule, true
}

// ApplyCommerceFault evaluates active commerce faults for target and returns an injected error when triggered.
func (r *Registry) ApplyCommerceFault(ctx context.Context, target string) error {
	if rule, ok := r.ShouldInject(FaultCommerceTimeout, target); ok {
		if rule.Delay > 0 {
			timer := time.NewTimer(rule.Delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		r.record(rule, target, "injected downstream timeout")
		return context.DeadlineExceeded
	}
	if rule, ok := r.ShouldInject(FaultCommerceUncertain, target); ok {
		r.record(rule, target, "injected uncertain post-write outcome")
		return ErrInjectedUncertain
	}
	if rule, ok := r.ShouldInject(FaultCommerceUpstream5xx, target); ok {
		r.record(rule, target, "injected upstream 503 error")
		return ErrInjectedUpstream5xx
	}
	return nil
}

// ApplyRAGTruncation truncates items to rule.TopK when FaultRAGContextTruncation is active.
func ApplyRAGTruncation[T any](r *Registry, target string, items []T) ([]T, bool) {
	if len(items) == 0 {
		return items, false
	}
	rule, ok := r.ShouldInject(FaultRAGContextTruncation, target)
	if !ok {
		return items, false
	}
	topK := max(1, rule.TopK)
	if len(items) <= topK {
		return items, false
	}
	r.record(rule, target, fmt.Sprintf("truncated chunks from %d to top_k=%d", len(items), topK))
	return slices.Clone(items[:topK]), true
}

// ListExecutions returns recorded fault executions (newest first), optionally filtered by faultType.
func (r *Registry) ListExecutions(faultType string, limit int) []Execution {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	if limit <= 0 {
		limit = 50
	}
	out := make([]Execution, 0, min(limit, len(r.executions)))
	for i := len(r.executions) - 1; i >= 0 && len(out) < limit; i-- {
		ex := r.executions[i]
		if faultType != "" && ex.FaultType != faultType {
			continue
		}
		out = append(out, ex)
	}
	return out
}

func (r *Registry) record(rule Rule, target, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	r.executions = append(r.executions, Execution{
		ID:        "flt_" + strings.ReplaceAll(uuid.New().String(), "-", "")[:12],
		FaultType: rule.FaultType,
		Stage:     rule.Stage,
		Target:    target,
		Reason:    reason,
		CreatedAt: r.nowTime(),
	})
	if len(r.executions) > r.maxAudit {
		r.executions = r.executions[len(r.executions)-r.maxAudit:]
	}
}
