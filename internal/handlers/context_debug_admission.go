package handlers

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

const (
	contextDebugDefaultBudgetTokens = 6000
	contextDebugMinBudgetTokens     = 1000
	contextDebugMaxBudgetTokens     = 128000
	contextDebugAdmissionPolicy     = "priority_trim"

	contextDebugBudgetSourceDefault = "default"
	contextDebugBudgetSourceQuery   = "query"

	contextDebugAdmissionActionDropOldestMessages  = "drop_oldest_messages"
	contextDebugAdmissionActionDropLowestCitations = "drop_lowest_citations"
	contextDebugAdmissionActionDropOldestToolSteps = "drop_oldest_tool_steps"
	contextDebugAdmissionActionOverflow            = "overflow"

	contextDebugCompactionThresholdTokens    = 6000
	contextDebugCompactionEventRetentionSize = 10
	contextDebugCompactionSummaryMaxRunes    = 800

	contextDebugCompactionSourceADKSession  = "adk_session"
	contextDebugCompactionSourceUnavailable = "unavailable"
)

type contextDebugAdmissionStep struct {
	Action      string `json:"action"`
	Removed     int    `json:"removed"`
	TokensAfter int    `json:"tokens_after"`
}

type contextDebugAdmission struct {
	Policy           string                      `json:"policy"`
	BudgetTokens     int                         `json:"budget_tokens"`
	BudgetSource     string                      `json:"budget_source"`
	TokensBefore     int                         `json:"tokens_before"`
	TokensAfter      int                         `json:"tokens_after"`
	Fits             bool                        `json:"fits"`
	OverflowTokens   int                         `json:"overflow_tokens"`
	KeptMessages     int                         `json:"kept_messages"`
	DroppedMessages  int                         `json:"dropped_messages"`
	KeptCitations    int                         `json:"kept_citations"`
	DroppedCitations int                         `json:"dropped_citations"`
	KeptToolSteps    int                         `json:"kept_tool_steps"`
	DroppedToolSteps int                         `json:"dropped_tool_steps"`
	DroppedTokens    int                         `json:"dropped_tokens"`
	Steps            []contextDebugAdmissionStep `json:"steps"`
}

type contextDebugCompaction struct {
	Enabled            bool   `json:"enabled"`
	ThresholdTokens    int    `json:"threshold_tokens"`
	EventRetentionSize int    `json:"event_retention_size"`
	Source             string `json:"source"`
	SessionID          string `json:"session_id"`
	ADKEventCount      int    `json:"adk_event_count"`
	CompactionCount    int    `json:"compaction_count"`
	RetainedEvents     int    `json:"retained_events"`
	LatestCompactedAt  string `json:"latest_compacted_at"`
	LatestSummary      string `json:"latest_summary"`
}

type adkCompactionSummary struct {
	EventCount        int
	CompactionCount   int
	RetainedEvents    int
	LatestCompactedAt string
	LatestSummary     string
}

// parseContextDebugBudget reads the optional budget_tokens query parameter.
// Absent parameters fall back to the default budget; present but malformed or
// out-of-range values are rejected.
func parseContextDebugBudget(r *http.Request) (int, string, bool) {
	if r == nil || r.URL == nil {
		return contextDebugDefaultBudgetTokens, contextDebugBudgetSourceDefault, true
	}
	values, present := r.URL.Query()["budget_tokens"]
	if !present || len(values) == 0 {
		return contextDebugDefaultBudgetTokens, contextDebugBudgetSourceDefault, true
	}
	raw := strings.TrimSpace(values[0])
	budget, err := strconv.Atoi(raw)
	if err != nil || budget < contextDebugMinBudgetTokens || budget > contextDebugMaxBudgetTokens {
		return 0, "", false
	}
	return budget, contextDebugBudgetSourceQuery, true
}

