package evalstudio

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

// BuildReflectorPrompt formats ONLY failed Dev (golden/regression) results for reflection,
// enforcing strict isolation so unseen Holdout cases never leak into Reflector reasoning.
func BuildReflectorPrompt(failedDev []sqlc.EvalCaseResult, skills []sqlc.WorkspaceSkill) string {
	return FormatCAREReflectorPrompt(failedDev, skills)
}

const reflectorSystemPrompt = `You are a Principal AI Evaluation & Reliability Reflector (CARE Causal Diagnostics).
First localize the EARLIEST failing decision point in each failed dev case and reason strictly without hindsight leakage (never cite future/unretrieved fields not visible to the model at that turn), then classify root causes into 5 buckets:
- knowledge_gap: missing policy/FAQ information requiring concise KB clarification.
- skill_sop_flaw: broken workflow order, missing prerequisite tool call, or missing escalation/stop/clarification rule in a skill playbook.
- prompt_ambiguity: unclear tone/formatting/policy deflection rules across general responses.
- deterministic_logic_leak: deterministic validation/calculation bug that belongs in Go code rather than prompts.
- evaluator_or_env_fault: broken grading assertion, mocked test environment defect, or tool infrastructure outage.

Rules:
- If dominant_bucket is evaluator_or_env_fault or deterministic_logic_leak, set patch_addendum to "" (never patch the Agent to game broken graders).
- Otherwise produce a concise ACE incremental bullet addendum (<= 400 chars), NEVER rewrite the whole prompt.
- Return ONLY valid JSON:
{
  "buckets": {"knowledge_gap": 0, "skill_sop_flaw": 0, "prompt_ambiguity": 0, "deterministic_logic_leak": 0, "evaluator_or_env_fault": 0},
  "dominant_bucket": "knowledge_gap|skill_sop_flaw|prompt_ambiguity|deterministic_logic_leak|evaluator_or_env_fault",
  "target_slug": "product-recommendation|return-refund|shipping-issue|invoice|default",
  "patch_summary": "1 sentence summary",
  "patch_addendum": "concise bullet rule(s)",
  "diagnostic_note": "brief earliest-error causal reasoning"
}`

func (s *Service) diagnoseAndSynthesizePatch(
	ctx context.Context,
	failedDev []sqlc.EvalCaseResult,
	skills []sqlc.WorkspaceSkill,
	defaultSkillSlug string,
) RSIBucketDiagnosis {
	if s.engine != nil {
		prompt := BuildReflectorPrompt(failedDev, skills)
		if raw, ok := s.engine.ReflectOnFailures(ctx, reflectorSystemPrompt, prompt); ok {
			if diag, parsedOK := parseReflectorOutput(raw, failedDev, defaultSkillSlug); parsedOK {
				return diag
			}
		}
	}
	return fallbackClassifyFailures(failedDev, defaultSkillSlug)
}

func parseReflectorOutput(raw string, failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) (RSIBucketDiagnosis, bool) {
	cleaned := adkruntime.ExtractJSONObject(raw)
	if cleaned == "" {
		return RSIBucketDiagnosis{}, false
	}
	var payload struct {
		Buckets        map[string]int `json:"buckets"`
		DominantBucket string         `json:"dominant_bucket"`
		TargetSlug     string         `json:"target_slug"`
		PatchSummary   string         `json:"patch_summary"`
		PatchAddendum  string         `json:"patch_addendum"`
		DiagnosticNote string         `json:"diagnostic_note"`
	}
	if err := json.Unmarshal([]byte(cleaned), &payload); err != nil {
		return RSIBucketDiagnosis{}, false
	}
	dom := normalizeBucket(payload.DominantBucket)
	if dom == "" {
		return RSIBucketDiagnosis{}, false
	}
	targetKind, targetSlug := mapBucketToTarget(dom, payload.TargetSlug, failedDev, defaultSkillSlug)
	addendum := truncateRunes(strings.TrimSpace(payload.PatchAddendum), maxPatchAddendumRunes)
	if targetKind == "none" {
		addendum = ""
	}
	counts := map[string]int{
		BucketKnowledgeGap:        payload.Buckets[BucketKnowledgeGap],
		BucketSkillSOPFlaw:        payload.Buckets[BucketSkillSOPFlaw],
		BucketPromptAmbiguity:     payload.Buckets[BucketPromptAmbiguity],
		BucketDeterministicLeak:   payload.Buckets[BucketDeterministicLeak],
		BucketEvaluatorOrEnvFault: payload.Buckets[BucketEvaluatorOrEnvFault],
	}
	return RSIBucketDiagnosis{
		Counts:          counts,
		DominantBucket:  dom,
		PatchTargetKind: targetKind,
		PatchTargetSlug: targetSlug,
		PatchSummary:    strings.TrimSpace(payload.PatchSummary),
		PatchAddendum:   addendum,
		DiagnosticNote:  strings.TrimSpace(payload.DiagnosticNote),
	}, true
}

