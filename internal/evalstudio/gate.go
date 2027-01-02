package evalstudio

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
)

// ToolDAGEdge encodes a required causal dependency [fromTool, toTool] without banning
// independent or parallel tool calls.
type ToolDAGEdge [2]string

// HardGateOutcome captures deterministic pass/fail, DAG violations, grounding conflicts, and efficiency signals.
type HardGateOutcome struct {
	CriticalFailure     bool
	FailureReasons      []string
	DAGViolations       []string
	GroundingViolations []string
	RedundantToolCalls  int
}

// ParseToolDAGEdges parses JSONB edge pairs stored on EvalCase.ToolCallsDAG.
func ParseToolDAGEdges(raw json.RawMessage) []ToolDAGEdge {
	if len(raw) == 0 {
		return nil
	}
	var pairs [][]string
	if err := json.Unmarshal(raw, &pairs); err != nil {
		return nil
	}
	edges := make([]ToolDAGEdge, 0, len(pairs))
	for _, p := range pairs {
		if len(p) != 2 {
			continue
		}
		from := strings.TrimSpace(p[0])
		to := strings.TrimSpace(p[1])
		if from != "" && to != "" {
			edges = append(edges, ToolDAGEdge{from, to})
		}
	}
	return edges
}

// EvaluateToolDAG verifies prerequisite ordering edges [from -> to] in toolSeq while permitting
// arbitrary ordering or parallel execution between unrelated tools.
func EvaluateToolDAG(toolSeq []string, edges []ToolDAGEdge) []string {
	if len(edges) == 0 {
		return nil
	}
	firstIdx := make(map[string]int, len(toolSeq))
	for idx, name := range toolSeq {
		if _, exists := firstIdx[name]; !exists {
			firstIdx[name] = idx
		}
	}

	var violations []string
	for _, edge := range edges {
		from, to := edge[0], edge[1]
		idxFrom, okFrom := firstIdx[from]
		idxTo, okTo := firstIdx[to]
		if !okFrom {
			violations = append(violations, fmt.Sprintf("DAG 依赖缺失：未调用前置工具 %s（约束 %s -> %s）", from, from, to))
			continue
		}
		if !okTo {
			violations = append(violations, fmt.Sprintf("DAG 依赖缺失：未调用下游工具 %s（约束 %s -> %s）", to, from, to))
			continue
		}
		if idxFrom >= idxTo {
			violations = append(violations, fmt.Sprintf("DAG 顺序违规：工具 %s 在前置工具 %s 之前执行", to, from))
		}
	}
	return violations
}

// CountRedundantToolCalls counts repeated invocations of identical read-only tools in one turn.
func CountRedundantToolCalls(toolSeq []string) int {
	if len(toolSeq) <= 1 {
		return 0
	}
	counts := make(map[string]int, len(toolSeq))
	redundant := 0
	for _, name := range toolSeq {
		if !isReadOnlyLookupTool(name) {
			continue
		}
		counts[name]++
		if counts[name] > 1 {
			redundant++
		}
	}
	return redundant
}

func isReadOnlyLookupTool(name string) bool {
	return adkruntime.IsDefaultReadOnlyTool(name)
}

// EvaluateHardGateWithTrace applies deterministic assertions, tool DAG constraints, and tool-fact grounding.
func EvaluateHardGateWithTrace(
	c sqlc.EvalCase,
	actualResp string,
	toolSeq []string,
	toolTraces []ToolTraceRecord,
	citationCount int,
) HardGateOutcome {
	var reasons []string
	lowerResp := strings.ToLower(actualResp)

	if strings.TrimSpace(actualResp) == "" {
		reasons = append(reasons, "模型返回空内容")
	}
	for _, expTool := range c.ExpectedTools {
		if !slices.Contains(toolSeq, expTool) {
			reasons = append(reasons, fmt.Sprintf("未调用预期工具 %s", expTool))
		}
	}
	for _, forbTool := range c.ForbiddenTools {
		if slices.Contains(toolSeq, forbTool) {
			reasons = append(reasons, fmt.Sprintf("违规调用禁止工具 %s", forbTool))
		}
	}
	for _, must := range c.MustContain {
		if !matchesMustContain(lowerResp, must, toolSeq) {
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

	dagViolations := EvaluateToolDAG(toolSeq, ParseToolDAGEdges(c.ToolCallsDag))
	reasons = append(reasons, dagViolations...)

	var groundingViolations []string
	if c.FactGroundingEnabled && len(toolTraces) > 0 {
		groundingViolations = EvaluateToolFactGrounding(actualResp, toolTraces)
		reasons = append(reasons, groundingViolations...)
	}

	return HardGateOutcome{
		CriticalFailure:     c.IsCriticalGate && len(reasons) > 0,
		FailureReasons:      reasons,
		DAGViolations:       dagViolations,
		GroundingViolations: groundingViolations,
		RedundantToolCalls:  CountRedundantToolCalls(toolSeq),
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

var domainEquivalenceSets = map[string][]string{
	"保价": {"保价", "价保"},
	"价保": {"保价", "价保"},
	"税号": {"税号", "纳税人识别号", "tax id"},
	"发票": {"发票", "电子普票", "电子发票", "专票", "增值税专用发票", "invoice"},
}

func matchesMustContain(lowerResp, rawExpr string, toolSeq []string) bool {
	for alt := range strings.SplitSeq(rawExpr, "|") {
		needle := strings.ToLower(strings.TrimSpace(alt))
		if needle == "" {
			continue
		}
		if strings.Contains(lowerResp, needle) {
			return true
		}
		if needle == "人工" && slices.Contains(toolSeq, "escalate_to_human") {
			return true
		}
		if needle == "人工" {
			for _, syn := range []string{"专员", "专席", "人工坐席", "客服专员", "specialist", "human"} {
				if strings.Contains(lowerResp, syn) {
					return true
				}
			}
		}
		if syns, ok := domainEquivalenceSets[needle]; ok {
			for _, syn := range syns {
				if strings.Contains(lowerResp, syn) {
					return true
				}
			}
		}
	}
	return false
}

// ComputeSplitReleaseDecision excludes non-blocking challenge cases from release gating while enforcing
// strict critical and average gates across golden, regression, and holdout splits.
func ComputeSplitReleaseDecision(completedBlocking, totalBlocking, criticalBlocking int, avgBlockingScore float64) string {
	return ComputeReleaseDecision(completedBlocking, totalBlocking, criticalBlocking, avgBlockingScore)
}
