package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/9Ashwin/relaydesk/internal/telemetry"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/message"
	"github.com/microsoft/agent-framework-go/provider/openaiprovider"
)

// JudgeInput carries the case context for LLM-as-a-Judge semantic rubric evaluation.
type JudgeInput struct {
	Category        string
	InputMessage    string
	ReferenceAnswer string
	ActualResponse  string
	ToolsCalled     []string
	CitationCount   int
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

// JudgeEvalCase invokes the fast/primary LLM as a structured semantic rubric judge.
// Returns (rubric, true) on valid JSON output, or (_, false) if the LLM is unavailable.
func (e *Engine) JudgeEvalCase(ctx context.Context, in JudgeInput) (JudgeRubric, bool) {
	_, modelName := e.router.Resolve(SlotFast)
	if modelName == "" {
		_, modelName = e.router.Resolve(SlotPrimary)
	}
	if modelName == "" {
		return JudgeRubric{}, false
	}

	var prompt strings.Builder
	fmt.Fprintf(&prompt, "测试分类：%s\n访客输入：%s\n参考要点：%s\n已调用工具：%s\n引用政策数：%d\n\n实际回复：\n%s\n",
		in.Category,
		in.InputMessage,
		in.ReferenceAnswer,
		strings.Join(in.ToolsCalled, ", "),
		in.CitationCount,
		in.ActualResponse,
	)

	spanCtx, span := telemetry.StartChildObservation(ctx, "llm-rubric-judge", "evaluator", in.InputMessage, modelName)
	var finalRubric JudgeRubric
	var finalOK bool
	defer func() {
		outStr := ""
		if finalOK {
			outStr = fmt.Sprintf("score=%.0f | %s", finalRubric.Total, finalRubric.Reason)
		}
		telemetry.FinishChildObservation(span, outStr, nil)
	}()

	ag := openaiprovider.NewChatCompletionsAgent(e.router.Client(), openaiprovider.AgentConfig{
		Config:       agent.Config{Name: "RelayDeskEvalJudge"},
		Instructions: judgeSystemPrompt,
		Model:        modelName,
	})
	var sb strings.Builder
	for upd, err := range ag.RunText(spanCtx, prompt.String(), agent.Stream(true)) {
		if err != nil {
			return JudgeRubric{}, false
		}
		if upd == nil {
			continue
		}
		for _, c := range upd.Contents {
			if tc, ok := c.(*message.TextContent); ok && tc.Text != "" {
				sb.WriteString(tc.Text)
			}
		}
	}

	raw := cleanJSONFence(sb.String())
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
