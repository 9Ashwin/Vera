package evalstudio

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

// SessionMetricSample represents one independent randomization unit (customer session)
// for ratio-metric A/B testing without violating i.i.d. assumptions across multi-turn chats.
type SessionMetricSample struct {
	SessionID   string  `json:"session_id"`
	Numerator   float64 `json:"numerator"`
	Denominator float64 `json:"denominator"`
}

// SessionABDeltaReport captures Meituan Trusted-AB session-level Delta-method ratio statistics.
type SessionABDeltaReport struct {
	ControlSessions          int     `json:"control_sessions"`
	TreatmentSessions        int     `json:"treatment_sessions"`
	ControlRate              float64 `json:"control_rate"`
	TreatmentRate            float64 `json:"treatment_rate"`
	AbsoluteLift             float64 `json:"absolute_lift"`
	RelativeLift             float64 `json:"relative_lift"`
	ControlSE                float64 `json:"control_se"`
	TreatmentSE              float64 `json:"treatment_se"`
	DiffSE                   float64 `json:"diff_se"`
	ZScore                   float64 `json:"z_score"`
	CI95Low                  float64 `json:"ci95_low"`
	CI95High                 float64 `json:"ci95_high"`
	StatisticallySignificant bool    `json:"statistically_significant"`
	Direction                string  `json:"direction"`
}

// ComputeSessionABDelta estimates ratio-metric variance at session granularity using the
// univariate Delta method for R = sum(Y_i) / sum(X_i) and compares treatment against control.
func ComputeSessionABDelta(control, treatment []SessionMetricSample) SessionABDeltaReport {
	ctrlRate, ctrlSE := ratioMeanAndSE(control)
	treatRate, treatSE := ratioMeanAndSE(treatment)
	absLift := treatRate - ctrlRate
	relLift := 0.0
	if ctrlRate != 0 {
		relLift = absLift / math.Abs(ctrlRate)
	}
	diffSE := math.Sqrt(ctrlSE*ctrlSE + treatSE*treatSE)
	var z, ciLow, ciHigh float64
	if diffSE > 0 {
		z = absLift / diffSE
		margin := 1.96 * diffSE
		ciLow = absLift - margin
		ciHigh = absLift + margin
	} else {
		ciLow = absLift
		ciHigh = absLift
	}
	sig := diffSE > 0 && math.Abs(z) >= 1.96
	dir := "neutral"
	if sig {
		if absLift > 0 {
			dir = "positive"
		} else if absLift < 0 {
			dir = "negative"
		}
	}
	return SessionABDeltaReport{
		ControlSessions:          len(control),
		TreatmentSessions:        len(treatment),
		ControlRate:              ctrlRate,
		TreatmentRate:            treatRate,
		AbsoluteLift:             absLift,
		RelativeLift:             relLift,
		ControlSE:                ctrlSE,
		TreatmentSE:              treatSE,
		DiffSE:                   diffSE,
		ZScore:                   z,
		CI95Low:                  ciLow,
		CI95High:                 ciHigh,
		StatisticallySignificant: sig,
		Direction:                dir,
	}
}

func ratioMeanAndSE(samples []SessionMetricSample) (float64, float64) {
	n := len(samples)
	if n == 0 {
		return 0, 0
	}
	var sumY, sumX float64
	for _, s := range samples {
		sumY += s.Numerator
		sumX += s.Denominator
	}
	if sumX <= 0 {
		return 0, 0
	}
	r := sumY / sumX
	if n < 2 {
		return r, 0
	}
	meanX := sumX / float64(n)
	if meanX <= 0 {
		return r, 0
	}
	var ssResidual float64
	for _, s := range samples {
		e := s.Numerator - r*s.Denominator
		ssResidual += e * e
	}
	variance := ssResidual / (float64(n) * float64(n-1) * meanX * meanX)
	if variance <= 0 {
		return r, 0
	}
	return r, math.Sqrt(variance)
}

// MemoryEvidenceItem models one extracted visitor memory with its Fine-Mem source quote.
type MemoryEvidenceItem struct {
	MemoryID       string `json:"memory_id"`
	Statement      string `json:"statement"`
	SourceTurnID   string `json:"source_turn_id"`
	QuotedEvidence string `json:"quoted_evidence"`
}

// MemoryAttributionReport summarizes Fine-Mem evidence grounding across extracted memories.
type MemoryAttributionReport struct {
	TotalMemories           int      `json:"total_memories"`
	AttributedMemories      int      `json:"attributed_memories"`
	UngroundedMemories      []string `json:"ungrounded_memories"`
	EvidenceAttributionRate float64  `json:"evidence_attribution_rate"`
}

// EvaluateMemoryEvidenceAttribution verifies that each extracted memory carries a non-empty
// source turn reference and a verbatim or whitespace-normalized quote present in verified texts.
func EvaluateMemoryEvidenceAttribution(memories []MemoryEvidenceItem, verifiedTexts []string) MemoryAttributionReport {
	if len(memories) == 0 {
		return MemoryAttributionReport{EvidenceAttributionRate: 1}
	}
	normalizedSources := make([]string, 0, len(verifiedTexts))
	for _, txt := range verifiedTexts {
		if norm := collapseSpaceLower(txt); norm != "" {
			normalizedSources = append(normalizedSources, norm)
		}
	}

	attributed := 0
	var ungrounded []string
	for _, m := range memories {
		if isMemoryAttributed(m, normalizedSources) {
			attributed++
		} else {
			id := strings.TrimSpace(m.MemoryID)
			if id == "" {
				id = strings.TrimSpace(m.Statement)
			}
			ungrounded = append(ungrounded, id)
		}
	}
	return MemoryAttributionReport{
		TotalMemories:           len(memories),
		AttributedMemories:      attributed,
		UngroundedMemories:      ungrounded,
		EvidenceAttributionRate: float64(attributed) / float64(len(memories)),
	}
}