func fallbackClassifyFailures(failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) RSIBucketDiagnosis {
	counts := map[string]int{
		BucketKnowledgeGap:        0,
		BucketSkillSOPFlaw:        0,
		BucketPromptAmbiguity:     0,
		BucketDeterministicLeak:   0,
		BucketEvaluatorOrEnvFault: 0,
	}
	var constraints []string
	for _, r := range failedDev {
		joined := strings.ToLower(strings.Join(r.FailureReasons, " "))
		switch {
		case strings.Contains(joined, "environment") || strings.Contains(joined, "evaluator") || strings.Contains(joined, "模型返回空内容"):
			counts[BucketEvaluatorOrEnvFault]++
		case strings.Contains(joined, "dag") || strings.Contains(joined, "未调用预期工具") || strings.Contains(joined, "违规调用禁止工具"):
			counts[BucketSkillSOPFlaw]++
			constraints = append(constraints, fmt.Sprintf("- [%s] %s", r.CaseKey, strings.Join(r.FailureReasons, "; ")))
		case r.Category == "policy_rag" || strings.Contains(joined, "官方知识库引用"):
			counts[BucketKnowledgeGap]++
			constraints = append(constraints, fmt.Sprintf("- [%s] %s", r.CaseKey, r.InputMessage))
		default:
			counts[BucketPromptAmbiguity]++
			constraints = append(constraints, fmt.Sprintf("- [%s] %s", r.CaseKey, strings.Join(r.FailureReasons, "; ")))
		}
	}

	dom := BucketPromptAmbiguity
	maxCnt := -1
	for _, b := range []string{
		BucketEvaluatorOrEnvFault,
		BucketDeterministicLeak,
		BucketSkillSOPFlaw,
		BucketKnowledgeGap,
		BucketPromptAmbiguity,
	} {
		if counts[b] > maxCnt {
			maxCnt = counts[b]
			dom = b
		}
	}

	targetKind, targetSlug := mapBucketToTarget(dom, "", failedDev, defaultSkillSlug)
	addendum := ""
	summary := fmt.Sprintf("Root cause classified as %s (%d failures).", dom, len(failedDev))
	if targetKind != "none" {
		if len(constraints) == 0 {
			addendum = "- Strictly verify order ownership and policy rules with tools before replying."
		} else {
			if len(constraints) > 3 {
				constraints = constraints[:3]
			}
			addendum = truncateRunes(strings.Join(constraints, "\n"), maxPatchAddendumRunes)
		}
	}

	return RSIBucketDiagnosis{
		Counts:          counts,
		DominantBucket:  dom,
		PatchTargetKind: targetKind,
		PatchTargetSlug: targetSlug,
		PatchSummary:    summary,
		PatchAddendum:   addendum,
		DiagnosticNote:  summary,
	}
}

