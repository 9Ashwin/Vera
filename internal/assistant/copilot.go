package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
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

// StructuredSessionSummary captures 4-field semi-structured wrap-up notes
// (background / customer issue / progress / resolution) to slash operator ACW.
type StructuredSessionSummary struct {
	Background    string `json:"background"`
	CustomerIssue string `json:"customer_issue"`
	Progress      string `json:"progress"`
	Resolution    string `json:"resolution"`
}

// AssistSuggestion is the non-intrusive Copilot output returned to the Operator workbench.
type AssistSuggestion struct {
	DraftID            string                    `json:"draft_id,omitempty"`
	SuggestedReply     string                    `json:"suggested_reply"`
	Summary            string                    `json:"summary"`
	StructuredSummary  *StructuredSessionSummary `json:"structured_summary,omitempty"`
	RecommendedActions []string                  `json:"recommended_actions"`
	Citations          []AssistCitation          `json:"citations"`
	Confidence         string                    `json:"confidence"` // high | medium | low
	ModelName          string                    `json:"model_name"`
	LatencyMs          int64                     `json:"latency_ms"`
}

// RewriteDiff tracks how much an operator accepted vs edited a Copilot draft before sending.
type RewriteDiff struct {
	DraftID   string  `json:"draft_id"`
	Action    string  `json:"action"`     // adopted_exact | edited | ignored
	EditRatio float64 `json:"edit_ratio"` // 0.0 (identical) .. 1.0 (completely rewritten)
}

// ComputeRewriteDiff compares a Copilot suggested draft against what the operator actually sent.
func ComputeRewriteDiff(draftID, draft, sent string) RewriteDiff {
	dRunes := []rune(strings.TrimSpace(draft))
	sRunes := []rune(strings.TrimSpace(sent))
	if len(sRunes) == 0 {
		return RewriteDiff{DraftID: draftID, Action: "ignored", EditRatio: 1.0}
	}
	if string(dRunes) == string(sRunes) {
		return RewriteDiff{DraftID: draftID, Action: "adopted_exact", EditRatio: 0.0}
	}
	if len(dRunes) == 0 {
		return RewriteDiff{DraftID: draftID, Action: "edited", EditRatio: 1.0}
	}
	dist := runeLevenshtein(dRunes, sRunes)
	ratio := float64(dist) / float64(max(len(dRunes), len(sRunes)))
	if ratio > 1.0 {
		ratio = 1.0
	}
	action := "edited"
	if ratio >= 0.85 {
		action = "ignored"
	}
	return RewriteDiff{DraftID: draftID, Action: action, EditRatio: ratio}
}

func runeLevenshtein(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		copy(prev, curr)
	}
	return prev[len(b)]
}

