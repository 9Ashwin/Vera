package evalstudio

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const minABConversationsPerVariant = 3

// OnlineABVariantAssignment carries the sticky prompt A/B assignment for a live conversation.
type OnlineABVariantAssignment struct {
	ExperimentID   string `json:"experiment_id"`
	Variant        string `json:"variant"` // A | B
	PromptOverride string `json:"prompt_override"`
}

// OnlineABVariantStats summarizes live traffic outcomes for one online prompt A/B variant.
type OnlineABVariantStats struct {
	Variant              string  `json:"variant"`
	Conversations        int64   `json:"conversations"`
	HandoffConversations int64   `json:"handoff_conversations"`
	HandoffRate          float64 `json:"handoff_rate"`
	AssistantTurns       int64   `json:"assistant_turns"`
	ThumbsUp             int64   `json:"thumbs_up"`
	ThumbsDown           int64   `json:"thumbs_down"`
	FeedbackVisitors     int64   `json:"feedback_visitors"`
	PositiveFeedbackRate float64 `json:"positive_feedback_rate"`
	AvgQAScore           float64 `json:"avg_qa_score"`
	AvgLatencyMs         float64 `json:"avg_latency_ms"`
}

// OnlineABReport compares live online metrics between Variant A (baseline) and Variant B (candidate).
type OnlineABReport struct {
	ExperimentID         string               `json:"experiment_id"`
	Status               string               `json:"status"`
	VariantA             OnlineABVariantStats `json:"variant_a"`
	VariantB             OnlineABVariantStats `json:"variant_b"`
	RecommendedVariant   string               `json:"recommended_variant"` // A | B | inconclusive
	RecommendationReason string               `json:"recommendation_reason"`
}

// StartPromptOnlineAB enables conversation-sticky 50/50 online A/B traffic for a validated PROMOTE experiment.
func (s *Service) StartPromptOnlineAB(ctx context.Context, workspaceID uuid.UUID, id, _ string) (Experiment, error) {
	if err := s.workspaceExperiment(workspaceID, id); err != nil {
		return Experiment{}, err
	}
	// Ensure existing persisted experiments for the workspace are loaded before uniqueness check.
	_ = s.resolveExperimentManager().List(workspaceID.String())
	exp, err := s.resolveExperimentManager().StartOnlineAB(id)
	if err != nil {
		return Experiment{}, mapExperimentError(err)
	}
	_ = ctx
	return exp, nil
}

// StopPromptOnlineAB halts online A/B traffic for id.
func (s *Service) StopPromptOnlineAB(ctx context.Context, workspaceID uuid.UUID, id, _ string) (Experiment, error) {
	if err := s.workspaceExperiment(workspaceID, id); err != nil {
		return Experiment{}, err
	}
	exp, err := s.resolveExperimentManager().StopOnlineAB(id)
	if err != nil {
		return Experiment{}, mapExperimentError(err)
	}
	_ = ctx
	return exp, nil
}

// ResolveOnlineABPrompt returns the durable conversation-sticky A/B assignment for the workspace's
// currently running prompt experiment (if any).
func (s *Service) ResolveOnlineABPrompt(
	ctx context.Context,
	workspaceID, conversationID, visitorID uuid.UUID,
	explicitHint string,
) (OnlineABVariantAssignment, bool) {
	if s == nil || s.queries == nil || workspaceID == uuid.Nil || conversationID == uuid.Nil {
		return OnlineABVariantAssignment{}, false
	}
	var active *Experiment
	for _, exp := range s.resolveExperimentManager().List(workspaceID.String()) {
		if exp.Status == ExperimentRunningAB {
			e := exp
			active = &e
			break
		}
	}
	if active == nil {
		return OnlineABVariantAssignment{}, false
	}

	variant := ""
	if existing, err := s.queries.GetPromptABAssignment(ctx, sqlc.GetPromptABAssignmentParams{
		ExperimentID:   active.ID,
		ConversationID: toPGUUID(conversationID),
		WorkspaceID:    toPGUUID(workspaceID),
	}); err == nil {
		variant = existing.Variant
	} else if errors.Is(err, pgx.ErrNoRows) {
		chosen := pickDeterministicABVariant(active.ID, conversationID, explicitHint)
		var vPG pgtype.UUID
		if visitorID != uuid.Nil {
			vPG = toPGUUID(visitorID)
		}
		if saved, uErr := s.queries.UpsertPromptABAssignment(ctx, sqlc.UpsertPromptABAssignmentParams{
			ExperimentID:   active.ID,
			ConversationID: toPGUUID(conversationID),
			WorkspaceID:    toPGUUID(workspaceID),
			Variant:        chosen,
			VisitorID:      vPG,
		}); uErr == nil {
			variant = saved.Variant
		} else {
			variant = chosen
		}
	} else {
		return OnlineABVariantAssignment{}, false
	}

	spec := s.resolvePromptOptimizationSpec(active.ID, *active)
	override := spec.baseOverride
	if variant == "B" {
		override = spec.candidateOverride
	}
	return OnlineABVariantAssignment{
		ExperimentID:   active.ID,
		Variant:        variant,
		PromptOverride: override,
	}, true
}