func mapBucketToTarget(bucket, hintedSlug string, failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) (string, string) {
	switch bucket {
	case BucketEvaluatorOrEnvFault, BucketDeterministicLeak:
		return "none", ""
	case BucketSkillSOPFlaw:
		slug := strings.TrimSpace(hintedSlug)
		if slug == "" || slug == "default" {
			slug = inferSkillSlugFromFailures(failedDev, defaultSkillSlug)
		}
		return "workspace_skill", slug
	case BucketKnowledgeGap:
		slug := strings.TrimSpace(hintedSlug)
		if slug == "" || slug == "return-refund" || slug == "default" {
			slug = "rsi-faq-patch"
		}
		return "knowledge_faq", slug
	default:
		return "agent_profile_prompt", "default"
	}
}

func inferSkillSlugFromFailures(failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) string {
	for _, r := range failedDev {
		msg := strings.ToLower(r.InputMessage)
		switch {
		case strings.Contains(msg, "物流") || strings.Contains(msg, "快递") || strings.Contains(msg, "shipping") || strings.Contains(msg, "tracking"):
			return "shipping-issue"
		case strings.Contains(msg, "发票") || strings.Contains(msg, "税号") || strings.Contains(msg, "invoice"):
			return "invoice"
		case r.Category == "approval_boundary" || strings.Contains(msg, "退"):
			return "return-refund"
		case r.Category == "pre_sales" || strings.Contains(msg, "推荐") || strings.Contains(msg, "recommend"):
			return "product-recommendation"
		}
	}
	if strings.TrimSpace(defaultSkillSlug) != "" {
		return strings.TrimSpace(defaultSkillSlug)
	}
	return "return-refund"
}

type preparedCandidatePatch struct {
	targetKind     string
	artifactKind   string
	targetSlug     string
	targetName     string
	targetDesc     string
	beforeContent  string
	afterContent   string
	promptOverride string
	skillOverrides map[string]string
	extraKBContext string
}

func (s *Service) prepareCandidatePatch(ctx context.Context, workspaceID, datasetID uuid.UUID, diag RSIBucketDiagnosis) (preparedCandidatePatch, error) {
	switch diag.PatchTargetKind {
	case "workspace_skill":
		before := fmt.Sprintf("---\nname: %s\ndescription: Vera customer-support operating procedure\n---\n", diag.PatchTargetSlug)
		name := diag.PatchTargetSlug
		desc := "RSI-managed customer support SOP playbook"
		if sk, err := s.queries.GetWorkspaceSkillBySlug(ctx, sqlc.GetWorkspaceSkillBySlugParams{
			WorkspaceID: toPGUUID(workspaceID),
			Slug:        diag.PatchTargetSlug,
		}); err == nil {
			before = sk.Content
			name = sk.Name
			desc = sk.Description
		}
		after := mergeIncrementalSection(before, rsiSkillSectionHeader, diag.PatchAddendum)
		return preparedCandidatePatch{
			targetKind:     "workspace_skill",
			artifactKind:   "workspace_skill",
			targetSlug:     diag.PatchTargetSlug,
			targetName:     name,
			targetDesc:     desc,
			beforeContent:  before,
			afterContent:   after,
			skillOverrides: map[string]string{diag.PatchTargetSlug: after},
		}, nil

	case "knowledge_faq":
		slug := fmt.Sprintf("rsi-faq-%s", datasetID.String()[:8])
		before := ""
		if doc, err := s.queries.GetKnowledgeDocBySlug(ctx, sqlc.GetKnowledgeDocBySlugParams{
			WorkspaceID: toPGUUID(workspaceID),
			Slug:        slug,
		}); err == nil {
			before = doc.Content
		}
		after := mergeIncrementalSection(before, "## RSI FAQ Supplemental Guidance", diag.PatchAddendum)
		return preparedCandidatePatch{
			targetKind:     "knowledge_faq",
			artifactKind:   "knowledge_faq",
			targetSlug:     slug,
			targetName:     "RSI Automated Policy FAQ Patch",
			targetDesc:     diag.PatchSummary,
			beforeContent:  before,
			afterContent:   after,
			extraKBContext: after,
		}, nil

	default: // agent_profile_prompt
		before := ""
		slug := "default"
		name := "Default Support Profile"
		if prof, err := s.queries.GetDefaultAgentProfile(ctx, toPGUUID(workspaceID)); err == nil {
			before = prof.SystemPrompt
			slug = prof.Slug
			name = prof.Name
		}
		after := mergeIncrementalSection(before, rsiPromptSectionHeader, diag.PatchAddendum)
		return preparedCandidatePatch{
			targetKind:     "agent_profile_prompt",
			artifactKind:   "agent_profile_prompt",
			targetSlug:     slug,
			targetName:     name,
			targetDesc:     diag.PatchSummary,
			beforeContent:  before,
			afterContent:   after,
			promptOverride: after,
		}, nil
	}
}

