package ledger

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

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

const defaultApprovalTimeoutMinutes = 60

// ApprovalKind distinguishes Visitor Confirmation vs Operator Approval (per GLOSSARY.md).
type ApprovalKind string

const (
	KindConfirmation ApprovalKind = "confirmation"
	KindApproval     ApprovalKind = "approval"
)

// WriteExecutor executes an approved domain write tool.
type WriteExecutor func(ctx context.Context, toolName, buyerExternalID string, args map[string]any, idempotencyKey string) (any, error)

// TimeoutReader returns the configured approval expiration SLA in minutes for a workspace (0 disables expiration).
type TimeoutReader func(ctx context.Context, workspaceID uuid.UUID) int

// ApprovalEvent carries lifecycle details emitted asynchronously when an operator approval is created or decided.
type ApprovalEvent struct {
	EventType       string // "created" | "decided"
	WorkspaceID     uuid.UUID
	ConversationID  uuid.UUID
	ApprovalID      uuid.UUID
	ToolName        string
	Summary         string
	OrderID         string
	Reason          string
	AmountCNY       float64
	BuyerExternalID string
	Status          string // "pending" | "approved" | "rejected"
	ExecutionStatus string // "" | "succeeded" | "failed" | "uncertain"
	ErrorMessage    string
	ActorName       string
	ActorID         string
	DecisionNote    string
	ExpiresAt       *time.Time
}

// ApprovalNotifier receives asynchronous operator approval events (e.g. for IM group cards).
type ApprovalNotifier func(ctx context.Context, ev ApprovalEvent)

type approvalStore interface {
	CreateApproval(ctx context.Context, arg sqlc.CreateApprovalParams) (sqlc.Approval, error)
	DecideApproval(ctx context.Context, arg sqlc.DecideApprovalParams) (sqlc.Approval, error)
	GetApprovalByID(ctx context.Context, arg sqlc.GetApprovalByIDParams) (sqlc.Approval, error)
	ListApprovalsByWorkspace(ctx context.Context, arg sqlc.ListApprovalsByWorkspaceParams) ([]sqlc.Approval, error)
	ListApprovalsByConversation(ctx context.Context, arg sqlc.ListApprovalsByConversationParams) ([]sqlc.Approval, error)
	GetToolExecutionByIdempotencyKey(ctx context.Context, arg sqlc.GetToolExecutionByIdempotencyKeyParams) (sqlc.ToolExecution, error)
	UpdateApprovalExecution(ctx context.Context, arg sqlc.UpdateApprovalExecutionParams) (sqlc.Approval, error)
	ExpireOverdueApprovals(ctx context.Context) ([]sqlc.ExpireOverdueApprovalsRow, error)
	ResetFailedToolExecution(ctx context.Context, arg sqlc.ResetFailedToolExecutionParams) (int64, error)
}

// ApprovalService coordinates two-tier write-action pausing, SLA timeout expiration, and idempotent execution/retry.
type ApprovalService struct {
	queries       *sqlc.Queries
	store         approvalStore
	ledger        *Service
	convSvc       *conversation.Service
	authSvc       *auth.Service
	executor      WriteExecutor
	broker        *realtime.Broker
	timeoutReader TimeoutReader
	notifierMu    sync.RWMutex
	notifier      ApprovalNotifier

	sweeperMu     sync.Mutex
	sweeperCancel context.CancelFunc
	sweeperWG     sync.WaitGroup
}

// SetBroker attaches the real-time Pub/Sub broker so approval creations and decisions push live SSE updates.
func (s *ApprovalService) SetBroker(b *realtime.Broker) {
	s.broker = b
}

// SetTimeoutReader configures dynamic per-workspace approval expiration SLA lookups.
func (s *ApprovalService) SetTimeoutReader(fn TimeoutReader) {
	s.timeoutReader = fn
}

// SetNotifier registers an asynchronous callback invoked when an operator approval is created or decided.
func (s *ApprovalService) SetNotifier(fn ApprovalNotifier) {
	s.notifierMu.Lock()
	s.notifier = fn
	s.notifierMu.Unlock()
}

func NewApprovalService(
	queries *sqlc.Queries,
	ledgerSvc *Service,
	convSvc *conversation.Service,
	authSvc *auth.Service,
	executor WriteExecutor,
) *ApprovalService {
	var st approvalStore
	if queries != nil {
		st = queries
	}
	return &ApprovalService{
		queries:  queries,
		store:    st,
		ledger:   ledgerSvc,
		convSvc:  convSvc,
		authSvc:  authSvc,
		executor: executor,
	}
}

