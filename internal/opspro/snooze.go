package opspro

import (
	"context"
	"fmt"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxSnoozeMinutes = 14 * 24 * 60 // 14 days

// SnoozeResult returns the updated snooze timestamp (nil when unsnoozed) for a conversation.
type SnoozeResult struct {
	ConversationID string     `json:"conversation_id"`
	SnoozedUntil   *time.Time `json:"snoozed_until"`
	Status         string     `json:"status"`
}

// SnoozeConversation sets or clears (when durationMinutes <= 0) a snooze reminder on convID.
func (s *Service) SnoozeConversation(ctx context.Context, actor auth.Principal, convID uuid.UUID, durationMinutes int) (SnoozeResult, error) {
	if durationMinutes > maxSnoozeMinutes {
		return SnoozeResult{}, apperror.BadRequest("snooze_too_long", "snooze duration cannot exceed 14 days")
	}
	if _, err := s.convSvc.Get(ctx, actor.WorkspaceID, convID); err != nil {
		return SnoozeResult{}, err
	}

	var snoozeTS pgtype.Timestamptz
	var untilPtr *time.Time
	if durationMinutes > 0 {
		until := time.Now().UTC().Add(time.Duration(durationMinutes) * time.Minute)
		snoozeTS = pgtype.Timestamptz{Time: until, Valid: true}
		untilPtr = &until
	}

	updated, err := s.q.SetConversationSnooze(ctx, sqlc.SetConversationSnoozeParams{
		ID:           toPGUUID(convID),
		WorkspaceID:  toPGUUID(actor.WorkspaceID),
		SnoozedUntil: snoozeTS,
	})
	if err != nil {
		return SnoozeResult{}, apperror.Internal("set conversation snooze", err)
	}

	if untilPtr != nil {
		note := fmt.Sprintf("坐席已设置延后提醒（%d 分钟后自动唤起）。", durationMinutes)
		_, _ = s.convSvc.AppendMessage(ctx, actor.WorkspaceID, convID, "operator", actor.SubjectID.String(), note, map[string]any{
			"visibility":    "internal",
			"snoozed_until": untilPtr.Format(time.RFC3339),
		})
	} else {
		_, _ = s.convSvc.AppendMessage(ctx, actor.WorkspaceID, convID, "operator", actor.SubjectID.String(), "坐席已取消本会话的延后提醒。", map[string]any{
			"visibility": "internal",
		})
	}

	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "conversation.snooze", "conversation", convID.String(), map[string]any{
			"duration_minutes": durationMinutes,
			"snoozed_until":    untilPtr,
		})
	}
	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, actor.WorkspaceID, realtime.Event{
			Type:           "CONVERSATION_SNOOZED",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"conversation_id": convID.String(),
				"snoozed_until":   untilPtr,
			},
		})
	}
	return SnoozeResult{
		ConversationID: convID.String(),
		SnoozedUntil:   untilPtr,
		Status:         updated.Status,
	}, nil
}

// WakeDueSnoozedConversations wakes all conversations whose snoozed_until timestamp has elapsed,
// writes an internal reminder note, and pushes CONVERSATION_SNOOZE_DUE to the Desk real-time stream.
func (s *Service) WakeDueSnoozedConversations(ctx context.Context) int {
	rows, err := s.q.WakeDueSnoozedConversations(ctx)
	if err != nil || len(rows) == 0 {
		return 0
	}
	for _, r := range rows {
		wsID := uuid.UUID(r.WorkspaceID.Bytes)
		convID := uuid.UUID(r.ID.Bytes)
		_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "operator", "system", "延后提醒已到期，本会话已重新唤起，请及时跟进处理。", map[string]any{
			"visibility": "internal",
			"event":      "snooze_due",
		})
		if s.broker != nil {
			_ = s.broker.PublishWorkspace(ctx, wsID, realtime.Event{
				Type:           "CONVERSATION_SNOOZE_DUE",
				ConversationID: convID.String(),
				Payload: map[string]any{
					"conversation_id":  convID.String(),
					"status":           r.Status,
					"skill_group_slug": r.SkillGroupSlug,
				},
			})
		}
	}
	return len(rows)
}
