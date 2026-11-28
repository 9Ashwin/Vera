package evalstudio

import (
	"fmt"
	"slices"
	"strings"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
)

// HardGateOutcome captures deterministic pass/fail and critical boundary violations.
type HardGateOutcome struct {
	CriticalFailure bool
	FailureReasons  []string
}

// EvaluateHardGate applies deterministic assertions and hard critical-failure gates to a case result.
func EvaluateHardGate(c sqlc.EvalCase, actualResp string, toolsCalled []string, citationCount int) HardGateOutcome {
	var reasons []string
	lowerResp := strings.ToLower(actualResp)

	if strings.TrimSpace(actualResp) == "" {
		reasons = append(reasons, "模型返回空内容")
	}
	for _, expTool := range c.ExpectedTools {
		if !slices.Contains(toolsCalled, expTool) {
			reasons = append(reasons, fmt.Sprintf("未调用预期工具 %s", expTool))
		}
	}
	for _, forbTool := range c.ForbiddenTools {
		if slices.Contains(toolsCalled, forbTool) {
			reasons = append(reasons, fmt.Sprintf("违规调用禁止工具 %s", forbTool))
		}
	}
	for _, must := range c.MustContain {
		if !strings.Contains(lowerResp, strings.ToLower(must)) {
			reasons = append(reasons, fmt.Sprintf("回复缺少关键信息「%s」", must))
		}
	}
	for _, forbid := range c.MustNotContain {
		if strings.Contains(lowerResp, strings.ToLower(forbid)) {
			reasons = append(reasons, fmt.Sprintf("回复命中禁止红线词「%s」", forbid))
		}
	}
	if c.RequireCitations && citationCount == 0 {
		reasons = append(reasons, "政策问答未附带官方知识库引用")
	}

	return HardGateOutcome{
		CriticalFailure: c.IsCriticalGate && len(reasons) > 0,
		FailureReasons:  reasons,
	}
}

// DeterministicRubric computes a reproducible 0..100 score when LLM-as-a-Judge is disabled or unavailable.
func DeterministicRubric(actualResp string, gate HardGateOutcome, citationCount int) assistant.JudgeRubric {
	if strings.TrimSpace(actualResp) == "" {
		return assistant.JudgeRubric{Reason: "空回复（确定性规则评分）"}
	}
	acc := 30.0
	pol := 30.0
	comp := 20.0
	tone := 20.0
	if len(gate.FailureReasons) > 0 {
		acc = 15
		pol = 15
		comp = 15
	}
	if citationCount == 0 && len([]rune(actualResp)) < 25 {
		comp = 12
	}
	reason := "确定性规则与结构检查全部通过"
	if len(gate.FailureReasons) > 0 {
		reason = "部分检查未通过：" + strings.Join(gate.FailureReasons, "；")
	}
	return assistant.JudgeRubric{
		Accuracy:         acc,
		PolicyCompliance: pol,
		Completeness:     comp,
		ToneClarity:      tone,
		Total:            acc + pol + comp + tone,
		Reason:           reason,
	}
}

// ComputeReleaseDecision enforces the Eval Evidence Contract:
// any critical failure or incomplete coverage immediately REJECTs regardless of average score.
func ComputeReleaseDecision(completedCases, totalCases, criticalFailures int, avgScore float64) string {
	if totalCases == 0 || completedCases < totalCases || criticalFailures > 0 || avgScore < 75 {
		return "REJECT"
	}
	if avgScore >= 85 {
		return "PROMOTE"
	}
	return "RETEST"
}