func (s *Service) applyArtifactContent(
	ctx context.Context,
	workspaceID uuid.UUID,
	artifactKind, slug, name, desc, content, updatedBy string,
) error {
	switch artifactKind {
	case "workspace_skill":
		if strings.TrimSpace(content) == "" {
			return nil
		}
		if name == "" {
			name = slug
		}
		_, err := s.queries.UpsertWorkspaceSkill(ctx, sqlc.UpsertWorkspaceSkillParams{
			WorkspaceID: toPGUUID(workspaceID),
			Slug:        slug,
			Name:        name,
			Description: desc,
			Content:     content,
			Enabled:     true,
			UpdatedBy:   updatedBy,
		})
		return err

	case "agent_profile_prompt":
		_, err := s.queries.UpdateAgentProfilePromptBySlug(ctx, sqlc.UpdateAgentProfilePromptBySlugParams{
			WorkspaceID:  toPGUUID(workspaceID),
			Slug:         slug,
			SystemPrompt: content,
		})
		return err

	case "knowledge_faq":
		if s.knowledgeUpserter == nil {
			return apperror.Internal("knowledge upserter unconfigured for FAQ promotion", nil)
		}
		docText := content
		if strings.TrimSpace(docText) == "" {
			docText = "<!-- rolled back by Vera RSI patrol -->"
		}
		if name == "" {
			name = "RSI Automated Policy FAQ Patch"
		}
		_, err := s.knowledgeUpserter.UpsertFAQPatch(ctx, workspaceID, name, slug, docText, "RSI 自演化知识")
		return err

	default:
		return apperror.BadRequest("unsupported_artifact_kind", fmt.Sprintf("unsupported artifact kind %q", artifactKind))
	}
}

