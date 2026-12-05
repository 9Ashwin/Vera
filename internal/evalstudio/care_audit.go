package evalstudio

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

const (
	maxDuplicateHandoffScenarios = 2
	maxDuplicatePolicyScenarios  = 5
)

var (
	blindKVTagPattern    = regexp.MustCompile(`(?i)\b(model_name|model_slot|channel|qa_status|review_status)\s*[:=]\s*[^\s,;\]\)]+`)
	blindModelIDPattern  = regexp.MustCompile(`(?i)\b(deepseek-[a-z0-9._-]+|gpt-[a-z0-9._-]+|claude-[a-z0-9._-]+|gemini-[a-z0-9._-]+|qwen-[a-z0-9._-]+)\b`)
	blindStatusBracketRe = regexp.MustCompile(`(?i)\[(flagged|auto|rejected|promoted|ab_group_[a-z0-9_]+)\]`)
)

// StripBlindAuditLabels removes model names, routing slots, channel provenance, and prior QA verdict
// tags so online audit Judges and Reflectors evaluate strictly on conversation content, tool outputs, and policy.
func StripBlindAuditLabels(text string) string {
	s := blindKVTagPattern.ReplaceAllString(text, "$1=[redacted]")
	s = blindModelIDPattern.ReplaceAllString(s, "[model]")
	s = blindStatusBracketRe.ReplaceAllString(s, "[status]")
	return strings.TrimSpace(s)
}

// DeduplicateMicroScenarios caps repeated single-cause escalation (<=2) and tone/policy (<=5) failures
// while keeping all distinct compound failure signatures intact before RSI reflection.
func DeduplicateMicroScenarios(failed []sqlc.EvalCaseResult) []sqlc.EvalCaseResult {
	counts := make(map[string]int, len(failed))
	out := make([]sqlc.EvalCaseResult, 0, len(failed))
	for _, r := range failed {
		sig := failureMicroSignature(r)
		capLimit := maxDuplicatePolicyScenarios
		if strings.Contains(sig, "escalat") || strings.Contains(sig, "handoff") {
			capLimit = maxDuplicateHandoffScenarios
		}
		if len(r.FailureReasons) > 1 {
			capLimit = len(failed)
		}
		if counts[sig] >= capLimit {
			continue
		}
		counts[sig]++
		out = append(out, r)
	}
	return out
}

func failureMicroSignature(r sqlc.EvalCaseResult) string {
	if len(r.FailureReasons) == 0 {
		return r.Category + "|rubric"
	}
	parts := make([]string, len(r.FailureReasons))
	for i, reason := range r.FailureReasons {
		parts[i] = strings.ToLower(strings.TrimSpace(reason))
	}
	return r.Category + "|" + strings.Join(parts, ";")
}

// TrajectoryTurn represents a single turn in a multi-turn trajectory used for causal first-error truncation.
type TrajectoryTurn struct {
	TurnIndex  int    `json:"turn_index"`
	User       string `json:"user"`
	Assistant  string `json:"assistant"`
	ToolResult string `json:"tool_result,omitempty"`
	Failed     bool   `json:"failed"`
	FailReason string `json:"fail_reason,omitempty"`
}

// TruncateAtFirstError slices turns at the earliest failing turn (inclusive) to prevent hindsight leakage
// from subsequent turns during counterfactual reflection; returns -1 if all turns succeeded.
func TruncateAtFirstError(turns []TrajectoryTurn) ([]TrajectoryTurn, int) {
	for i, tr := range turns {
		if tr.Failed {
			out := make([]TrajectoryTurn, i+1)
			copy(out, turns[:i+1])
			return out, i
		}
	}
	out := make([]TrajectoryTurn, len(turns))
	copy(out, turns)
	return out, -1
}

