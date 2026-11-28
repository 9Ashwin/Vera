package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// AutonomousRefundLimitCNY is the ceiling for Visitor self-Confirmation; amounts above require Operator Approval.
const AutonomousRefundLimitCNY = 500.0

// ApprovalKind distinguishes Visitor Confirmation vs Operator Approval (per GLOSSARY.md).
type ApprovalKind string

const (
	KindConfirmation ApprovalKind = "confirmation"
	KindApproval     ApprovalKind = "approval"
)

// WriteExecutor executes an approved domain write tool.
type WriteExecutor func(ctx context.Context, toolName, buyerExternalID string, args map[string]any, idempotencyKey string) (any, error)

// ApprovalService coordinates two-tier write-action pausing and idempotent execution upon decision.
type ApprovalService struct {
	queries  *sqlc.Queries
	ledger   *Service
	convSvc  *conversation.Service
	authSvc  *auth.Service
	executor WriteExecutor
	broker   *realtime.Broker
}

// SetBroker attaches the real-time Pub/Sub broker so approval creations and decisions push live SSE updates.
func (s *ApprovalService) SetBroker(b *realtime.Broker) {
	s.broker = b
}

func NewApprovalService(
	queries *sqlc.Queries,
	ledgerSvc *Service,
	convSvc *conversation.Service,
	authSvc *auth.Service,
	executor WriteExecutor,
) *ApprovalService {
	return &ApprovalService{
		queries:  queries,
		ledger:   ledgerSvc,
		convSvc:  convSvc,
		authSvc:  authSvc,
		executor: executor,
	}
}

// RequestApproval persists a pending Confirmation or Approval and transitions the Conversation to awaiting_approval.
func (s *ApprovalService) RequestApproval(
	ctx context.Context,
	workspaceID, convID uuid.UUID,
	kind ApprovalKind,
	toolCallID, toolName, summary string,
	args map[string]any,
	buyerExternalID string,
) (sqlc.Approval, error) {
	argsJSON, _ := json.Marshal(args)
	contJSON, _ := json.Marshal(map[string]any{
		"buyer_external_id": buyerExternalID,
		"idempotency_key":   BuildIdempotencyKey(convID, toolName, fmt.Sprint(args["order_id"])),
	})

	rec, err := s.queries.CreateApproval(ctx, sqlc.CreateApprovalParams{
		WorkspaceID:       pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID:    pgtype.UUID{Bytes: convID, Valid: true},
		Kind:              string(kind),
		ToolCallID:        toolCallID,
		ToolName:          toolName,
		Arguments:         argsJSON,
		Summary:           summary,
		ContinuationState: contJSON,
	})
	if err != nil {
		return sqlc.Approval{}, apperror.Internal("create approval", err)
	}

	if _, err := s.convSvc.UpdateStatus(ctx, workspaceID, convID, conversation.StatusAwaitingApproval, nil); err != nil {
		return sqlc.Approval{}, err
	}
	if s.broker != nil {
		payload := map[string]any{
			"approval_id": uuid.UUID(rec.ID.Bytes).String(),
			"kind":        string(kind),
			"summary":     summary,
			"status":      "pending",
		}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "APPROVAL_CREATED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{Type: "APPROVAL_CREATED", ConversationID: convID.String(), Payload: payload})
	}
	return rec, nil
}

// DecisionOutcome summarizes the result of deciding a pending Confirmation or Approval.
type DecisionOutcome struct {
	Approval        sqlc.Approval   `json:"approval"`
	ExecutionResult json.RawMessage `json:"execution_result,omitempty"`
	Uncertain       bool            `json:"uncertain,omitzero"`
	ErrorMessage    string          `json:"error_message,omitempty"`
}

// DecideVisitorConfirmation allows a Visitor to confirm or reject a pending within-limit Confirmation.
func (s *ApprovalService) DecideVisitorConfirmation(ctx context.Context, visitor auth.Principal, approvalID uuid.UUID, approve bool, note string) (DecisionOutcome, error) {
	rec, err := s.getApproval(ctx, visitor.WorkspaceID, approvalID)
	if err != nil {
		return DecisionOutcome{}, err
	}
	if rec.Kind != string(KindConfirmation) {
		return DecisionOutcome{}, apperror.Forbidden("operator_approval_required", "this action exceeds autonomous limits and requires Operator Approval")
	}

	conv, err := s.convSvc.Get(ctx, visitor.WorkspaceID, uuid.UUID(rec.ConversationID.Bytes))
	if err != nil {
		return DecisionOutcome{}, err
	}
	if uuid.UUID(conv.VisitorID.Bytes) != visitor.SubjectID {
		return DecisionOutcome{}, apperror.Forbidden("forbidden", "confirmation belongs to another visitor")
	}

	return s.decide(ctx, rec, "visitor", visitor.SubjectID.String(), approve, note, false)
}

// DecideOperatorApproval allows an Operator to approve or reject a pending Approval (or override a Confirmation).
func (s *ApprovalService) DecideOperatorApproval(ctx context.Context, op auth.Principal, approvalID uuid.UUID, approve bool, note string) (DecisionOutcome, error) {
	rec, err := s.getApproval(ctx, op.WorkspaceID, approvalID)
	if err != nil {
		return DecisionOutcome{}, err
	}
	return s.decide(ctx, rec, "operator", op.SubjectID.String(), approve, note, true)
}

