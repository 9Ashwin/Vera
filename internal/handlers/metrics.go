package handlers

import (
	"net/http"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/evalstudio"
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
	todayUsage, _ := h.queries.GetWorkspaceTodayUsage(r.Context(), wsUUID)
	csatSummary, _ := h.queries.GetWorkspaceCSATSummary(r.Context(), wsUUID)
	recentCSAT, _ := h.queries.ListRecentCSATSurveys(r.Context(), sqlc.ListRecentCSATSurveysParams{
		WorkspaceID: wsUUID,
		Limit:       20,
	})
	if recentCSAT == nil {
		recentCSAT = []sqlc.CsatSurvey{}
	}

	var positiveRate, cacheHitRate, csatResponseRate, csatPositiveRate float64
	if feedbackStats.TotalFeedback > 0 {
		positiveRate = float64(feedbackStats.PositiveFeedback) / float64(feedbackStats.TotalFeedback)
	}
	if summary.TotalRuns > 0 {
		cacheHitRate = float64(summary.CacheHits) / float64(summary.TotalRuns)
	}
	if csatSummary.TotalInvited > 0 {
		csatResponseRate = float64(csatSummary.TotalSubmitted) / float64(csatSummary.TotalInvited)
	}
	if csatSummary.TotalSubmitted > 0 {
		csatPositiveRate = float64(csatSummary.Score4+csatSummary.Score5) / float64(csatSummary.TotalSubmitted)
	}

	if recent == nil {
		recent = []sqlc.ListRecentAgentRunsRow{}
	}
	turnSamples := make([]evalstudio.ServiceTurnSample, 0, len(recent))
	for _, r := range recent {
		turnSamples = append(turnSamples, evalstudio.ServiceTurnSample{
			ResolvedFirstContact: r.Outcome == "resolved",
			Escalated:            r.Outcome == "handed_off",
			ToolCalls:            int(r.ToolCalls),
			LatencyMs:            r.LatencyMs,
		})
	}
	wowKPIs := evalstudio.ComputeWOWServiceMetrics(turnSamples)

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
			"total_cost_usd":          summary.TotalCostUsd,
			"today_tokens":            todayUsage.TodayTokens,
			"today_cost_usd":          todayUsage.TodayCostUsd,
			"today_runs":              todayUsage.TodayRuns,
			"today_cache_hits":        todayUsage.TodayCacheHits,
			"cache_hits":              summary.CacheHits,
			"cache_hit_rate":          cacheHitRate,
		},
		"csat": map[string]any{
			"invited":       csatSummary.TotalInvited,
			"submitted":     csatSummary.TotalSubmitted,
			"response_rate": csatResponseRate,
			"avg_score":     csatSummary.AvgScore,
			"positive_rate": csatPositiveRate,
			"distribution": map[string]int64{
				"1": csatSummary.Score1,
				"2": csatSummary.Score2,
				"3": csatSummary.Score3,
				"4": csatSummary.Score4,
				"5": csatSummary.Score5,
			},
			"recent": recentCSAT,
		},
		"tickets":     ticketStats,
		"feedback":    feedbackStats,
		"recent_runs": recent,
		"wow_kpis":    wowKPIs,
	})
}
