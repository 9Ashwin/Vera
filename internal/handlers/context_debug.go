package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	contextDebugRecentMessageLimit = 12
	contextDebugMessageMaxRunes    = 2000
	contextDebugExcerptMaxRunes    = 400
)

// ContextDebugHandler exposes a read-only, workspace-scoped breakdown of the
// context that the Support model would consume for a conversation turn.
type ContextDebugHandler struct {
	queries    *sqlc.Queries
	convSvc    *conversation.Service
	sessionSvc *adkruntime.PGSessionService
}

// NewContextDebugHandler constructs a ContextDebugHandler.
func NewContextDebugHandler(queries *sqlc.Queries, convSvc *conversation.Service) *ContextDebugHandler {
	return &ContextDebugHandler{
		queries: queries,
		convSvc: convSvc,
	}
}

// SetSessionService wires the optional ADK session reader used to expose
// compaction diagnostics. When unset the endpoint still succeeds and reports
// compaction.source as "unavailable".
func (h *ContextDebugHandler) SetSessionService(svc *adkruntime.PGSessionService) {
	if h == nil {
		return
	}
	h.sessionSvc = svc
}

type contextDebugTokenEstimate struct {
	Total     int `json:"total"`
	System    int `json:"system"`
	History   int `json:"history"`
	Tool      int `json:"tool"`
	Citations int `json:"citations"`
}

type contextDebugMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Tokens    int    `json:"tokens"`
	CreatedAt string `json:"created_at"`
	Truncated bool   `json:"truncated,omitempty"`
}

type contextDebugCitation struct {
	Title   string  `json:"title"`
	Slug    string  `json:"slug"`
	Score   float64 `json:"score"`
	Excerpt string  `json:"excerpt"`
}

type contextDebugToolStep struct {
	Name       string `json:"name"`
	Target     string `json:"target,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Status     string `json:"status,omitempty"`
	CallID     string `json:"call_id,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Internal   bool   `json:"internal,omitempty"`
	Dedup      bool   `json:"dedup,omitempty"`
}

type contextDebugResponse struct {
	ConversationID           string                     `json:"conversation_id"`
	ModelSlot                string                     `json:"model_slot"`
	ModelName                string                     `json:"model_name"`
	PromptSHA256             string                     `json:"prompt_sha256"`
	RecommendationSHA256     string                     `json:"recommendation_sha256"`
	SystemPrompt             string                     `json:"system_prompt"`
	TokenEstimate            contextDebugTokenEstimate  `json:"token_estimate"`
	TokenEstimateApproximate bool                       `json:"token_estimate_approximate"`
	RecentMessages           []contextDebugMessage      `json:"recent_messages"`
	Citations                []contextDebugCitation     `json:"citations"`
	ToolSteps                []contextDebugToolStep     `json:"tool_steps"`
	LatestAssistantAt        string                     `json:"latest_assistant_at"`
	ThreeTierIndex           contextDebugThreeTierIndex `json:"three_tier_index"`
	Compaction               contextDebugCompaction     `json:"compaction"`
}

type contextDebugThreeTierIndex struct {
	Triggered           bool                             `json:"triggered"`
	TotalMessages       int                              `json:"total_messages"`
	TotalTokens         int                              `json:"total_tokens"`
	ArchivedCount       int                              `json:"archived_count"`
	RecentVerbatimCount int                              `json:"recent_verbatim_count"`
	ArchivedEntries     []assistant.ArchivedMessageEntry `json:"archived_entries"`
}

type contextDebugMeta struct {
	ModelSlot            string
	ModelName            string
	PromptSHA256         string
	RecommendationSHA256 string
	Citations            []contextDebugCitation
	ToolSteps            []contextDebugToolStep
}

// GetConversationContext returns the context composition and approximate token
// breakdown for the latest assistant turn of a conversation.
func (h *ContextDebugHandler) GetConversationContext(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	if h.convSvc == nil {
		apperror.WriteHTTP(w, apperror.Internal("context debug unavailable", nil))
		return
	}
	// Get scopes by workspace_id, so conversations from another workspace resolve as 404.
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	msgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	resp := buildContextDebugResponse(conv, msgs)
	resp.Compaction = h.buildContextDebugCompaction(r.Context(), conv)
	writeJSON(w, http.StatusOK, resp)
}

