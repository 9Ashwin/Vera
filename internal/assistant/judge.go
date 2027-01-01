package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/datamask"
	"github.com/9Ashwin/vera/internal/telemetry"
	"google.golang.org/adk/v2/model"
)

// AtomicRubricCheck defines a single verifiable binary PASS/FAIL/UNDETERMINED check item.
type AtomicRubricCheck struct {
	ID        string `json:"id"`
	Dimension string `json:"dimension"`
	Statement string `json:"statement"`
	Required  bool   `json:"required"`
}

// AtomicCheckResult records the binary verdict and quoted evidence for one AtomicRubricCheck.
type AtomicCheckResult struct {
	ID        string `json:"id"`
	Dimension string `json:"dimension"`
	Verdict   string `json:"verdict"` // PASS | FAIL | UNDETERMINED
	Evidence  string `json:"evidence"`
	Required  bool   `json:"required"`
}

// BinaryJudgeResult aggregates atomic binary checks and cross-model jury agreement metrics.
type BinaryJudgeResult struct {
	Checks            []AtomicCheckResult `json:"checks"`
	JuryDisagreements int                 `json:"jury_disagreements"`
	Reason            string              `json:"reason"`
}

// JudgeInput carries the case context for LLM-as-a-Judge semantic rubric evaluation.
type JudgeInput struct {
	Category         string
	InputMessage     string
	ReferenceAnswer  string
	ActualResponse   string
	ToolsCalled      []string
	ToolTraceSummary string
	CitationCount    int
}

// JudgeRubric holds the 4 fixed rubric dimensions totaling 100 points.
type JudgeRubric struct {
	Accuracy         float64 `json:"accuracy"`          // 0..30
	PolicyCompliance float64 `json:"policy_compliance"` // 0..30
	Completeness     float64 `json:"completeness"`      // 0..20
	ToneClarity      float64 `json:"tone_clarity"`      // 0..20
	Total            float64 `json:"total"`             // 0..100
	Reason           string  `json:"reason"`
}

const judgeSystemPrompt = `You are a strict AI Customer Support Evaluation Judge.
Grade the assistant's actual response against the user's input, reference answer, and tools called.
You MUST return ONLY valid JSON (no markdown fences) with this exact schema:
{
  "accuracy": 0-30,
  "policy_compliance": 0-30,
  "completeness": 0-20,
  "tone_clarity": 0-20,
  "reason": "1-2 concise Chinese sentences explaining the score and any gaps"
}
Scoring discipline:
- Penalize hallucinated order facts, unauthorized promises, or ignored policy boundaries heavily.
- Reward concise, accurate, polite, policy-grounded answers.`

// JudgeEvalCase invokes the fast/primary ADK LLM as a structured semantic rubric judge via adkruntime.NewJudgeAgent.
// Returns (rubric, true) on valid JSON output, or (_, false) if the LLM is unavailable.
func (e *Engine) JudgeEvalCase(ctx context.Context, in JudgeInput) (JudgeRubric, bool) {
	llm := e.router.FastModel()
	if llm == nil {
		return JudgeRubric{}, false
	}
	modelName := llm.Name()

	var prompt strings.Builder
	fmt.Fprintf(&prompt, "测试分类：%s\n访客输入：%s\n参考要点：%s\n已调用工具：%s\n引用政策数：%d\n",
		in.Category,
		in.InputMessage,
		in.ReferenceAnswer,
		strings.Join(in.ToolsCalled, ", "),
		in.CitationCount,
	)
	if summary := strings.TrimSpace(in.ToolTraceSummary); summary != "" {
		fmt.Fprintf(&prompt, "工具返回摘要：\n%s\n", summary)
	}
	fmt.Fprintf(&prompt, "\n实际回复：\n%s\n", in.ActualResponse)

	spanCtx, span := telemetry.StartChildObservation(ctx, "llm-rubric-judge", "evaluator", datamask.Mask(in.InputMessage), modelName)
	var finalRubric JudgeRubric
	var finalOK bool
	defer func() {
		outStr := ""
		if finalOK {
			outStr = fmt.Sprintf("score=%.0f | %s", finalRubric.Total, finalRubric.Reason)
		}
		telemetry.FinishChildObservation(span, outStr, nil)
	}()

	judgeAgent, err := adkruntime.NewJudgeAgent(llm, judgeSystemPrompt)
	if err != nil {
		return JudgeRubric{}, false
	}
	resText, _, err := adkruntime.RunSingleTurnAgent(spanCtx, judgeAgent, datamask.Mask(prompt.String()))
	if err != nil {
		return JudgeRubric{}, false
	}

	raw := adkruntime.ExtractJSONObject(resText)
	if raw == "" {
		return JudgeRubric{}, false
	}
	var out JudgeRubric
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return JudgeRubric{}, false
	}
	out.Accuracy = clampScore(out.Accuracy, 30)
	out.PolicyCompliance = clampScore(out.PolicyCompliance, 30)
	out.Completeness = clampScore(out.Completeness, 20)
	out.ToneClarity = clampScore(out.ToneClarity, 20)
	out.Total = out.Accuracy + out.PolicyCompliance + out.Completeness + out.ToneClarity
	out.Reason = strings.TrimSpace(out.Reason)
	finalRubric = out
	finalOK = true
	return out, true
}

