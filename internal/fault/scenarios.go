package fault

import (
	"errors"
	"fmt"
	"time"
)

// ErrUnknownScenario is returned for unrecognized fault drill scenario identifiers.
var ErrUnknownScenario = errors.New("fault: unknown drill scenario")

// ErrInvalidScenarioTTL is returned when a drill scenario TTL is outside the allowed range.
var ErrInvalidScenarioTTL = errors.New("fault: invalid scenario ttl")

const (
	// ScenarioDefaultTTL is the default automatic recovery window for a drill scenario.
	ScenarioDefaultTTL = 15 * time.Minute
	// ScenarioMinTTL is the minimum accepted drill scenario TTL.
	ScenarioMinTTL = 30 * time.Second
	// ScenarioMaxTTL is the maximum accepted drill scenario TTL.
	ScenarioMaxTTL = 3600 * time.Second
)

// ScenarioRuleSpec describes one rule override applied by a drill scenario.
type ScenarioRuleSpec struct {
	FaultType string `json:"fault_type"`
	Enabled   bool   `json:"enabled"`
	Target    string `json:"target"`
	DelayMS   int    `json:"delay_ms"`
	TopK      int    `json:"top_k"`
}

// ScenarioCheck is one assertion evaluated against executions recorded since the scenario started.
type ScenarioCheck struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	FaultType     string `json:"fault_type"`
	Passed        bool   `json:"passed"`
	ObservedCount int    `json:"observed_count"`
	MinCount      int    `json:"min_count"`
}

// ScenarioStatus is the drill scenario definition enriched with live state and checks.
type ScenarioStatus struct {
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Category    string             `json:"category,omitempty"`
	RiskLevel   string             `json:"risk_level,omitempty"`
	Stage       string             `json:"stage"`
	Expected    string             `json:"expected"`
	Active      bool               `json:"active"`
	StartedAt   *time.Time         `json:"started_at,omitempty"`
	ExpiresAt   *time.Time         `json:"expires_at,omitempty"`
	ElapsedMS   int64              `json:"elapsed_ms"`
	Conclusion  string             `json:"conclusion"`
	Passed      bool               `json:"passed"`
	Rules       []ScenarioRuleSpec `json:"rules"`
	Checks      []ScenarioCheck    `json:"checks"`
}

type scenarioCheckDef struct {
	ID        string
	FaultType string
	MinCount  int
	Label     string
}

type scenarioDef struct {
	ID          string
	Title       string
	Description string
	Category    string
	RiskLevel   string
	Stage       string
	Expected    string
	Rules       []ScenarioRuleSpec
	Checks      []scenarioCheckDef
}

var scenarioDefs = []scenarioDef{
	{
		ID:          "commerce_timeout_fallback",
		Title:       "电商超时降级",
		Description: "注入下游电商超时故障，验证兜底回复与熔断降级链路。",
		Category:    "commerce",
		RiskLevel:   "medium",
		Stage:       "commerce.call",
		Expected:    "commerce_timeout 至少触发 1 次，对话返回降级兜底。",
		Rules: []ScenarioRuleSpec{
			{FaultType: FaultCommerceTimeout, Enabled: true, Target: "*", DelayMS: 50},
		},
		Checks: []scenarioCheckDef{
			{ID: "timeout_triggered", FaultType: FaultCommerceTimeout, MinCount: 1, Label: "commerce_timeout 至少触发 1 次"},
		},
	},
	{
		ID:          "commerce_uncertain_idempotency",
		Title:       "电商写结果不确定幂等",
		Description: "模拟写入后返回结果不确定，验证幂等账本阻断盲目重试。",
		Category:    "commerce",
		RiskLevel:   "high",
		Stage:       "commerce.write",
		Expected:    "commerce_uncertain 至少触发 1 次，未发生重复写单。",
		Rules: []ScenarioRuleSpec{
			{FaultType: FaultCommerceUncertain, Enabled: true, Target: "*"},
		},
		Checks: []scenarioCheckDef{
			{ID: "uncertain_triggered", FaultType: FaultCommerceUncertain, MinCount: 1, Label: "commerce_uncertain 至少触发 1 次"},
		},
	},
	{
		ID:          "commerce_upstream_5xx",
		Title:       "电商上游 5xx 降级",
		Description: "注入下游 503 服务不可用，验证重试退避与优雅降级。",
		Category:    "commerce",
		RiskLevel:   "medium",
		Stage:       "commerce.call",
		Expected:    "commerce_upstream_5xx 至少触发 1 次，请求优雅降级。",
		Rules: []ScenarioRuleSpec{
			{FaultType: FaultCommerceUpstream5xx, Enabled: true, Target: "*"},
		},
		Checks: []scenarioCheckDef{
			{ID: "upstream_5xx_triggered", FaultType: FaultCommerceUpstream5xx, MinCount: 1, Label: "commerce_upstream_5xx 至少触发 1 次"},
		},
	},
	{
		ID:          "rag_context_truncation",
		Title:       "RAG 上下文截断拒答",
		Description: "将检索策略片段截断为 top_k=1，验证反幻觉拒答与引用一致性。",
		Category:    "rag",
		RiskLevel:   "medium",
		Stage:       "retrieval.context",
		Expected:    "rag_context_truncation 至少触发 1 次，回答不编造缺失政策。",
		Rules: []ScenarioRuleSpec{
			{FaultType: FaultRAGContextTruncation, Enabled: true, Target: "*", TopK: 1},
		},
		Checks: []scenarioCheckDef{
			{ID: "rag_truncation_triggered", FaultType: FaultRAGContextTruncation, MinCount: 1, Label: "rag_context_truncation 至少触发 1 次"},
		},
	},
}

