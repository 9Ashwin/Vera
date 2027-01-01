package handlers

import (
	"context"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

const (
	contextDebugCompactionThresholdTokens    = 6000
	contextDebugCompactionEventRetentionSize = 10
	contextDebugCompactionSummaryMaxRunes    = 800

	contextDebugCompactionSourceADKSession  = "adk_session"
	contextDebugCompactionSourceUnavailable = "unavailable"
)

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
