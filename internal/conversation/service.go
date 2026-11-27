package conversation

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Status represents Conversation ownership state.
type Status string

const (
	StatusAIHandling       Status = "ai_handling"
	StatusAwaitingApproval Status = "awaiting_approval"
	StatusHumanHandling    Status = "human_handling"
	StatusResolved         Status = "resolved"
)

// VerifiedState holds deterministic verified facts attached to a Conversation.
type VerifiedState struct {
	BuyerExternalID  string   `json:"buyer_external_id,omitempty"`
	VerifiedOrderIDs []string `json:"verified_order_ids,omitempty"`
}

// Service manages Conversation lifecycle and durable message storage.
type Service struct {
	queries *sqlc.Queries
}

func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: queries}
}

func (s *Service) Create(ctx context.Context, workspaceID, visitorID uuid.UUID, buyerExternalID string) (sqlc.Conversation, error) {
	vs, _ := json.Marshal(VerifiedState{BuyerExternalID: buyerExternalID})
	conv, err := s.queries.CreateConversation(ctx, sqlc.CreateConversationParams{
		WorkspaceID:   pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:     pgtype.UUID{Bytes: visitorID, Valid: true},
		Status:        string(StatusAIHandling),
		VerifiedState: vs,
		SessionState:  []byte(`{}`),
	})
	if err != nil {
		return sqlc.Conversation{}, apperror.Internal("create conversation", err)
	}
	return conv, nil
}

func (s *Service) Get(ctx context.Context, workspaceID, convID uuid.UUID) (sqlc.Conversation, error) {
	conv, err := s.queries.GetConversationByID(ctx, sqlc.GetConversationByIDParams{
		ID:          pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Conversation{}, apperror.NotFound("conversation_not_found", "conversation not found")
		}
		return sqlc.Conversation{}, apperror.Internal("get conversation", err)
	}
	return conv, nil
}

func (s *Service) ListByVisitor(ctx context.Context, workspaceID, visitorID uuid.UUID, limit int32) ([]sqlc.Conversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.queries.ListConversationsByVisitor(ctx, sqlc.ListConversationsByVisitorParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
		Limit:       limit,
	})
	if err != nil {
		return nil, apperror.Internal("list visitor conversations", err)
	}
	return rows, nil
}

func (s *Service) ListByWorkspace(ctx context.Context, workspaceID uuid.UUID, status string, limit int32) ([]sqlc.ListConversationsByWorkspaceRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.queries.ListConversationsByWorkspace(ctx, sqlc.ListConversationsByWorkspaceParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Column2:     status,
		Limit:       limit,
	})
	if err != nil {
		return nil, apperror.Internal("list workspace conversations", err)
	}
	return rows, nil
}

func (s *Service) UpdateStatus(ctx context.Context, workspaceID, convID uuid.UUID, status Status, assignedOperatorID *uuid.UUID) (sqlc.Conversation, error) {
	var opID pgtype.UUID
	if assignedOperatorID != nil {
		opID = pgtype.UUID{Bytes: *assignedOperatorID, Valid: true}
	}
	conv, err := s.queries.UpdateConversationStatus(ctx, sqlc.UpdateConversationStatusParams{
		ID:                 pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:        pgtype.UUID{Bytes: workspaceID, Valid: true},
		Status:             string(status),
		AssignedOperatorID: opID,
	})
	if err != nil {
		return sqlc.Conversation{}, apperror.Internal("update conversation status", err)
	}
	return conv, nil
}

func (s *Service) UpdateState(ctx context.Context, workspaceID, convID uuid.UUID, verified VerifiedState, sessionState []byte) error {
	vs, err := json.Marshal(verified)
	if err != nil {
		return apperror.Internal("marshal verified state", err)
	}
	if len(sessionState) == 0 {
		sessionState = []byte(`{}`)
	}
	if err := s.queries.UpdateConversationState(ctx, sqlc.UpdateConversationStateParams{
		ID:            pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:   pgtype.UUID{Bytes: workspaceID, Valid: true},
		VerifiedState: vs,
		SessionState:  sessionState,
	}); err != nil {
		return apperror.Internal("update conversation state", err)
	}
	return nil
}

func (s *Service) AppendMessage(ctx context.Context, workspaceID, convID uuid.UUID, role, senderID, content string, metadata map[string]any) (sqlc.Message, error) {
	rawMeta := []byte(`{}`)
	if metadata != nil {
		if b, err := json.Marshal(metadata); err == nil {
			rawMeta = b
		}
	}
	msg, err := s.queries.CreateMessage(ctx, sqlc.CreateMessageParams{
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		Role:           role,
		SenderID:       senderID,
		Content:        content,
		Metadata:       rawMeta,
	})
	if err != nil {
		return sqlc.Message{}, apperror.Internal("append message", err)
	}
	return msg, nil
}

func (s *Service) ListMessages(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Message, error) {
	rows, err := s.queries.ListMessagesByConversation(ctx, sqlc.ListMessagesByConversationParams{
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list messages", err)
	}
	return rows, nil
}

// ParseVerifiedState unmarshals verified_state JSON safely.
func ParseVerifiedState(raw []byte) VerifiedState {
	var vs VerifiedState
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &vs)
	}
	return vs
}