func newApprovalServiceWithStore(
	store approvalStore,
	ledgerSvc *Service,
	convSvc *conversation.Service,
	authSvc *auth.Service,
	executor WriteExecutor,
) *ApprovalService {
	return &ApprovalService{
		store:    store,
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

	timeoutMinutes := defaultApprovalTimeoutMinutes
	if s.timeoutReader != nil {
		if configured := s.timeoutReader(ctx, workspaceID); configured >= 0 {
			timeoutMinutes = configured
		}
	}
	var expiresAt pgtype.Timestamptz
	if timeoutMinutes > 0 {
		expiresAt = pgtype.Timestamptz{
			Time:  time.Now().UTC().Add(time.Duration(timeoutMinutes) * time.Minute),
			Valid: true,
		}
	}

	rec, err := s.store.CreateApproval(ctx, sqlc.CreateApprovalParams{
		WorkspaceID:       pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID:    pgtype.UUID{Bytes: convID, Valid: true},
		Kind:              string(kind),
		ToolCallID:        toolCallID,
		ToolName:          toolName,
		Arguments:         argsJSON,
		Summary:           summary,
		ContinuationState: contJSON,
		ExpiresAt:         expiresAt,
	})
	if err != nil {
		return sqlc.Approval{}, apperror.Internal("create approval", err)
	}

	if s.convSvc != nil {
		if _, err := s.convSvc.UpdateStatus(ctx, workspaceID, convID, conversation.StatusAwaitingApproval, nil); err != nil {
			return sqlc.Approval{}, err
		}
	}
	if s.broker != nil {
		payload := map[string]any{
			"approval_id": uuid.UUID(rec.ID.Bytes).String(),
			"kind":        string(kind),
			"summary":     summary,
			"status":      "pending",
			"expires_at":  expiresAt.Time,
		}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "APPROVAL_CREATED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{Type: "APPROVAL_CREATED", ConversationID: convID.String(), Payload: payload})
	}
	if kind == KindApproval {
		s.notifyApprovalAsync(buildApprovalEventFromRecord("created", rec, "", "", "pending", "", "", ""))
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

	if s.convSvc != nil {
		conv, err := s.convSvc.Get(ctx, visitor.WorkspaceID, uuid.UUID(rec.ConversationID.Bytes))
		if err != nil {
			return DecisionOutcome{}, err
		}
		if uuid.UUID(conv.VisitorID.Bytes) != visitor.SubjectID {
			return DecisionOutcome{}, apperror.Forbidden("forbidden", "confirmation belongs to another visitor")
		}
	}

	return s.decide(ctx, rec, "visitor", visitor.SubjectID.String(), visitor.SubjectID.String(), approve, note, false)
}

// DecideOperatorApproval allows an Operator to approve or reject a pending Approval (or override a Confirmation).
func (s *ApprovalService) DecideOperatorApproval(ctx context.Context, op auth.Principal, approvalID uuid.UUID, approve bool, note string) (DecisionOutcome, error) {
	rec, err := s.getApproval(ctx, op.WorkspaceID, approvalID)
	if err != nil {
		return DecisionOutcome{}, err
	}
	actorName := cmp.Or(strings.TrimSpace(op.Name), strings.TrimSpace(op.Email), op.SubjectID.String())
	return s.decide(ctx, rec, "operator", op.SubjectID.String(), actorName, approve, note, true)
}

func (s *ApprovalService) decide(
	ctx context.Context,
	rec sqlc.Approval,
	actorType, actorID, actorName string,
	approve bool,
	note string,
	audit bool,
) (DecisionOutcome, error) {
	wsID := uuid.UUID(rec.WorkspaceID.Bytes)
	convID := uuid.UUID(rec.ConversationID.Bytes)
	appID := uuid.UUID(rec.ID.Bytes)

	// If already decided (or expired), return idempotent outcome without re-executing upstream side effects.
	if rec.Status != "pending" {
		if rec.Status == "expired" {
			return DecisionOutcome{}, apperror.Conflict("approval_expired", "approval request has expired")
		}
		var cont struct {
			IdempotencyKey string `json:"idempotency_key"`
		}
		_ = json.Unmarshal(rec.ContinuationState, &cont)
		if rec.Status == "approved" && cont.IdempotencyKey != "" {
			if existing, err := s.store.GetToolExecutionByIdempotencyKey(ctx, sqlc.GetToolExecutionByIdempotencyKeyParams{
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

	decided, err := s.store.DecideApproval(ctx, sqlc.DecideApprovalParams{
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

	if !approve {
		if s.convSvc != nil {
			_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
			_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
				fmt.Sprintf("已取消本次操作（%s）。如需其他帮助请随时告诉我。", rec.Summary), nil)
		}
		s.publishDecision(ctx, wsID, convID, appID, "rejected", "", note, false)
		if decided.Kind == string(KindApproval) {
			s.notifyApprovalAsync(buildApprovalEventFromRecord("decided", decided, actorName, actorID, "rejected", "", "", note))
		}
		return DecisionOutcome{Approval: decided}, nil
	}

	return s.executeApprovalAction(ctx, decided, actorName, note)
}

// RetryExecution re-runs an approved write tool ONLY when its prior execution_status was "failed".
func (s *ApprovalService) RetryExecution(ctx context.Context, op auth.Principal, approvalID uuid.UUID) (DecisionOutcome, error) {
	rec, err := s.getApproval(ctx, op.WorkspaceID, approvalID)
	if err != nil {
		return DecisionOutcome{}, err
	}
	if rec.Status != "approved" || rec.ExecutionStatus != "failed" {
		return DecisionOutcome{}, apperror.Conflict("retry_not_allowed", "only approved requests with failed execution can be retried")
	}

	var args map[string]any
	_ = json.Unmarshal(rec.Arguments, &args)
	var cont struct {
		IdempotencyKey string `json:"idempotency_key"`
	}
	_ = json.Unmarshal(rec.ContinuationState, &cont)

	wsID := uuid.UUID(rec.WorkspaceID.Bytes)
	convID := uuid.UUID(rec.ConversationID.Bytes)
	appID := uuid.UUID(rec.ID.Bytes)

	idempKey := cont.IdempotencyKey
	if idempKey == "" {
		idempKey = BuildIdempotencyKey(convID, rec.ToolName, fmt.Sprint(args["order_id"]))
	}
	if _, err := s.store.ResetFailedToolExecution(ctx, sqlc.ResetFailedToolExecutionParams{
		WorkspaceID:    rec.WorkspaceID,
		IdempotencyKey: idempKey,
	}); err != nil {
		return DecisionOutcome{}, apperror.Internal("reset failed tool execution", err)
	}

	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, wsID, "operator", op.SubjectID.String(), "approval.retry_execution", "approval", appID.String(), map[string]any{
			"conversation_id": convID.String(),
			"tool_name":       rec.ToolName,
		})
	}

	actorName := cmp.Or(strings.TrimSpace(op.Name), strings.TrimSpace(op.Email), op.SubjectID.String())
	return s.executeApprovalAction(ctx, rec, actorName, rec.DecisionNote)
}

func (s *ApprovalService) executeApprovalAction(ctx context.Context, decided sqlc.Approval, actorName, note string) (DecisionOutcome, error) {
	wsID := uuid.UUID(decided.WorkspaceID.Bytes)
	convID := uuid.UUID(decided.ConversationID.Bytes)
	appID := uuid.UUID(decided.ID.Bytes)

	var args map[string]any
	_ = json.Unmarshal(decided.Arguments, &args)
	var cont struct {
		BuyerExternalID string `json:"buyer_external_id"`
		IdempotencyKey  string `json:"idempotency_key"`
	}
	_ = json.Unmarshal(decided.ContinuationState, &cont)

	orderID := fmt.Sprint(args["order_id"])
	idempKey := cont.IdempotencyKey
	if idempKey == "" {
		idempKey = BuildIdempotencyKey(convID, decided.ToolName, orderID)
	}

	resJSON, execErr := s.ledger.ExecuteIdempotent(ctx, WriteRequest{
		WorkspaceID:    wsID,
		ConversationID: convID,
		ToolCallID:     decided.ToolCallID,
		IdempotencyKey: idempKey,
		ToolName:       decided.ToolName,
		Arguments:      args,
	}, func(ctx context.Context) (any, error) {
		if s.executor == nil {
			return nil, fmt.Errorf("no write executor configured for %s", decided.ToolName)
		}
		return s.executor(ctx, decided.ToolName, cont.BuyerExternalID, args, idempKey)
	})

	if execErr != nil {
		uncertain := errors.Is(execErr, ErrUncertainExecution)
		execStatus := "failed"
		if uncertain {
			execStatus = "uncertain"
		}
		if updated, uErr := s.store.UpdateApprovalExecution(ctx, sqlc.UpdateApprovalExecutionParams{
			ID:              decided.ID,
			WorkspaceID:     decided.WorkspaceID,
			ExecutionStatus: execStatus,
			ExecutionError:  execErr.Error(),
		}); uErr == nil {
			decided = updated
		}
		if s.convSvc != nil {
			if uncertain {
				_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusHumanHandling, nil)
				_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
					"退款请求上游响应超时，为避免重复退款已禁止自动重试并转交人工核对单据状态。", map[string]any{"uncertain": true})
			} else {
				_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
				_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
					fmt.Sprintf("操作未能完成：%s", execErr.Error()), nil)
			}
		}
		s.publishDecision(ctx, wsID, convID, appID, "approved", execStatus, note, uncertain)
		if decided.Kind == string(KindApproval) {
			s.notifyApprovalAsync(buildApprovalEventFromRecord("decided", decided, actorName, decided.DecidedByID, "approved", execStatus, execErr.Error(), note))
		}
		return DecisionOutcome{
			Approval:     decided,
			Uncertain:    uncertain,
			ErrorMessage: execErr.Error(),
		}, nil
	}

	if updated, uErr := s.store.UpdateApprovalExecution(ctx, sqlc.UpdateApprovalExecutionParams{
		ID:              decided.ID,
		WorkspaceID:     decided.WorkspaceID,
		ExecutionStatus: "succeeded",
		ExecutionError:  "",
	}); uErr == nil {
		decided = updated
	}

	if s.convSvc != nil {
		_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
		meta := map[string]any{
			"approval_id": appID.String(),
			"tool_name":   decided.ToolName,
		}
		var execMeta any
		if len(resJSON) > 0 && json.Unmarshal(resJSON, &execMeta) == nil {
			meta["execution_result"] = execMeta
		}
		_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
			formatApprovalExecutionReply(decided.ToolName, decided.Summary, resJSON),
			meta)
	}
	s.publishDecision(ctx, wsID, convID, appID, "approved", "succeeded", note, false)
	if decided.Kind == string(KindApproval) {
		s.notifyApprovalAsync(buildApprovalEventFromRecord("decided", decided, actorName, decided.DecidedByID, "approved", "succeeded", "", note))
	}

	return DecisionOutcome{
		Approval:        decided,
		ExecutionResult: resJSON,
	}, nil
}

func (s *ApprovalService) publishDecision(ctx context.Context, wsID, convID, appID uuid.UUID, status, execStatus, note string, uncertain bool) {
	if s.broker == nil {
		return
	}
	payload := map[string]any{
		"approval_id":      appID.String(),
		"status":           status,
		"execution_status": execStatus,
		"note":             note,
		"uncertain":        uncertain,
	}
	_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "APPROVAL_DECIDED", Payload: payload})
	_ = s.broker.PublishWorkspace(ctx, wsID, realtime.Event{Type: "APPROVAL_DECIDED", ConversationID: convID.String(), Payload: payload})
}

