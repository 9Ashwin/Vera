package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/relaydesk/internal/telemetry"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/message"
	"github.com/microsoft/agent-framework-go/provider/openaiprovider"
)

// AssistCitation represents a policy document chunk surfaced to the Operator Copilot.
type AssistCitation struct {
	DocID   string  `json:"doc_id"`
	Title   string  `json:"title"`
	Score   float64 `json:"score"`
	Excerpt string  `json:"excerpt"`
}

// AssistInput holds read-only context for Operator Copilot reply drafting.
type AssistInput struct {
	BuyerExternalID string
	Transcript      []string
	OrderSummaries  []string
	Citations       []AssistCitation
}

// AssistSuggestion is the non-intrusive Copilot output returned to the Operator workbench.
type AssistSuggestion struct {
	SuggestedReply     string           `json:"suggested_reply"`
	Summary            string           `json:"summary"`
	RecommendedActions []string         `json:"recommended_actions"`
	Citations          []AssistCitation `json:"citations"`
	Confidence         string           `json:"confidence"` // high | medium | low
	ModelName          string           `json:"model_name"`
	LatencyMs          int64            `json:"latency_ms"`
}

const copilotSystemPrompt = `You are RelayDesk Operator Copilot, assisting a human support Operator during a live customer conversation.
You MUST output ONLY valid JSON (no markdown fences, no commentary) with this exact schema:
{
  "summary": "1-2 sentence Chinese summary of the customer's situation and core issue",
  "suggested_reply": "Polite, accurate, ready-to-send Chinese reply grounded strictly in the provided orders and policy excerpts",
  "recommended_actions": ["short actionable next step 1", "short actionable next step 2"],
  "confidence": "high" | "medium" | "low"
}
Rules:
- Never invent order statuses, tracking numbers, or compensation outside the provided policy excerpts.
- Keep suggested_reply clear, empathetic, and concise.`

// GenerateAssist produces a read-only draft reply and recommended actions for an Operator without writing to the conversation.
func (e *Engine) GenerateAssist(ctx context.Context, in AssistInput) AssistSuggestion {
	start := time.Now()
	_, modelName := e.router.Resolve(SlotFast)
	if modelName == "" {
		_, modelName = e.router.Resolve(SlotPrimary)
	}
	spanCtx, span := telemetry.StartObservation(ctx, telemetry.TraceMeta{
		Name:      "operator-copilot-assist",
		UserID:    in.BuyerExternalID,
		Input:     strings.Join(in.Transcript, "\n"),
		Tags:      []string{"feature:copilot"},
		ObsType:   "agent",
		ModelName: modelName,
	})
	var finalOut AssistSuggestion
	defer func() {
		telemetry.FinishObservation(span, finalOut.SuggestedReply, finalOut.ModelName, 0, 0, nil)
	}()

	var prompt strings.Builder
	prompt.WriteString("请基于以下会话记录、订单信息与官方政策片段，为人工坐席生成推荐回复 JSON：\n\n")
	if in.BuyerExternalID != "" {
		fmt.Fprintf(&prompt, "访客标识：%s\n", in.BuyerExternalID)
	}
	if len(in.OrderSummaries) > 0 {
		prompt.WriteString("\n【关联订单】\n")
		for _, o := range in.OrderSummaries {
			fmt.Fprintf(&prompt, "- %s\n", o)
		}
	}
	if len(in.Citations) > 0 {
		prompt.WriteString("\n【命中的官方政策】\n")
		for _, c := range in.Citations {
			fmt.Fprintf(&prompt, "- 《%s》：%s\n", c.Title, c.Excerpt)
		}
	}
	prompt.WriteString("\n【最近对话记录】\n")
	for _, line := range in.Transcript {
		prompt.WriteString(line)
		prompt.WriteByte('\n')
	}

	out := AssistSuggestion{
		Citations:  in.Citations,
		ModelName:  modelName,
		Confidence: "medium",
	}

	if len(in.Citations) > 0 {
		out.Confidence = "high"
	}

	ag := openaiprovider.NewChatCompletionsAgent(e.router.Client(), openaiprovider.AgentConfig{
		Config: agent.Config{
			Name: "RelayDeskCopilot",
		},
		Instructions: copilotSystemPrompt,
		Model:        modelName,
	})
	var sb strings.Builder
	for upd, sErr := range ag.RunText(spanCtx, prompt.String(), agent.Stream(true)) {
		if sErr != nil {
			sb.Reset()
			break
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
	if raw != "" {
		var parsed struct {
			Summary            string   `json:"summary"`
			SuggestedReply     string   `json:"suggested_reply"`
			RecommendedActions []string `json:"recommended_actions"`
			Confidence         string   `json:"confidence"`
		}
		if jErr := json.Unmarshal([]byte(raw), &parsed); jErr == nil && strings.TrimSpace(parsed.SuggestedReply) != "" {
			out.Summary = strings.TrimSpace(parsed.Summary)
			out.SuggestedReply = strings.TrimSpace(parsed.SuggestedReply)
			out.RecommendedActions = parsed.RecommendedActions
			if parsed.Confidence == "high" || parsed.Confidence == "medium" || parsed.Confidence == "low" {
				out.Confidence = parsed.Confidence
			}
			out.LatencyMs = time.Since(start).Milliseconds()
			finalOut = out
			return out
		}
	}

	// Deterministic policy-grounded fallback if LLM is unavailable or returned non-JSON.
	out.Summary = "已汇总访客最近消息与关联订单，建议按官方政策跟进回复。"
	if len(in.Citations) > 0 {
		out.SuggestedReply = fmt.Sprintf("您好，我已查看您的问题。根据《%s》的相关规定：%s\n\n如需我协助办理具体操作或创建跟进工单，请随时告知。",
			in.Citations[0].Title, in.Citations[0].Excerpt)
		out.RecommendedActions = []string{"核对访客订单状态", "按政策说明答复访客", "必要时一键转工单跟进"}
	} else {
		out.Confidence = "low"
		out.SuggestedReply = "您好，我是人工客服，已收到您的咨询并正在为您核实详情，请稍候片刻。"
		out.RecommendedActions = []string{"向访客确认订单号或问题描述", "如需跨部门处理请创建跟进工单"}
	}
	out.ModelName = "deterministic_copilot"
	out.LatencyMs = time.Since(start).Milliseconds()
	finalOut = out
	return out
}

func cleanJSONFence(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}