func (s *ApprovalService) decide(
	ctx context.Context,
	rec sqlc.Approval,
	actorType, actorID string,
	approve bool,
	note string,
	audit bool,
) (DecisionOutcome, error) {
	wsID := uuid.UUID(rec.WorkspaceID.Bytes)
	convID := uuid.UUID(rec.ConversationID.Bytes)
	appID := uuid.UUID(rec.ID.Bytes)

	// If already decided, return idempotent outcome without re-executing upstream side effects.
	if rec.Status != "pending" {
		var cont struct {
			IdempotencyKey string `json:"idempotency_key"`
		}
		_ = json.Unmarshal(rec.ContinuationState, &cont)
		if rec.Status == "approved" && cont.IdempotencyKey != "" {
			if existing, err := s.queries.GetToolExecutionByIdempotencyKey(ctx, sqlc.GetToolExecutionByIdempotencyKeyParams{
				WorkspaceID:    rec.WorkspaceID,
				IdempotencyKey: cont.IdempotencyKey,
			}); err == nil {
				return DecisionOutcome{
					Approval:        rec,
					ExecutionResult: json.RawMessage(existing.Result),
					Uncertain:       existing.Status == "uncertain",
					ErrorMessage:    existing.ErrorMessage,
				}, nil
			}
		}
		return DecisionOutcome{Approval: rec}, nil
	}

	targetStatus := "rejected"
	if approve {
		targetStatus = "approved"
	}

	decided, err := s.queries.DecideApproval(ctx, sqlc.DecideApprovalParams{
		ID:            rec.ID,
		WorkspaceID:   rec.WorkspaceID,
		Status:        targetStatus,
		DecidedByType: actorType,
		DecidedByID:   actorID,
		DecisionNote:  note,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DecisionOutcome{}, apperror.Conflict("already_decided", "approval has already been decided")
		}
		return DecisionOutcome{}, apperror.Internal("decide approval", err)
	}

	if audit && s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, wsID, actorType, actorID, "approval."+targetStatus, "approval", appID.String(), map[string]any{
			"conversation_id": convID.String(),
			"tool_name":       rec.ToolName,
			"note":            note,
		})
	}

	publishDecision := func(status string, uncertain bool) {
		if s.broker == nil {
			return
		}
		payload := map[string]any{
			"approval_id": appID.String(),
			"status":      status,
			"note":        note,
			"uncertain":   uncertain,
		}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "APPROVAL_DECIDED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, wsID, realtime.Event{Type: "APPROVAL_DECIDED", ConversationID: convID.String(), Payload: payload})
	}

	if !approve {
		_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
		_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
			fmt.Sprintf("已取消本次操作（%s）。如需其他帮助请随时告诉我。", rec.Summary), nil)
		publishDecision("rejected", false)
		return DecisionOutcome{Approval: decided}, nil
	}

	// Execute state-changing tool through the idempotency ledger.
	var args map[string]any
	_ = json.Unmarshal(rec.Arguments, &args)
	var cont struct {
		BuyerExternalID string `json:"buyer_external_id"`
		IdempotencyKey  string `json:"idempotency_key"`
	}
	_ = json.Unmarshal(rec.ContinuationState, &cont)

	orderID := fmt.Sprint(args["order_id"])
	idempKey := cont.IdempotencyKey
	if idempKey == "" {
		idempKey = BuildIdempotencyKey(convID, rec.ToolName, orderID)
	}

	resJSON, execErr := s.ledger.ExecuteIdempotent(ctx, WriteRequest{
		WorkspaceID:    wsID,
		ConversationID: convID,
		ToolCallID:     rec.ToolCallID,
		IdempotencyKey: idempKey,
		ToolName:       rec.ToolName,
		Arguments:      args,
	}, func(ctx context.Context) (any, error) {
		if s.executor == nil {
			return nil, fmt.Errorf("no write executor configured for %s", rec.ToolName)
		}
		return s.executor(ctx, rec.ToolName, cont.BuyerExternalID, args, idempKey)
	})

	if execErr != nil {
		uncertain := errors.Is(execErr, ErrUncertainExecution)
		if uncertain {
			_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusHumanHandling, nil)
			_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
				"退款请求上游响应超时，为避免重复退款已禁止自动重试并转交人工核对单据状态。", map[string]any{"uncertain": true})
		} else {
			_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
			_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
				fmt.Sprintf("操作未能完成：%s", execErr.Error()), nil)
		}
		publishDecision("approved", uncertain)
		return DecisionOutcome{
			Approval:     decided,
			Uncertain:    uncertain,
			ErrorMessage: execErr.Error(),
		}, nil
	}

	_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
	_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
		fmt.Sprintf("已为您完成处理（%s）。执行结果：%s", rec.Summary, string(resJSON)),
		map[string]any{"approval_id": appID.String(), "tool_name": rec.ToolName})
	publishDecision("approved", false)

	return DecisionOutcome{
		Approval:        decided,
		ExecutionResult: resJSON,
	}, nil
}

func (s *ApprovalService) getApproval(ctx context.Context, workspaceID, approvalID uuid.UUID) (sqlc.Approval, error) {
	rec, err := s.queries.GetApprovalByID(ctx, sqlc.GetApprovalByIDParams{
		ID:          pgtype.UUID{Bytes: approvalID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Approval{}, apperror.NotFound("approval_not_found", "approval not found")
		}
		return sqlc.Approval{}, apperror.Internal("get approval", err)
	}
	return rec, nil
}

func (s *ApprovalService) ListByWorkspace(ctx context.Context, workspaceID uuid.UUID, status string, limit int32) ([]sqlc.Approval, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.queries.ListApprovalsByWorkspace(ctx, sqlc.ListApprovalsByWorkspaceParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Column2:     status,
		Limit:       limit,
	})
	if err != nil {
		return nil, apperror.Internal("list approvals", err)
	}
	return rows, nil
}

func (s *ApprovalService) ListByConversation(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Approval, error) {
	rows, err := s.queries.ListApprovalsByConversation(ctx, sqlc.ListApprovalsByConversationParams{
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list conversation approvals", err)
	}
	return rows, nil
}