func findScenario(id string) (scenarioDef, bool) {
	for _, def := range scenarioDefs {
		if def.ID == id {
			return def, true
		}
	}
	return scenarioDef{}, false
}

func scenarioContainsRule(id, faultType string) bool {
	def, ok := findScenario(id)
	if !ok {
		return false
	}
	for _, rule := range def.Rules {
		if rule.FaultType == faultType {
			return true
		}
	}
	return false
}

// ListScenarios returns all preset drill scenarios with their live state and check progress.
func (r *Registry) ListScenarios() []ScenarioStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	out := make([]ScenarioStatus, 0, len(scenarioDefs))
	for _, def := range scenarioDefs {
		out = append(out, r.scenarioStatusLocked(def))
	}
	return out
}

// ApplyScenario activates a preset drill scenario with the default TTL, disabling every other rule first.
func (r *Registry) ApplyScenario(id string) (ScenarioStatus, error) {
	return r.ApplyScenarioWithTTL(id, ScenarioDefaultTTL)
}

// ApplyScenarioWithTTL activates a preset drill scenario for at most ttl, disabling every other rule first.
func (r *Registry) ApplyScenarioWithTTL(id string, ttl time.Duration) (ScenarioStatus, error) {
	if !r.envAllowed {
		return ScenarioStatus{}, fmt.Errorf("%w: %q", ErrEnvironmentForbidden, r.env)
	}
	def, ok := findScenario(id)
	if !ok {
		return ScenarioStatus{}, fmt.Errorf("%w: %q", ErrUnknownScenario, id)
	}
	if ttl < ScenarioMinTTL || ttl > ScenarioMaxTTL {
		return ScenarioStatus{}, fmt.Errorf("%w: %s", ErrInvalidScenarioTTL, ttl)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.expireScenarioLocked()
	now := r.nowTime()
	if r.activeScenario != "" {
		r.finishScenarioLocked(r.activeScenario, scenarioFinishReplaced, now)
	}

	for faultType, rule := range r.rules {
		rule.Enabled = false
		r.rules[faultType] = rule
	}
	for _, spec := range def.Rules {
		rule, ok := r.rules[spec.FaultType]
		if !ok {
			base, hasDefault := r.defaults[spec.FaultType]
			if !hasDefault {
				continue
			}
			rule = base
		}
		rule.Enabled = spec.Enabled
		if spec.Target != "" {
			rule.Target = spec.Target
		}
		rule.Delay = time.Duration(max(0, spec.DelayMS)) * time.Millisecond
		if spec.TopK > 0 {
			rule.TopK = spec.TopK
		}
		r.rules[spec.FaultType] = rule
	}
	r.activeScenario = def.ID
	r.scenarioStartedAt = now
	r.scenarioExpiresAt = now.Add(ttl)
	return r.scenarioStatusLocked(def), nil
}

// ResetScenario disables the scenario's rules and clears the active scenario marker.
func (r *Registry) ResetScenario(id string) (ScenarioStatus, error) {
	def, ok := findScenario(id)
	if !ok {
		return ScenarioStatus{}, fmt.Errorf("%w: %q", ErrUnknownScenario, id)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.expireScenarioLocked()
	for _, spec := range def.Rules {
		base, hasDefault := r.defaults[spec.FaultType]
		if !hasDefault {
			continue
		}
		base.Enabled = false
		r.rules[spec.FaultType] = base
	}
	if r.activeScenario == def.ID {
		r.finishScenarioLocked(def.ID, scenarioFinishReset, r.nowTime())
	}
	return r.scenarioStatusLocked(def), nil
}

func (r *Registry) scenarioStatusLocked(def scenarioDef) ScenarioStatus {
	active := r.activeScenario == def.ID && !r.scenarioStartedAt.IsZero()
	status := ScenarioStatus{
		ID:          def.ID,
		Title:       def.Title,
		Description: def.Description,
		Category:    def.Category,
		RiskLevel:   def.RiskLevel,
		Stage:       def.Stage,
		Expected:    def.Expected,
		Active:      active,
		Conclusion:  scenarioConclusionIdle,
		Rules:       append([]ScenarioRuleSpec(nil), def.Rules...),
		Checks:      make([]ScenarioCheck, 0, len(def.Checks)),
	}
	if active {
		started := r.scenarioStartedAt
		status.StartedAt = &started
		if !r.scenarioExpiresAt.IsZero() {
			expires := r.scenarioExpiresAt
			status.ExpiresAt = &expires
		}
		status.ElapsedMS = max(0, r.nowTime().Sub(r.scenarioStartedAt).Milliseconds())
	}
	allPassed := active && len(def.Checks) > 0
	for _, check := range def.Checks {
		observed := 0
		if active {
			for _, ex := range r.executions {
				if ex.FaultType == check.FaultType && !ex.CreatedAt.Before(r.scenarioStartedAt) {
					observed++
				}
			}
		}
		passed := active && observed >= check.MinCount
		if !passed {
			allPassed = false
		}
		status.Checks = append(status.Checks, ScenarioCheck{
			ID:            check.ID,
			Label:         check.Label,
			FaultType:     check.FaultType,
			Passed:        passed,
			ObservedCount: observed,
			MinCount:      check.MinCount,
		})
	}
	switch {
	case active && allPassed:
		status.Conclusion = scenarioConclusionPassed
		status.Passed = true
	case active:
		status.Conclusion = scenarioConclusionRunning
	case r.lastScenarioReport != nil && r.lastScenarioReport.ScenarioID == def.ID:
		status.Conclusion = r.lastScenarioReport.Conclusion
		status.ElapsedMS = r.lastScenarioReport.ElapsedMS
	default:
		status.Conclusion = scenarioConclusionIdle
	}
	return status
}