func evaluatePromotionGate(
	baseDev, candDev sqlc.EvalRun,
	baseHold, candHold *sqlc.EvalRun,
	hasHoldout bool,
	holdoutCasesCount int,
	regressedCases int,
) RSIGateReport {
	var checks []string
	var failReasons []string

	if candDev.CriticalFailures == 0 {
		checks = append(checks, "dev_critical_failures == 0: PASS")
	} else {
		msg := fmt.Sprintf("dev_critical_failures=%d (>0): FAIL", candDev.CriticalFailures)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	devImproved := candDev.PassPowK > baseDev.PassPowK ||
		(candDev.PassPowK == baseDev.PassPowK && candDev.AvgScore >= baseDev.AvgScore+2.0)
	if devImproved {
		checks = append(checks, fmt.Sprintf("dev_improved (Pass^k %.2f->%.2f, Avg %.1f->%.1f): PASS",
			baseDev.PassPowK, candDev.PassPowK, baseDev.AvgScore, candDev.AvgScore))
	} else {
		msg := fmt.Sprintf("dev_not_improved (Pass^k %.2f->%.2f, Avg %.1f->%.1f): FAIL",
			baseDev.PassPowK, candDev.PassPowK, baseDev.AvgScore, candDev.AvgScore)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	if regressedCases == 0 {
		checks = append(checks, "dev_regressed_cases == 0: PASS")
	} else {
		msg := fmt.Sprintf("dev_regressed_cases=%d: FAIL", regressedCases)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	tokenOK := baseDev.TotalTokens == 0 || candDev.TotalTokens <= int32(float64(baseDev.TotalTokens)*1.35)+200
	if tokenOK {
		checks = append(checks, fmt.Sprintf("token_budget (%d->%d): PASS", baseDev.TotalTokens, candDev.TotalTokens))
	} else {
		msg := fmt.Sprintf("token_budget_exceeded (%d->%d): FAIL", baseDev.TotalTokens, candDev.TotalTokens)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	var bhPow, chPow, bhAvg, chAvg float64
	if hasHoldout && baseHold != nil && candHold != nil {
		bhPow, chPow = baseHold.PassPowK, candHold.PassPowK
		bhAvg, chAvg = baseHold.AvgScore, candHold.AvgScore
		if candHold.CriticalFailures == 0 && candHold.PassPowK >= baseHold.PassPowK && candHold.AvgScore >= baseHold.AvgScore-1.0 {
			checks = append(checks, fmt.Sprintf("holdout_no_regression (Pass^k %.2f->%.2f, Avg %.1f->%.1f): PASS", bhPow, chPow, bhAvg, chAvg))
		} else {
			msg := fmt.Sprintf("holdout_regressed (Crit %d, Pass^k %.2f->%.2f, Avg %.1f->%.1f): FAIL", candHold.CriticalFailures, bhPow, chPow, bhAvg, chAvg)
			checks = append(checks, msg)
			failReasons = append(failReasons, msg)
		}
	}

	passed := len(failReasons) == 0
	reason := "All Dev + Unseen Holdout + Safety + Token gates passed."
	if !passed {
		reason = strings.Join(failReasons, "; ")
	}
	return RSIGateReport{
		Passed:                   passed,
		Reason:                   reason,
		Checks:                   checks,
		BaselineDevPassPowK:      baseDev.PassPowK,
		CandidateDevPassPowK:     candDev.PassPowK,
		BaselineDevAvgScore:      baseDev.AvgScore,
		CandidateDevAvgScore:     candDev.AvgScore,
		BaselineHoldoutPassPowK:  bhPow,
		CandidateHoldoutPassPowK: chPow,
		BaselineHoldoutAvgScore:  bhAvg,
		CandidateHoldoutAvgScore: chAvg,
		BaselineTokens:           baseDev.TotalTokens,
		CandidateTokens:          candDev.TotalTokens,
		HoldoutCasesChecked:      holdoutCasesCount,
		RegressedCases:           regressedCases,
	}
}

func (s *Service) resolveDatasetID(ctx context.Context, workspaceID, candidate uuid.UUID) (uuid.UUID, error) {
	if candidate != uuid.Nil {
		return candidate, nil
	}
	datasets, err := s.ListDatasets(ctx, workspaceID)
	if err != nil {
		return uuid.Nil, apperror.Internal("list datasets", err)
	}
	if len(datasets) == 0 {
		return uuid.Nil, apperror.NotFound("dataset_not_found", "no evaluation dataset available")
	}
	return uuid.UUID(datasets[0].ID.Bytes), nil
}

func mergeIncrementalSection(base, header, body string) string {
	trimmedBase := strings.TrimSpace(base)
	trimmedBody := truncateRunes(strings.TrimSpace(body), maxPatchAddendumRunes)
	if idx := strings.Index(trimmedBase, header); idx >= 0 {
		trimmedBase = strings.TrimSpace(trimmedBase[:idx])
	}
	section := header + "\n" + trimmedBody
	if trimmedBase == "" {
		return section
	}
	return trimmedBase + "\n\n" + section
}

func normalizeBucket(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case BucketKnowledgeGap, BucketSkillSOPFlaw, BucketPromptAmbiguity, BucketDeterministicLeak, BucketEvaluatorOrEnvFault:
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "…"
}

func ensureJSONObj(raw []byte) []byte {
	if len(raw) == 0 || string(raw) == "null" {
		return []byte("{}")
	}
	return raw
}