func buildContextDebugResponse(conv sqlc.Conversation, msgs []sqlc.Message) contextDebugResponse {
	systemPrompt := assistant.SupportPromptText("")

	var latestAssistant *sqlc.Message
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			latestAssistant = &msgs[i]
			break
		}
	}

	meta := emptyContextDebugMeta()
	latestAssistantAt := ""
	if latestAssistant != nil {
		meta = parseContextDebugMeta(latestAssistant.Metadata)
		latestAssistantAt = formatContextDebugTimestamp(latestAssistant.CreatedAt)
	}

	modelSlot := meta.ModelSlot
	modelName := meta.ModelName
	if modelSlot == "" || modelName == "" {
		sessionState := parseJSONObject(conv.SessionState)
		if modelSlot == "" {
			modelSlot = firstStringField(sessionState, "model_slot", "modelSlot")
		}
		if modelName == "" {
			modelName = firstStringField(sessionState, "model_name", "modelName")
		}
	}

	start := 0
	if len(msgs) > contextDebugRecentMessageLimit {
		start = len(msgs) - contextDebugRecentMessageLimit
	}
	recentMessages := make([]contextDebugMessage, 0, len(msgs)-start)
	historyTokens := 0
	for _, m := range msgs[start:] {
		content, truncated := truncateRunes(m.Content, contextDebugMessageMaxRunes)
		tokens := estimateTokens(m.Content)
		historyTokens += tokens
		recentMessages = append(recentMessages, contextDebugMessage{
			Role:      m.Role,
			Content:   content,
			Tokens:    tokens,
			CreatedAt: formatContextDebugTimestamp(m.CreatedAt),
			Truncated: truncated,
		})
	}

	systemTokens := estimateTokens(systemPrompt)
	toolTokens := estimateToolStepsTokens(meta.ToolSteps)
	citationTokens := estimateCitationsTokens(meta.Citations)
	totalTokens := systemTokens + historyTokens + toolTokens + citationTokens

	if meta.Citations == nil {
		meta.Citations = []contextDebugCitation{}
	}
	if meta.ToolSteps == nil {
		meta.ToolSteps = []contextDebugToolStep{}
	}

	snap := assistant.BuildConversationCompactionSnapshot(msgs, 6, 8, 2400)
	resp := contextDebugResponse{
		ConversationID:           uuid.UUID(conv.ID.Bytes).String(),
		ModelSlot:                modelSlot,
		ModelName:                modelName,
		PromptSHA256:             meta.PromptSHA256,
		RecommendationSHA256:     meta.RecommendationSHA256,
		SystemPrompt:             systemPrompt,
		TokenEstimateApproximate: true,
		TokenEstimate: contextDebugTokenEstimate{
			Total:     totalTokens,
			System:    systemTokens,
			History:   historyTokens,
			Tool:      toolTokens,
			Citations: citationTokens,
		},
		RecentMessages:    recentMessages,
		Citations:         meta.Citations,
		ToolSteps:         meta.ToolSteps,
		LatestAssistantAt: latestAssistantAt,
		ThreeTierIndex: contextDebugThreeTierIndex{
			Triggered:           snap.Triggered,
			TotalMessages:       snap.TotalMessages,
			TotalTokens:         snap.TotalTokens,
			ArchivedCount:       len(snap.Archived),
			RecentVerbatimCount: snap.RecentVerbatimCount,
			ArchivedEntries:     snap.Archived,
		},
		Compaction: unavailableContextDebugCompaction(),
	}
	return resp
}

func emptyContextDebugMeta() contextDebugMeta {
	return contextDebugMeta{
		Citations: []contextDebugCitation{},
		ToolSteps: []contextDebugToolStep{},
	}
}

func parseContextDebugMeta(raw json.RawMessage) contextDebugMeta {
	meta := emptyContextDebugMeta()
	obj := parseJSONObject(raw)
	if obj == nil {
		return meta
	}
	meta.ModelSlot = firstStringField(obj, "model_slot", "modelSlot")
	meta.ModelName = firstStringField(obj, "model_name", "modelName")
	meta.PromptSHA256 = firstStringField(obj, "prompt_sha256", "promptSha256")
	meta.RecommendationSHA256 = firstStringField(obj, "recommendation_sha256", "recommendationSha256")
	meta.Citations = extractContextDebugCitations(obj)
	meta.ToolSteps = extractContextDebugToolSteps(obj)
	return meta
}