const copilotSystemPrompt = `You are Vera Operator Copilot, assisting a human support Operator during a live customer conversation.
You MUST output ONLY valid JSON (no markdown fences, no commentary) with this exact schema:
{
  "summary": "1-2 sentence Chinese summary of the customer's situation and core issue",
  "structured_summary": {
    "background": "Concise Chinese background (order ID/status/account context if present)",
    "customer_issue": "Core customer request or complaint in 1 sentence",
    "progress": "Actions taken, policy verified, or current pending blocker",
    "resolution": "Recommended or completed resolution next step"
  },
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
	llm := e.router.FastModel()
	modelName := ""
	if llm != nil {
		modelName = llm.Name()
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
	var inTokens, outTokens int
	defer func() {
		telemetry.FinishObservation(span, finalOut.SuggestedReply, finalOut.ModelName, inTokens, outTokens, nil)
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
		DraftID:    uuid.NewString(),
		Citations:  in.Citations,
		ModelName:  modelName,
		Confidence: "medium",
	}
	if len(in.Citations) > 0 {
		out.Confidence = "high"
	}

	if llm != nil {
		if copilotAgent, agErr := adkruntime.NewCopilotAgent(llm, copilotSystemPrompt); agErr == nil {
			resText, usage, runErr := adkruntime.RunSingleTurnAgent(spanCtx, copilotAgent, prompt.String())
			if runErr == nil {
				if usage != nil {
					inTokens = int(usage.PromptTokenCount)
					outTokens = int(usage.CandidatesTokenCount)
				}
				raw := cleanJSONFence(resText)
				if raw != "" {
					var parsed struct {
						Summary            string                    `json:"summary"`
						StructuredSummary  *StructuredSessionSummary `json:"structured_summary"`
						SuggestedReply     string                    `json:"suggested_reply"`
						RecommendedActions []string                  `json:"recommended_actions"`
						Confidence         string                    `json:"confidence"`
					}
					if jErr := json.Unmarshal([]byte(raw), &parsed); jErr == nil && strings.TrimSpace(parsed.SuggestedReply) != "" {
						out.Summary = strings.TrimSpace(parsed.Summary)
						out.SuggestedReply = strings.TrimSpace(parsed.SuggestedReply)
						out.RecommendedActions = parsed.RecommendedActions
						out.StructuredSummary = mergeSessionSummary(parsed.StructuredSummary, buildDeterministicSessionSummary(in, out.Summary, out.SuggestedReply))
						if parsed.Confidence == "high" || parsed.Confidence == "medium" || parsed.Confidence == "low" {
							out.Confidence = parsed.Confidence
						}
						out.LatencyMs = time.Since(start).Milliseconds()
						finalOut = out
						return out
					}
				}
			}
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
	out.StructuredSummary = buildDeterministicSessionSummary(in, out.Summary, out.SuggestedReply)
	out.LatencyMs = time.Since(start).Milliseconds()
	finalOut = out
	return out
}

func mergeSessionSummary(parsed, fallback *StructuredSessionSummary) *StructuredSessionSummary {
	if parsed == nil {
		return fallback
	}
	out := &StructuredSessionSummary{
		Background:    strings.TrimSpace(parsed.Background),
		CustomerIssue: strings.TrimSpace(parsed.CustomerIssue),
		Progress:      strings.TrimSpace(parsed.Progress),
		Resolution:    strings.TrimSpace(parsed.Resolution),
	}
	if out.Background == "" && fallback != nil {
		out.Background = fallback.Background
	}
	if out.CustomerIssue == "" && fallback != nil {
		out.CustomerIssue = fallback.CustomerIssue
	}
	if out.Progress == "" && fallback != nil {
		out.Progress = fallback.Progress
	}
	if out.Resolution == "" && fallback != nil {
		out.Resolution = fallback.Resolution
	}
	return out
}

func buildDeterministicSessionSummary(in AssistInput, summary, reply string) *StructuredSessionSummary {
	bg := fmt.Sprintf("访客 %s 进线咨询，共 %d 轮最近消息。", firstNonEmpty(strings.TrimSpace(in.BuyerExternalID), "匿名客户"), len(in.Transcript))
	if len(in.OrderSummaries) > 0 {
		bg = fmt.Sprintf("访客 %s，关联订单：%s", firstNonEmpty(strings.TrimSpace(in.BuyerExternalID), "客户"), in.OrderSummaries[0])
	}

	issue := strings.TrimSpace(summary)
	for i := len(in.Transcript) - 1; i >= 0; i-- {
		line := strings.TrimSpace(in.Transcript[i])
		if strings.HasPrefix(line, "[visitor]") {
			msg := strings.TrimSpace(strings.TrimPrefix(line, "[visitor]"))
			if msg != "" {
				issue = msg
				break
			}
		}
	}
	if issue == "" {
		issue = "访客售后/订单咨询待核实处理。"
	}

	progress := fmt.Sprintf("已核查最近 %d 条对话记录。", len(in.Transcript))
	if len(in.Citations) > 0 {
		progress = fmt.Sprintf("已检索并命中政策《%s》等 %d 条知识库片段。", in.Citations[0].Title, len(in.Citations))
	}

	resolution := strings.TrimSpace(reply)
	if resolution == "" {
		resolution = "待人工坐席核实具体订单与物流状态后给予明确答复或提交工单。"
	}

	return &StructuredSessionSummary{
		Background:    bg,
		CustomerIssue: issue,
		Progress:      progress,
		Resolution:    resolution,
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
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