// SweepExpiredApprovals expires overdue pending approvals across workspaces and notifies active conversations.
func (s *ApprovalService) SweepExpiredApprovals(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, nil
	}
	rows, err := s.store.ExpireOverdueApprovals(ctx)
	if err != nil {
		return 0, apperror.Internal("expire overdue approvals", err)
	}
	for _, r := range rows {
		wsID := uuid.UUID(r.WorkspaceID.Bytes)
		convID := uuid.UUID(r.ConversationID.Bytes)
		appID := uuid.UUID(r.ID.Bytes)
		if s.convSvc != nil {
			if conv, gErr := s.convSvc.Get(ctx, wsID, convID); gErr == nil && conv.Status == string(conversation.StatusAwaitingApproval) {
				_, _ = s.convSvc.UpdateStatus(ctx, wsID, convID, conversation.StatusAIHandling, nil)
				_, _ = s.convSvc.AppendMessage(ctx, wsID, convID, "assistant", "assistant",
					fmt.Sprintf("该待处理操作（%s）因超时未确认已自动过期失效；如仍需办理，请重新说明或联系人工专员。", r.Summary),
					map[string]any{"approval_id": appID.String(), "expired": true})
			}
		}
		if s.authSvc != nil {
			_ = s.authSvc.RecordAudit(ctx, wsID, "system", "approval-sweeper", "approval.expired", "approval", appID.String(), map[string]any{
				"conversation_id": convID.String(),
				"tool_name":       r.ToolName,
			})
		}
		s.publishDecision(ctx, wsID, convID, appID, "expired", "", "approval_timeout_expired", false)
	}
	return len(rows), nil
}