// simulateContextAdmission deterministically projects which pieces of the
// current context survive a priority trim to budgetTokens and annotates each
// response item with its admitted flag.
func simulateContextAdmission(resp *contextDebugResponse, budgetTokens int, budgetSource string) contextDebugAdmission {
	if budgetSource == "" {
		budgetSource = contextDebugBudgetSourceDefault
	}
	if budgetTokens <= 0 {
		budgetTokens = contextDebugDefaultBudgetTokens
		budgetSource = contextDebugBudgetSourceDefault
	}

	keptMessages := make([]bool, len(resp.RecentMessages))
	for i := range keptMessages {
		keptMessages[i] = true
	}
	keptCitations := make([]bool, len(resp.Citations))
	for i := range keptCitations {
		keptCitations[i] = true
	}
	keptTools := make([]bool, len(resp.ToolSteps))
	for i := range keptTools {
		keptTools[i] = true
	}

	admission := contextDebugAdmission{
		Policy:        contextDebugAdmissionPolicy,
		BudgetTokens:  budgetTokens,
		BudgetSource:  budgetSource,
		TokensBefore:  resp.TokenEstimate.Total,
		TokensAfter:   resp.TokenEstimate.Total,
		Steps:         []contextDebugAdmissionStep{},
		KeptMessages:  len(resp.RecentMessages),
		KeptCitations: len(resp.Citations),
		KeptToolSteps: len(resp.ToolSteps),
	}

	currentTokens := resp.TokenEstimate.Total
	keptHistoryTokens := resp.TokenEstimate.History
	keptCitationTokens := resp.TokenEstimate.Citations
	keptToolTokens := resp.TokenEstimate.Tool
	fits := currentTokens <= budgetTokens

	if fits {
		admission.Fits = true
		applyAdmissionFlags(resp, keptMessages, keptCitations, keptTools)
		return admission
	}

	// Phase 1: drop oldest history messages except the latest user message and
	// the latest assistant message, which are always retained.
	lastUserIdx := -1
	lastAssistantIdx := -1
	for i := len(resp.RecentMessages) - 1; i >= 0; i-- {
		role := strings.ToLower(strings.TrimSpace(resp.RecentMessages[i].Role))
		if lastUserIdx < 0 && (role == "visitor" || role == "user") {
			lastUserIdx = i
		}
		if lastAssistantIdx < 0 && role == "assistant" {
			lastAssistantIdx = i
		}
		if lastUserIdx >= 0 && lastAssistantIdx >= 0 {
			break
		}
	}
	removedMessages := 0
	for i := range resp.RecentMessages {
		if currentTokens <= budgetTokens {
			break
		}
		if i == lastUserIdx || i == lastAssistantIdx {
			continue
		}
		keptMessages[i] = false
		removedMessages++
		tokens := resp.RecentMessages[i].Tokens
		keptHistoryTokens -= tokens
		if keptHistoryTokens < 0 {
			keptHistoryTokens = 0
		}
		currentTokens = resp.TokenEstimate.System + keptHistoryTokens + keptCitationTokens + keptToolTokens
	}
	if removedMessages > 0 {
		admission.Steps = append(admission.Steps, contextDebugAdmissionStep{
			Action:      contextDebugAdmissionActionDropOldestMessages,
			Removed:     removedMessages,
			TokensAfter: currentTokens,
		})
	}

	// Phase 2: drop lowest-scoring citations first (missing score counts as 0),
	// breaking ties by original order for determinism.
	if currentTokens > budgetTokens && len(resp.Citations) > 0 {
		order := make([]int, len(resp.Citations))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool {
			return resp.Citations[order[a]].Score < resp.Citations[order[b]].Score
		})
		removedCitations := 0
		for _, idx := range order {
			if currentTokens <= budgetTokens {
				break
			}
			keptCitations[idx] = false
			removedCitations++
			keptCitationTokens = estimateCitationsTokens(collectAdmittedCitations(resp.Citations, keptCitations))
			currentTokens = resp.TokenEstimate.System + keptHistoryTokens + keptCitationTokens + keptToolTokens
		}
		if removedCitations > 0 {
			admission.Steps = append(admission.Steps, contextDebugAdmissionStep{
				Action:      contextDebugAdmissionActionDropLowestCitations,
				Removed:     removedCitations,
				TokensAfter: currentTokens,
			})
		}
	}

	// Phase 3: drop oldest tool steps first.
	if currentTokens > budgetTokens && len(resp.ToolSteps) > 0 {
		removedTools := 0
		for idx := range resp.ToolSteps {
			if currentTokens <= budgetTokens {
				break
			}
			keptTools[idx] = false
			removedTools++
			keptToolTokens = estimateToolStepsTokens(collectAdmittedToolSteps(resp.ToolSteps, keptTools))
			currentTokens = resp.TokenEstimate.System + keptHistoryTokens + keptCitationTokens + keptToolTokens
		}
		if removedTools > 0 {
			admission.Steps = append(admission.Steps, contextDebugAdmissionStep{
				Action:      contextDebugAdmissionActionDropOldestToolSteps,
				Removed:     removedTools,
				TokensAfter: currentTokens,
			})
		}
	}

	fits = currentTokens <= budgetTokens
	if !fits {
		admission.Steps = append(admission.Steps, contextDebugAdmissionStep{
			Action:      contextDebugAdmissionActionOverflow,
			Removed:     0,
			TokensAfter: currentTokens,
		})
	}

	admission.TokensAfter = currentTokens
	admission.Fits = fits
	if !fits {
		admission.OverflowTokens = currentTokens - budgetTokens
	}
	admission.KeptMessages, admission.DroppedMessages = countAdmitted(keptMessages)
	admission.KeptCitations, admission.DroppedCitations = countAdmitted(keptCitations)
	admission.KeptToolSteps, admission.DroppedToolSteps = countAdmitted(keptTools)
	admission.DroppedTokens = admission.TokensBefore - currentTokens
	if admission.DroppedTokens < 0 {
		admission.DroppedTokens = 0
	}
	applyAdmissionFlags(resp, keptMessages, keptCitations, keptTools)
	return admission
}