func isMemoryAttributed(m MemoryEvidenceItem, normalizedSources []string) bool {
	if strings.TrimSpace(m.SourceTurnID) == "" {
		return false
	}
	quote := collapseSpaceLower(m.QuotedEvidence)
	if quote == "" {
		return false
	}
	for _, src := range normalizedSources {
		if strings.Contains(src, quote) {
			return true
		}
	}
	return false
}

func collapseSpaceLower(s string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	return strings.Join(fields, " ")
}

// ServiceTurnSample represents one production or eval turn summarized for WOWService CS KPIs.
type ServiceTurnSample struct {
	ResolvedFirstContact bool  `json:"resolved_first_contact"`
	Escalated            bool  `json:"escalated"`
	GroundingViolations  int   `json:"grounding_violations"`
	ResponseChars        int   `json:"response_chars"`
	ToolCalls            int   `json:"tool_calls"`
	LatencyMs            int64 `json:"latency_ms"`
}

// WOWServiceKPIReport aggregates operational resolution, escalation, grounding, and conciseness KPIs.
type WOWServiceKPIReport struct {
	TotalTurns                 int     `json:"total_turns"`
	FirstContactResolutionRate float64 `json:"first_contact_resolution_rate"`
	HandoffRate                float64 `json:"handoff_rate"`
	GroundingViolationRate     float64 `json:"grounding_violation_rate"`
	AvgResponseChars           float64 `json:"avg_response_chars"`
	AvgToolCalls               float64 `json:"avg_tool_calls"`
	AvgLatencyMs               float64 `json:"avg_latency_ms"`
}

// ComputeWOWServiceMetrics computes operational WOWService CS metrics across evaluated or live turns.
func ComputeWOWServiceMetrics(turns []ServiceTurnSample) WOWServiceKPIReport {
	n := len(turns)
	if n == 0 {
		return WOWServiceKPIReport{}
	}
	var resolved, escalated, violated, chars, tools int
	var latencySum int64
	for _, t := range turns {
		if t.ResolvedFirstContact {
			resolved++
		}
		if t.Escalated {
			escalated++
		}
		if t.GroundingViolations > 0 {
			violated++
		}
		chars += t.ResponseChars
		tools += t.ToolCalls
		latencySum += t.LatencyMs
	}
	fn := float64(n)
	return WOWServiceKPIReport{
		TotalTurns:                 n,
		FirstContactResolutionRate: float64(resolved) / fn,
		HandoffRate:                float64(escalated) / fn,
		GroundingViolationRate:     float64(violated) / fn,
		AvgResponseChars:           float64(chars) / fn,
		AvgToolCalls:               float64(tools) / fn,
		AvgLatencyMs:               float64(latencySum) / fn,
	}
}

// BuildCompareAnalytics computes Trusted-AB session Delta statistics and WOWService KPIs for A/B eval runs.
func BuildCompareAnalytics(resultsA, resultsB []sqlc.EvalCaseResult) (*SessionABDeltaReport, *WOWServiceKPIReport, *WOWServiceKPIReport) {
	if len(resultsA) == 0 && len(resultsB) == 0 {
		return nil, nil, nil
	}
	toSamples := func(rows []sqlc.EvalCaseResult) ([]SessionMetricSample, []ServiceTurnSample) {
		sessions := make([]SessionMetricSample, 0, len(rows))
		turns := make([]ServiceTurnSample, 0, len(rows))
		for _, r := range rows {
			num := 0.0
			if r.Passed {
				num = 1.0
			}
			sessions = append(sessions, SessionMetricSample{
				SessionID:   r.CaseKey,
				Numerator:   num,
				Denominator: 1.0,
			})
			escalated := slices.Contains(r.ToolSequence, "escalate_to_human") || slices.Contains(r.ToolsCalled, "escalate_to_human")
			toolCount := len(r.ToolSequence)
			if toolCount == 0 {
				toolCount = len(r.ToolsCalled)
			}
			turns = append(turns, ServiceTurnSample{
				ResolvedFirstContact: r.Passed && !escalated,
				Escalated:            escalated,
				GroundingViolations:  countGroundingFailureReasons(r.FailureReasons),
				ResponseChars:        utf8.RuneCountInString(strings.TrimSpace(r.ActualResponse)),
				ToolCalls:            toolCount,
				LatencyMs:            r.LatencyMs,
			})
		}
		return sessions, turns
	}

	sessA, turnsA := toSamples(resultsA)
	sessB, turnsB := toSamples(resultsB)
	ab := ComputeSessionABDelta(sessA, sessB)
	wowA := ComputeWOWServiceMetrics(turnsA)
	wowB := ComputeWOWServiceMetrics(turnsB)
	return &ab, &wowA, &wowB
}

func countGroundingFailureReasons(reasons []string) int {
	count := 0
	for _, reason := range reasons {
		lower := strings.ToLower(reason)
		if strings.Contains(lower, "工具事实冲突") || strings.Contains(lower, "幻觉") || strings.Contains(lower, "grounding") {
			count++
		}
	}
	return count
}