func extractContextDebugCitations(meta map[string]any) []contextDebugCitation {
	citations := []contextDebugCitation{}
	raw, ok := meta["citations"]
	if !ok {
		return citations
	}
	items, ok := raw.([]any)
	if !ok {
		return citations
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		title := firstStringField(entry, "title", "name")
		slug := firstStringField(entry, "slug")
		excerpt, _ := truncateRunes(firstStringField(entry, "excerpt", "content"), contextDebugExcerptMaxRunes)
		score, _ := toFloat64Value(entry["score"])
		if title == "" && slug == "" && excerpt == "" {
			continue
		}
		citations = append(citations, contextDebugCitation{
			Title:   title,
			Slug:    slug,
			Score:   score,
			Excerpt: excerpt,
		})
	}
	return citations
}

func extractContextDebugToolSteps(meta map[string]any) []contextDebugToolStep {
	steps := []contextDebugToolStep{}
	raw, ok := meta["tool_steps"]
	if !ok {
		return steps
	}
	items, ok := raw.([]any)
	if !ok {
		return steps
	}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		step := contextDebugToolStep{
			Name:     firstStringField(entry, "name", "tool_name", "toolName"),
			Target:   firstStringField(entry, "target"),
			Summary:  firstStringField(entry, "summary"),
			Status:   firstStringField(entry, "status"),
			CallID:   firstStringField(entry, "call_id", "callId", "id"),
			Internal: toBoolValue(entry["internal"]),
			Dedup:    toBoolValue(entry["dedup"]),
		}
		if duration, ok := toFloat64Value(entry["duration_ms"]); ok {
			step.DurationMs = int64(duration)
		} else if duration, ok := toFloat64Value(entry["durationMs"]); ok {
			step.DurationMs = int64(duration)
		}
		if step.Name == "" && step.Target == "" && step.Summary == "" && step.Status == "" && step.CallID == "" {
			continue
		}
		steps = append(steps, step)
	}
	return steps
}

func estimateToolStepsTokens(steps []contextDebugToolStep) int {
	if len(steps) == 0 {
		return 0
	}
	var b strings.Builder
	for _, step := range steps {
		b.WriteString(step.Name)
		b.WriteByte(' ')
		b.WriteString(step.Target)
		b.WriteByte(' ')
		b.WriteString(step.Summary)
		b.WriteByte(' ')
		b.WriteString(step.Status)
		b.WriteByte('\n')
	}
	return estimateTokens(b.String())
}

func estimateCitationsTokens(citations []contextDebugCitation) int {
	if len(citations) == 0 {
		return 0
	}
	var b strings.Builder
	for _, c := range citations {
		b.WriteString(c.Title)
		b.WriteByte(' ')
		b.WriteString(c.Slug)
		b.WriteByte(' ')
		b.WriteString(c.Excerpt)
		b.WriteByte('\n')
	}
	return estimateTokens(b.String())
}

// estimateTokens is a deliberately simple heuristic used only for the debug
// panel: CJK characters count as roughly one token each, other characters as
// roughly four characters per token. Real model tokenizers vary by model.
func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	cjk := 0
	other := 0
	for _, r := range text {
		if isCJKTokenRune(r) {
			cjk++
		} else {
			other++
		}
	}
	tokens := cjk + (other+3)/4
	if tokens == 0 {
		tokens = 1
	}
	return tokens
}

func isCJKTokenRune(r rune) bool {
	if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
		return true
	}
	return (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

func truncateRunes(s string, max int) (string, bool) {
	if max <= 0 {
		return s, false
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s, false
	}
	return string(runes[:max]) + "…", true
}

func formatContextDebugTimestamp(ts pgtype.Timestamptz) string {
	if !ts.Valid || ts.Time.IsZero() {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

func parseJSONObject(raw []byte) map[string]any {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil
	}
	return obj
}

func firstStringField(obj map[string]any, keys ...string) string {
	if obj == nil {
		return ""
	}
	for _, key := range keys {
		val, ok := obj[key]
		if !ok {
			continue
		}
		if s, ok := val.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func toFloat64Value(val any) (float64, bool) {
	switch v := val.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func toBoolValue(val any) bool {
	switch v := val.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default:
		return false
	}
}