func countAdmitted(flags []bool) (kept, dropped int) {
	for _, ok := range flags {
		if ok {
			kept++
		} else {
			dropped++
		}
	}
	return kept, dropped
}

func applyAdmissionFlags(resp *contextDebugResponse, messages, citations, tools []bool) {
	for i := range resp.RecentMessages {
		resp.RecentMessages[i].Admitted = i >= len(messages) || messages[i]
	}
	for i := range resp.Citations {
		resp.Citations[i].Admitted = i >= len(citations) || citations[i]
	}
	for i := range resp.ToolSteps {
		resp.ToolSteps[i].Admitted = i >= len(tools) || tools[i]
	}
}

func collectAdmittedCitations(items []contextDebugCitation, flags []bool) []contextDebugCitation {
	out := make([]contextDebugCitation, 0, len(items))
	for i, item := range items {
		if i >= len(flags) || flags[i] {
			out = append(out, item)
		}
	}
	return out
}

func collectAdmittedToolSteps(items []contextDebugToolStep, flags []bool) []contextDebugToolStep {
	out := make([]contextDebugToolStep, 0, len(items))
	for i, item := range items {
		if i >= len(flags) || flags[i] {
			out = append(out, item)
		}
	}
	return out
}

func unavailableContextDebugCompaction() contextDebugCompaction {
	return contextDebugCompaction{
		Enabled:            false,
		ThresholdTokens:    contextDebugCompactionThresholdTokens,
		EventRetentionSize: contextDebugCompactionEventRetentionSize,
		Source:             contextDebugCompactionSourceUnavailable,
	}
}