func pickDeterministicABVariant(experimentID string, conversationID uuid.UUID, explicitHint string) string {
	switch strings.ToUpper(strings.TrimSpace(explicitHint)) {
	case "A":
		return "A"
	case "B":
		return "B"
	}
	sum := sha256.Sum256([]byte(experimentID + ":" + conversationID.String()))
	if sum[0]%2 == 0 {
		return "A"
	}
	return "B"
}

// GetPromptOnlineABReport aggregates live online conversation outcomes per variant for id.
func (s *Service) GetPromptOnlineABReport(ctx context.Context, workspaceID uuid.UUID, id string) (OnlineABReport, error) {
	if err := s.workspaceExperiment(workspaceID, id); err != nil {
		return OnlineABReport{}, err
	}
	exp, err := s.resolveExperimentManager().experiment(id)
	if err != nil {
		return OnlineABReport{}, mapExperimentError(err)
	}
	rows, err := s.queries.GetOnlineABVariantAggregates(ctx, sqlc.GetOnlineABVariantAggregatesParams{
		WorkspaceID:  toPGUUID(workspaceID),
		ExperimentID: id,
	})
	if err != nil {
		return OnlineABReport{}, apperror.Internal("aggregate online A/B metrics", err)
	}

	rep := OnlineABReport{
		ExperimentID: exp.ID,
		Status:       string(exp.Status),
		VariantA:     OnlineABVariantStats{Variant: "A"},
		VariantB:     OnlineABVariantStats{Variant: "B"},
	}
	for _, r := range rows {
		stats := OnlineABVariantStats{
			Variant:              r.Variant,
			Conversations:        r.ConversationsCount,
			HandoffConversations: r.HandoffConversations,
			AssistantTurns:       r.AssistantTurns,
			ThumbsUp:             r.ThumbsUp,
			ThumbsDown:           r.ThumbsDown,
			FeedbackVisitors:     r.FeedbackVisitors,
			AvgQAScore:           r.AvgQaScore,
			AvgLatencyMs:         r.AvgLatencyMs,
		}
		if stats.Conversations > 0 {
			stats.HandoffRate = float64(stats.HandoffConversations) / float64(stats.Conversations) * 100
		}
		totalFB := stats.ThumbsUp + stats.ThumbsDown
		if totalFB > 0 {
			stats.PositiveFeedbackRate = float64(stats.ThumbsUp) / float64(totalFB) * 100
		}
		if r.Variant == "B" {
			rep.VariantB = stats
		} else {
			rep.VariantA = stats
		}
	}

	rep.RecommendedVariant, rep.RecommendationReason = recommendOnlineABVariant(rep.VariantA, rep.VariantB)
	return rep, nil
}

func recommendOnlineABVariant(a, b OnlineABVariantStats) (string, string) {
	if a.Conversations < minABConversationsPerVariant || b.Conversations < minABConversationsPerVariant {
		return "inconclusive", fmt.Sprintf("Need at least %d conversations per variant (A=%d, B=%d)", minABConversationsPerVariant, a.Conversations, b.Conversations)
	}
	if b.HandoffRate > a.HandoffRate+10.0 {
		return "A", fmt.Sprintf("Variant B handoff rate (%.1f%%) regressed >10pp vs A (%.1f%%)", b.HandoffRate, a.HandoffRate)
	}
	if b.AvgQAScore > 0 && a.AvgQAScore > 0 && b.AvgQAScore < a.AvgQAScore-3.0 {
		return "A", fmt.Sprintf("Variant B QA score (%.1f) regressed vs A (%.1f)", b.AvgQAScore, a.AvgQAScore)
	}
	if (b.AvgQAScore >= a.AvgQAScore || a.AvgQAScore == 0) && b.HandoffRate <= a.HandoffRate+2.0 && b.ThumbsDown <= a.ThumbsDown {
		return "B", fmt.Sprintf("Variant B held or improved handoff (%.1f%% vs %.1f%%) and quality metrics", b.HandoffRate, a.HandoffRate)
	}
	return "inconclusive", "Online metrics between A and B are mixed; continue collecting traffic"
}