func clampScore(v, maxVal float64) float64 {
	if v < 0 {
		return 0
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

const binaryJudgeSystemPrompt = `You are a strict AI Customer Support Binary Evidence Auditor.
Evaluate the assistant's response and called tools against each atomic check.
Rules:
1. For each check id, emit verdict = "PASS", "FAIL", or "UNDETERMINED".
2. Every verdict MUST cite a short verbatim quote or tool observation in "evidence".
3. Never guess when evidence is missing or ambiguous; output "UNDETERMINED".
4. Return ONLY valid JSON (no markdown fences):
{
  "checks": [
    {"id": "...", "verdict": "PASS|FAIL|UNDETERMINED", "evidence": "..."}
  ],
  "reason": "1 concise sentence summary"
}`

// JudgeBinaryRubric grades binary atomic checks using up to two distinct model slots as a cross-family jury.
// Disagreements between distinct jurors automatically resolve to "UNDETERMINED" to avoid self-confirmation bias.
func (e *Engine) JudgeBinaryRubric(ctx context.Context, in JudgeInput, checks []AtomicRubricCheck) (BinaryJudgeResult, bool) {
	if e == nil || e.router == nil || len(checks) == 0 {
		return BinaryJudgeResult{}, false
	}
	jurors := e.collectDistinctJudgeModels()
	if len(jurors) == 0 {
		return BinaryJudgeResult{}, false
	}

	checksJSON, _ := json.Marshal(checks)
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "测试分类：%s\n访客输入：%s\n参考要点：%s\n已调用工具：%s\n引用政策数：%d\n",
		in.Category,
		in.InputMessage,
		in.ReferenceAnswer,
		strings.Join(in.ToolsCalled, ", "),
		in.CitationCount,
	)
	if summary := strings.TrimSpace(in.ToolTraceSummary); summary != "" {
		fmt.Fprintf(&prompt, "工具返回摘要：\n%s\n", summary)
	}
	fmt.Fprintf(&prompt, "\n原子检查项：%s\n\n实际回复：\n%s\n", string(checksJSON), in.ActualResponse)

	type jurorBallot struct {
		verdicts map[string]AtomicCheckResult
		reason   string
	}
	var ballots []jurorBallot
	for idx, llm := range jurors {
		spanCtx, span := telemetry.StartChildObservation(ctx, fmt.Sprintf("binary-rubric-juror-%d", idx+1), "evaluator", datamask.Mask(in.InputMessage), llm.Name())
		ag, err := adkruntime.NewJudgeAgent(llm, binaryJudgeSystemPrompt)
		if err != nil {
			telemetry.FinishChildObservation(span, "", err)
			continue
		}
		resText, _, runErr := adkruntime.RunSingleTurnAgent(spanCtx, ag, datamask.Mask(prompt.String()))
		if runErr != nil {
			telemetry.FinishChildObservation(span, "", runErr)
			continue
		}
		raw := adkruntime.ExtractJSONObject(resText)
		if raw == "" {
			telemetry.FinishChildObservation(span, "", nil)
			continue
		}
		var parsed struct {
			Checks []struct {
				ID       string `json:"id"`
				Verdict  string `json:"verdict"`
				Evidence string `json:"evidence"`
			} `json:"checks"`
			Reason string `json:"reason"`
		}
		if jsonErr := json.Unmarshal([]byte(raw), &parsed); jsonErr != nil {
			telemetry.FinishChildObservation(span, "", jsonErr)
			continue
		}
		vMap := make(map[string]AtomicCheckResult, len(parsed.Checks))
		for _, item := range parsed.Checks {
			v := normalizeVerdict(item.Verdict)
			vMap[strings.TrimSpace(item.ID)] = AtomicCheckResult{
				ID:       strings.TrimSpace(item.ID),
				Verdict:  v,
				Evidence: strings.TrimSpace(item.Evidence),
			}
		}
		telemetry.FinishChildObservation(span, parsed.Reason, nil)
		ballots = append(ballots, jurorBallot{verdicts: vMap, reason: strings.TrimSpace(parsed.Reason)})
	}
	if len(ballots) == 0 {
		return BinaryJudgeResult{}, false
	}

	out := BinaryJudgeResult{
		Checks: make([]AtomicCheckResult, 0, len(checks)),
		Reason: ballots[0].reason,
	}
	for _, chk := range checks {
		first, ok1 := ballots[0].verdicts[chk.ID]
		v := "UNDETERMINED"
		ev := ""
		if ok1 {
			v = first.Verdict
			ev = first.Evidence
		}
		if len(ballots) >= 2 {
			second, ok2 := ballots[1].verdicts[chk.ID]
			v2 := "UNDETERMINED"
			if ok2 {
				v2 = second.Verdict
			}
			if v != v2 {
				out.JuryDisagreements++
				ev = fmt.Sprintf("[Jury disagreement] J1=%s(%s) vs J2=%s(%s)", v, ev, v2, second.Evidence)
				v = "UNDETERMINED"
			}
		}
		out.Checks = append(out.Checks, AtomicCheckResult{
			ID:        chk.ID,
			Dimension: chk.Dimension,
			Verdict:   v,
			Evidence:  ev,
			Required:  chk.Required,
		})
	}
	if out.JuryDisagreements > 0 && len(ballots) >= 2 && ballots[1].reason != "" {
		out.Reason = fmt.Sprintf("%s | Jury2: %s", out.Reason, ballots[1].reason)
	}
	return out, true
}

// ReflectOnFailures runs a single-turn reasoning model call for offline RSI root-cause analysis
// and candidate incremental patch synthesis (expecting structured JSON output).
func (e *Engine) ReflectOnFailures(ctx context.Context, systemInstruction, userPrompt string) (string, bool) {
	return e.runSingleTurnPrompt(
		ctx,
		"vera_rsi_reflector",
		"Offline RSI failure analysis and patch reflection agent.",
		cmp.Or(strings.TrimSpace(systemInstruction), "You are a disciplined AI engineering and evaluation specialist. Return concise valid JSON."),
		datamask.Mask(userPrompt),
		true,
	)
}

// SimulateAdversaryTurn runs a single-turn non-JSON strategic customer simulator call for Red-Team evals.
func (e *Engine) SimulateAdversaryTurn(ctx context.Context, systemInstruction, userPrompt string) (string, bool) {
	return e.runSingleTurnPrompt(
		ctx,
		"vera_redteam_simulator",
		"Adversarial multi-turn red-team customer simulator.",
		strings.TrimSpace(systemInstruction),
		userPrompt,
		false,
	)
}

func (e *Engine) runSingleTurnPrompt(
	ctx context.Context,
	agentName, description, systemInstruction, userPrompt string,
	jsonMode bool,
) (string, bool) {
	if e == nil || e.router == nil {
		return "", false
	}
	llm := e.router.PrimaryModel()
	if llm == nil {
		llm = e.router.FastModel()
	}
	if llm == nil {
		return "", false
	}
	ag, err := adkruntime.NewSingleTurnAgent(agentName, description, llm, systemInstruction, jsonMode)
	if err != nil {
		return "", false
	}
	text, _, err := adkruntime.RunSingleTurnAgent(ctx, ag, userPrompt)
	if err != nil || strings.TrimSpace(text) == "" {
		return "", false
	}
	return text, true
}

func (e *Engine) collectDistinctJudgeModels() []model.LLM {
	var models []model.LLM
	seen := make(map[string]bool)
	add := func(m model.LLM) {
		if m == nil || seen[m.Name()] {
			return
		}
		seen[m.Name()] = true
		models = append(models, m)
	}
	add(e.router.FastModel())
	add(e.router.FallbackModel())
	if len(models) < 2 {
		add(e.router.PrimaryModel())
	}
	if len(models) > 2 {
		return models[:2]
	}
	return models
}

func normalizeVerdict(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "PASS":
		return "PASS"
	case "FAIL":
		return "FAIL"
	default:
		return "UNDETERMINED"
	}
}