// buildContextDebugCompaction reads the conversation's active ADK session and
// summarizes compaction events. Any missing wiring, session, or read failure
// degrades to an "unavailable" payload instead of failing the endpoint.
func (h *ContextDebugHandler) buildContextDebugCompaction(ctx context.Context, conv sqlc.Conversation) contextDebugCompaction {
	unavailable := unavailableContextDebugCompaction()
	if h == nil || h.sessionSvc == nil {
		return unavailable
	}
	sessionID := strings.TrimSpace(conv.ActiveAdkSessionID)
	if sessionID == "" {
		return unavailable
	}
	buyerExternalID := contextDebugBuyerExternalID(conv)
	userID := adkruntime.ScopedUserID(
		uuid.UUID(conv.WorkspaceID.Bytes),
		uuid.UUID(conv.VisitorID.Bytes),
		buyerExternalID,
	)
	resp, err := h.sessionSvc.Get(ctx, &session.GetRequest{
		AppName:   adkruntime.DefaultAppName,
		UserID:    userID,
		SessionID: sessionID,
	})
	if err != nil || resp == nil || resp.Session == nil {
		return unavailable
	}
	events := collectSessionEvents(resp.Session.Events())
	summary := summarizeADKCompaction(events)
	return contextDebugCompaction{
		Enabled:            true,
		ThresholdTokens:    contextDebugCompactionThresholdTokens,
		EventRetentionSize: contextDebugCompactionEventRetentionSize,
		Source:             contextDebugCompactionSourceADKSession,
		SessionID:          sessionID,
		ADKEventCount:      summary.EventCount,
		CompactionCount:    summary.CompactionCount,
		RetainedEvents:     summary.RetainedEvents,
		LatestCompactedAt:  summary.LatestCompactedAt,
		LatestSummary:      summary.LatestSummary,
	}
}

// contextDebugBuyerExternalID resolves the buyer scope used by ADK sessions.
// Session state is preferred, with verified state as the fallback for older
// conversations that only persisted the verified buyer identity.
func contextDebugBuyerExternalID(conv sqlc.Conversation) string {
	if id := firstStringField(parseJSONObject(conv.SessionState), "buyer_external_id"); id != "" {
		return id
	}
	return firstStringField(parseJSONObject(conv.VerifiedState), "buyer_external_id")
}

func collectSessionEvents(events session.Events) []*session.Event {
	if events == nil {
		return nil
	}
	out := make([]*session.Event, 0, events.Len())
	for i := 0; i < events.Len(); i++ {
		out = append(out, events.At(i))
	}
	return out
}

// summarizeADKCompaction extracts compaction counts, the latest compaction
// timestamp/summary, and how many events remain after the latest compaction.
func summarizeADKCompaction(events []*session.Event) adkCompactionSummary {
	summary := adkCompactionSummary{
		EventCount:     len(events),
		RetainedEvents: len(events),
	}
	lastCompactionIdx := -1
	for i, ev := range events {
		if ev == nil || ev.Actions.Compaction == nil {
			continue
		}
		summary.CompactionCount++
		lastCompactionIdx = i
		if !ev.Timestamp.IsZero() {
			summary.LatestCompactedAt = ev.Timestamp.UTC().Format(time.RFC3339)
		}
		text := strings.TrimSpace(compactedContentText(ev.Actions.Compaction.CompactedContent))
		if text != "" {
			truncated, _ := truncateRunes(text, contextDebugCompactionSummaryMaxRunes)
			summary.LatestSummary = truncated
		} else {
			summary.LatestSummary = ""
		}
	}
	if lastCompactionIdx >= 0 {
		summary.RetainedEvents = len(events) - lastCompactionIdx - 1
	}
	return summary
}

func compactedContentText(content *genai.Content) string {
	if content == nil || len(content.Parts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(content.Parts))
	for _, part := range content.Parts {
		if part == nil || part.Text == "" {
			continue
		}
		parts = append(parts, part.Text)
	}
	return strings.Join(parts, "\n")
}
