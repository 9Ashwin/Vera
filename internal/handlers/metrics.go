package handlers

import (
	"net/http"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// MetricsHandler exposes workspace-level AI run metrics and recent turn traces for the Operator Desk.
type MetricsHandler struct {
	queries *sqlc.Queries
}

func NewMetricsHandler(queries *sqlc.Queries) *MetricsHandler {
	return &MetricsHandler{queries: queries}
}

func (h *MetricsHandler) GetDeskMetrics(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	wsUUID := pgtype.UUID{Bytes: p.WorkspaceID, Valid: true}

	summary, err := h.queries.GetWorkspaceMetricsSummary(r.Context(), wsUUID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("query metrics summary", err))
		return
	}
	recent, err := h.queries.ListRecentAgentRuns(r.Context(), sqlc.ListRecentAgentRunsParams{
		WorkspaceID: wsUUID,
		Limit:       25,
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list recent agent runs", err))
		return
	}

	var resolutionRate, handoffRate float64
	if summary.TotalRuns > 0 {
		resolutionRate = float64(summary.ResolvedRuns) / float64(summary.TotalRuns)
		handoffRate = float64(summary.HandedOffRuns) / float64(summary.TotalRuns)
	}

	ticketStats, _ := h.queries.CountTicketStats(r.Context(), wsUUID)
	feedbackStats, _ := h.queries.CountFeedbackStats(r.Context(), wsUUID)
	fallbackHits, _ := h.queries.SumFallbackHits(r.Context(), wsUUID)

	var positiveRate float64
	if feedbackStats.TotalFeedback > 0 {
		positiveRate = float64(feedbackStats.PositiveFeedback) / float64(feedbackStats.TotalFeedback)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"total_runs":              summary.TotalRuns,
			"resolved_runs":           summary.ResolvedRuns,
			"handed_off_runs":         summary.HandedOffRuns,
			"awaiting_approval_runs":  summary.AwaitingApprovalRuns,
			"failed_runs":             summary.FailedRuns,
			"resolution_rate":         resolutionRate,
			"handoff_rate":            handoffRate,
			"avg_latency_ms":          summary.AvgLatencyMs,
			"avg_ttft_ms":             summary.AvgTtftMs,
			"p95_ttft_ms":             summary.P95TtftMs,
			"total_prompt_tokens":     summary.TotalPromptTokens,
			"total_completion_tokens": summary.TotalCompletionTokens,
			"total_tool_calls":        summary.TotalToolCalls,
			"fallback_hits":           fallbackHits,
			"feedback_positive_rate":  positiveRate,
		},
		"tickets":     ticketStats,
		"feedback":    feedbackStats,
		"recent_runs": recent,
	})
}