// QAAuditCandidate summarizes a production conversation eligible for CARE 3-bucket blind audit sampling.
type QAAuditCandidate struct {
	ConversationID string   `json:"conversation_id"`
	OverallScore   int      `json:"overall_score"`
	RiskFlags      []string `json:"risk_flags"`
	Category       string   `json:"category,omitempty"`
}

// SelectThreeBucketAuditCandidates allocates audit budget across 3 CARE buckets:
//  1. High suspicion (low score <75 or flagged risks)
//  2. Borderline threshold cases (75..88)
//  3. Unbiased random sample from passing/rare traffic (>88)
func SelectThreeBucketAuditCandidates(candidates []QAAuditCandidate, limit int, seed int64) []QAAuditCandidate {
	if limit <= 0 || len(candidates) == 0 {
		return nil
	}
	var highSuspicion, borderline, passing []QAAuditCandidate
	for _, c := range candidates {
		switch {
		case c.OverallScore < 75 || len(c.RiskFlags) > 0:
			highSuspicion = append(highSuspicion, c)
		case c.OverallScore <= 88:
			borderline = append(borderline, c)
		default:
			passing = append(passing, c)
		}
	}

	rng := rand.New(rand.NewSource(seed))
	shuffle := func(s []QAAuditCandidate) {
		rng.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
	}
	// Deterministic highest-suspicion sort (lowest score first) for bucket 1; randomized for buckets 2 & 3.
	for i := 0; i < len(highSuspicion); i++ {
		for j := i + 1; j < len(highSuspicion); j++ {
			if highSuspicion[j].OverallScore < highSuspicion[i].OverallScore {
				highSuspicion[i], highSuspicion[j] = highSuspicion[j], highSuspicion[i]
			}
		}
	}
	shuffle(borderline)
	shuffle(passing)

	perBucket := max(limit/3, 1)
	selected := make([]QAAuditCandidate, 0, min(limit, len(candidates)))
	seen := make(map[string]bool, limit)
	take := func(pool []QAAuditCandidate, n int) {
		for _, item := range pool {
			if len(selected) >= limit || n <= 0 {
				return
			}
			if seen[item.ConversationID] {
				continue
			}
			seen[item.ConversationID] = true
			selected = append(selected, item)
			n--
		}
	}

	take(highSuspicion, perBucket)
	take(borderline, perBucket)
	take(passing, limit-len(selected))
	for _, pool := range [][]QAAuditCandidate{highSuspicion, borderline, passing} {
		take(pool, limit-len(selected))
	}
	return selected
}

// FormatCAREReflectorPrompt formats deduplicated, blind-sanitized failing Dev cases for RSI causal diagnosis.
func FormatCAREReflectorPrompt(failedDev []sqlc.EvalCaseResult, skills []sqlc.WorkspaceSkill) string {
	deduped := DeduplicateMicroScenarios(failedDev)
	var b strings.Builder
	b.WriteString("Analyze these FAILED dev/regression customer-support evaluation cases and classify root causes into 5 buckets:\n")
	b.WriteString("1. knowledge_gap\n2. skill_sop_flaw\n3. prompt_ambiguity\n4. deterministic_logic_leak\n5. evaluator_or_env_fault\n\n")
	if len(skills) > 0 {
		b.WriteString("Available workspace_skills slugs:\n")
		for _, sk := range skills {
			fmt.Fprintf(&b, "- %s: %s\n", sk.Slug, sk.Description)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Failed Dev Cases (deduplicated from %d -> %d; audit tags redacted):\n", len(failedDev), len(deduped))
	limit := min(len(deduped), 12)
	for i := 0; i < limit; i++ {
		r := deduped[i]
		fmt.Fprintf(&b, "- [%s | %s] input=%q tools=%v reasons=%v judge=%q\n",
			r.CaseKey,
			r.Category,
			StripBlindAuditLabels(truncateRunes(r.InputMessage, 180)),
			r.ToolSequence,
			r.FailureReasons,
			StripBlindAuditLabels(truncateRunes(r.JudgeReason, 160)),
		)
	}
	return b.String()
}