// StartSweeper launches a background goroutine periodically expiring overdue approvals until StopSweeper or ctx cancellation.
func (s *ApprovalService) StartSweeper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	s.sweeperMu.Lock()
	defer s.sweeperMu.Unlock()
	if s.sweeperCancel != nil {
		return
	}
	sweepCtx, cancel := context.WithCancel(ctx)
	s.sweeperCancel = cancel
	s.sweeperWG.Add(1)
	go func() {
		defer s.sweeperWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-sweepCtx.Done():
				return
			case <-ticker.C:
				if _, err := s.SweepExpiredApprovals(sweepCtx); err != nil && sweepCtx.Err() == nil {
					slog.WarnContext(sweepCtx, "sweep expired approvals failed", "error", err)
				}
			}
		}
	}()
}

// StopSweeper gracefully stops the background approval SLA timeout worker and waits for exit.
func (s *ApprovalService) StopSweeper() {
	s.sweeperMu.Lock()
	cancel := s.sweeperCancel
	s.sweeperCancel = nil
	s.sweeperMu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.sweeperWG.Wait()
}

func (s *ApprovalService) getApproval(ctx context.Context, workspaceID, approvalID uuid.UUID) (sqlc.Approval, error) {
	rec, err := s.store.GetApprovalByID(ctx, sqlc.GetApprovalByIDParams{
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
	rows, err := s.store.ListApprovalsByWorkspace(ctx, sqlc.ListApprovalsByWorkspaceParams{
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
	rows, err := s.store.ListApprovalsByConversation(ctx, sqlc.ListApprovalsByConversationParams{
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list conversation approvals", err)
	}
	return rows, nil
}

func (s *ApprovalService) notifyApprovalAsync(ev ApprovalEvent) {
	s.notifierMu.RLock()
	notifier := s.notifier
	s.notifierMu.RUnlock()
	if notifier == nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("approval notifier panicked", "approval_id", ev.ApprovalID.String(), "panic", r)
			}
		}()
		nCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		notifier(nCtx, ev)
	}()
}

func buildApprovalEventFromRecord(eventType string, rec sqlc.Approval, actorName, actorID, status, execStatus, errMsg, note string) ApprovalEvent {
	var args map[string]any
	_ = json.Unmarshal(rec.Arguments, &args)
	var cont struct {
		BuyerExternalID string `json:"buyer_external_id"`
	}
	_ = json.Unmarshal(rec.ContinuationState, &cont)

	var expiresAt *time.Time
	if rec.ExpiresAt.Valid {
		t := rec.ExpiresAt.Time
		expiresAt = &t
	}
	return ApprovalEvent{
		EventType:       eventType,
		WorkspaceID:     uuid.UUID(rec.WorkspaceID.Bytes),
		ConversationID:  uuid.UUID(rec.ConversationID.Bytes),
		ApprovalID:      uuid.UUID(rec.ID.Bytes),
		ToolName:        rec.ToolName,
		Summary:         rec.Summary,
		OrderID:         stringArg(args, "order_id"),
		Reason:          stringArg(args, "reason"),
		AmountCNY:       floatArg(args, "amount_cny", "amount", "refund_amount"),
		BuyerExternalID: cont.BuyerExternalID,
		Status:          status,
		ExecutionStatus: execStatus,
		ErrorMessage:    errMsg,
		ActorName:       actorName,
		ActorID:         actorID,
		DecisionNote:    note,
		ExpiresAt:       expiresAt,
	}
}

func stringArg(m map[string]any, key string) string {
	if len(m) == 0 {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func floatArg(m map[string]any, keys ...string) float64 {
	if len(m) == 0 {
		return 0
	}
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case float64:
			return n
		case int:
			return float64(n)
		case int64:
			return float64(n)
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
				return f
			}
		}
	}
	return 0
}

func formatApprovalFallback(summary string) string {
	s := strings.TrimSpace(summary)
	if s == "" {
		return "已为您完成处理。"
	}
	return fmt.Sprintf("已为您完成处理（%s）。", s)
}

func formatApprovalExecutionReply(toolName, summary string, resJSON []byte) string {
	if len(resJSON) == 0 {
		return formatApprovalFallback(summary)
	}
	var payload map[string]any
	if err := json.Unmarshal(resJSON, &payload); err != nil || len(payload) == 0 {
		return formatApprovalFallback(summary)
	}

	switch strings.TrimSpace(toolName) {
	case "create_refund":
		return formatRefundReply(payload, summary)
	case "create_return":
		return formatReturnReply(payload, summary)
	case "request_invoice":
		return formatInvoiceReply(payload, summary)
	default:
		return formatApprovalFallback(summary)
	}
}

func formatRefundReply(payload map[string]any, summary string) string {
	orderID := stringArg(payload, "order_id")
	refundID := stringArg(payload, "refund_id")
	amount := floatArg(payload, "amount_cny", "amount", "refund_amount")
	if orderID == "" && refundID == "" && amount <= 0 {
		return formatApprovalFallback(summary)
	}

	var b strings.Builder
	b.WriteString("退款已办理完成")
	if orderID != "" {
		b.WriteString("：订单 ")
		b.WriteString(orderID)
	}
	if refundID != "" {
		b.WriteString("（退款单号 ")
		b.WriteString(refundID)
		b.WriteString("）")
	}
	if amount > 0 {
		fmt.Fprintf(&b, "，共退回 ¥%.2f", amount)
	}

	var parts []string
	var couponRestored bool
	if rawBD, ok := payload["refund_breakdown"].(map[string]any); ok {
		if cash := floatArg(rawBD, "cash_refund_cny"); cash > 0 {
			parts = append(parts, fmt.Sprintf("原路退回 ¥%.2f", cash))
		}
		if bal := floatArg(rawBD, "balance_refund_cny"); bal > 0 {
			parts = append(parts, fmt.Sprintf("账户余额返还 ¥%.2f", bal))
		}
		couponStatus := stringArg(rawBD, "coupon_restore_status")
		couponRestored = couponStatus == "unlocked" || couponStatus == "restored"
	}
	if len(parts) > 0 {
		b.WriteString("（")
		b.WriteString(strings.Join(parts, "、"))
		b.WriteString("）")
	}
	if couponRestored {
		b.WriteString("，优惠券已按规则返还")
	}
	b.WriteString("，预计 1–3 个工作日到账。")
	return b.String()
}

func formatReturnReply(payload map[string]any, summary string) string {
	orderID := stringArg(payload, "order_id")
	returnID := stringArg(payload, "return_id")
	addr := stringArg(payload, "return_address")
	if orderID == "" && returnID == "" {
		return formatApprovalFallback(summary)
	}

	var b strings.Builder
	b.WriteString("退货申请已受理")
	if orderID != "" {
		b.WriteString("：订单 ")
		b.WriteString(orderID)
	}
	if returnID != "" {
		b.WriteString("（退货单号 ")
		b.WriteString(returnID)
		b.WriteString("）")
	}
	if addr != "" {
		b.WriteString("，请将商品寄回：")
		b.WriteString(addr)
	}
	b.WriteString("，仓库验收后将为您安排退款。")
	return b.String()
}

func formatInvoiceReply(payload map[string]any, summary string) string {
	orderID := stringArg(payload, "order_id")
	invID := stringArg(payload, "invoice_id")
	title := stringArg(payload, "title")
	amount := floatArg(payload, "amount_cny")
	email := stringArg(payload, "email")
	status := stringArg(payload, "status")
	if orderID == "" && invID == "" && title == "" {
		return formatApprovalFallback(summary)
	}

	var b strings.Builder
	if strings.EqualFold(status, "issued") {
		b.WriteString("电子发票已开具完成")
	} else {
		b.WriteString("电子发票申请已受理")
	}
	if orderID != "" {
		b.WriteString("：订单 ")
		b.WriteString(orderID)
	}
	if invID != "" {
		b.WriteString("（发票单号 ")
		b.WriteString(invID)
		b.WriteString("）")
	}
	if title != "" {
		b.WriteString("，抬头：")
		b.WriteString(title)
	}
	if amount > 0 {
		fmt.Fprintf(&b, "，开票金额 ¥%.2f", amount)
	}
	if email != "" {
		b.WriteString("，将发送至 ")
		b.WriteString(email)
	}
	b.WriteString("。")
	return b.String()
}
