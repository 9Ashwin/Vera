package handoff

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Explicit human-request triggers honored immediately on the first ask (avoiding the retry trap).
var humanTriggerPhrases = []string{
	"转人工",
	"人工客服",
	"找人工",
	"找客服",
	"接人工",
	"要人工",
	"human agent",
	"talk to a human",
	"speak to a human",
	"speak to an agent",
}

// IsExplicitHumanRequest checks whether text explicitly asks for a human Operator.
func IsExplicitHumanRequest(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, phrase := range humanTriggerPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// EscalateInput carries structured fields for creating a Handoff Package.
type EscalateInput struct {
	WorkspaceID       uuid.UUID
	ConversationID    uuid.UUID
	Reason            string
	Intent            string
	VerifiedEntities  map[string]any
	ActionsTaken      []string
	SuggestedNextStep string
}

// Service manages deterministic handoff, Handoff Packages, live Operator takeover, and return-to-AI.
type Service struct {
	queries         *sqlc.Queries
	convSvc         *conversation.Service
	authSvc         *auth.Service
	broker          *realtime.Broker
	fenceSvc        *runtimefence.Service
	adkSessionSvc   *adkruntime.PGSessionService
	onEscalate      func(ctx context.Context, workspaceID, convID uuid.UUID, hintText string)
	onResolve       func(workspaceID, convID uuid.UUID)
	onSlotFreed     func(workspaceID uuid.UUID)
	onOperatorReply func(ctx context.Context, workspaceID, convID uuid.UUID, operatorName, content string)
}

// SetFenceService wires runtime persistence fence tombstoning on handoff escalation and operator claim.
func (s *Service) SetFenceService(svc *runtimefence.Service) {
	s.fenceSvc = svc
}

// SetADKSessionService wires PGSessionService so public operator replies are mirrored into the active ADK session.
func (s *Service) SetADKSessionService(svc *adkruntime.PGSessionService) {
	s.adkSessionSvc = svc
}

func (s *Service) tombstoneFence(ctx context.Context, workspaceID, convID uuid.UUID, reason string) {
	if s.fenceSvc == nil {
		return
	}
	if err := s.fenceSvc.Tombstone(
		ctx,
		pgtype.UUID{Bytes: workspaceID, Valid: true},
		pgtype.UUID{Bytes: convID, Valid: true},
	); err != nil {
		slog.Warn("tombstone runtime fence failed",
			"reason", reason,
			"workspace_id", workspaceID,
			"conversation_id", convID,
			"error", err,
		)
	}
}

// SetLifecycleHooks registers optional callbacks for skill-group routing on Escalate and online Auto-QA on Resolve.
func (s *Service) SetLifecycleHooks(
	onEscalate func(ctx context.Context, workspaceID, convID uuid.UUID, hintText string),
	onResolve func(workspaceID, convID uuid.UUID),
) {
	s.onEscalate = onEscalate
	s.onResolve = onResolve
}

// SetSlotFreedHook registers a callback invoked whenever an operator frees a human-handling slot (Resolve or ReturnToAI).
func (s *Service) SetSlotFreedHook(fn func(workspaceID uuid.UUID)) {
	s.onSlotFreed = fn
}

// SetOperatorReplyHook registers a callback invoked when an operator posts a public reply.
func (s *Service) SetOperatorReplyHook(fn func(ctx context.Context, workspaceID, convID uuid.UUID, operatorName, content string)) {
	s.onOperatorReply = fn
}

func NewService(queries *sqlc.Queries, convSvc *conversation.Service, authSvc *auth.Service, broker *realtime.Broker) *Service {
	return &Service{
		queries: queries,
		convSvc: convSvc,
		authSvc: authSvc,
		broker:  broker,
	}
}

// Escalate creates a Handoff Package, switches Conversation ownership to human_handling, and notifies both ends.
func (s *Service) Escalate(ctx context.Context, in EscalateInput) (sqlc.HandoffPackage, error) {
	entitiesJSON, _ := json.Marshal(in.VerifiedEntities)
	if len(entitiesJSON) == 0 || string(entitiesJSON) == "null" {
		entitiesJSON = []byte(`{}`)
	}
	actionsJSON, _ := json.Marshal(in.ActionsTaken)
	if len(actionsJSON) == 0 || string(actionsJSON) == "null" {
		actionsJSON = []byte(`[]`)
	}
	if in.Reason == "" {
		in.Reason = "visitor_requested_human"
	}
	if in.SuggestedNextStep == "" {
		in.SuggestedNextStep = "请人工坐席查看上下文并直接回复访客。"
	}

	pkg, err := s.queries.CreateHandoffPackage(ctx, sqlc.CreateHandoffPackageParams{
		WorkspaceID:       pgtype.UUID{Bytes: in.WorkspaceID, Valid: true},
		ConversationID:    pgtype.UUID{Bytes: in.ConversationID, Valid: true},
		Reason:            in.Reason,
		Intent:            in.Intent,
		VerifiedEntities:  entitiesJSON,
		ActionsTaken:      actionsJSON,
		SuggestedNextStep: in.SuggestedNextStep,
	})
	if err != nil {
		return sqlc.HandoffPackage{}, apperror.Internal("create handoff package", err)
	}

	if _, err := s.convSvc.UpdateStatus(ctx, in.WorkspaceID, in.ConversationID, conversation.StatusHumanHandling, nil); err != nil {
		return sqlc.HandoffPackage{}, err
	}
	if _, inActiveFence := runtimefence.FromContext(ctx); !inActiveFence {
		s.tombstoneFence(ctx, in.WorkspaceID, in.ConversationID, "escalate")
	}
	if s.onEscalate != nil {
		s.onEscalate(ctx, in.WorkspaceID, in.ConversationID, in.Intent+" "+in.Reason)
	}

	notice := "已为您转接人工坐席，并同步了本次对话上下文摘要，请稍候。"
	_, _ = s.convSvc.AppendMessage(ctx, in.WorkspaceID, in.ConversationID, "system", "system", notice, map[string]any{
		"handoff_package_id": uuid.UUID(pkg.ID.Bytes).String(),
		"reason":             in.Reason,
	})

	evtPayload := map[string]any{
		"handoff_package_id":  uuid.UUID(pkg.ID.Bytes).String(),
		"conversation_id":     in.ConversationID.String(),
		"reason":              in.Reason,
		"intent":              in.Intent,
		"suggested_next_step": in.SuggestedNextStep,
		"status":              string(conversation.StatusHumanHandling),
	}
	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, in.WorkspaceID, realtime.Event{
			Type:           "HANDOFF_CREATED",
			ConversationID: in.ConversationID.String(),
			Payload:        evtPayload,
		})
		_ = s.broker.PublishConversation(ctx, in.ConversationID, realtime.Event{
			Type:    "STATUS_CHANGED",
			Payload: evtPayload,
		})
	}

	return pkg, nil
}

type escalateToolInput struct {
	Reason            string         `json:"reason" jsonschema:"Short machine-readable reason such as policy_exception, repeated_failure, or visitor_request"`
	Intent            string         `json:"intent" jsonschema:"Concise summary of what the Visitor is trying to accomplish"`
	ActionsTaken      []string       `json:"actions_taken" jsonschema:"List of tools or checks already completed"`
	VerifiedEntities  map[string]any `json:"verified_entities,omitempty" jsonschema:"Optional key-value facts such as order_id or tracking_no"`
	SuggestedNextStep string         `json:"suggested_next_step" jsonschema:"Recommended action for the human Operator"`
}

func (in *escalateToolInput) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*in = escalateToolInput{}
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*in = escalateToolInput{}
	if v, ok := raw["reason"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil {
			in.Reason = s
		}
	}
	if v, ok := raw["intent"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil {
			in.Intent = s
		}
	}
	if v, ok := raw["suggested_next_step"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil {
			in.SuggestedNextStep = s
		}
	}
	if v, ok := raw["actions_taken"]; ok {
		var list []string
		if json.Unmarshal(v, &list) == nil {
			in.ActionsTaken = list
		} else {
			var single string
			if json.Unmarshal(v, &single) == nil {
				if s := strings.TrimSpace(single); s != "" {
					in.ActionsTaken = []string{s}
				}
			} else {
				var anyList []any
				if json.Unmarshal(v, &anyList) == nil {
					for _, item := range anyList {
						if item == nil {
							continue
						}
						if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
							in.ActionsTaken = append(in.ActionsTaken, s)
						}
					}
				}
			}
		}
	}
	if v, ok := raw["verified_entities"]; ok {
		var obj map[string]any
		if json.Unmarshal(v, &obj) == nil {
			in.VerifiedEntities = obj
		} else {
			var single string
			if json.Unmarshal(v, &single) == nil {
				if s := strings.TrimSpace(single); s != "" {
					in.VerifiedEntities = map[string]any{"detail": s}
				}
			}
		}
	}
	return nil
}

// RegisterTool registers the escalate_to_human tool. Termination via SkipSummarization
// is handled centrally by adkruntime.BuildSupportAgent's AfterToolCallback.
func RegisterTool(engine *assistant.Engine, svc *Service) {
	escalateTool := assistant.MustNewTool(
		"escalate_to_human",
		"Transfer the Conversation to a human Operator with a structured Handoff Package when the Visitor requests human support, hits a policy exception, or cannot be resolved autonomously.",
		func(ctx context.Context, in escalateToolInput) (map[string]any, error) {
			tc, ok := assistant.TurnContextFrom(ctx)
			if !ok {
				return nil, errors.New("missing turn context")
			}
			verified := make(map[string]any, len(in.VerifiedEntities)+1)
			for k, v := range in.VerifiedEntities {
				if strings.TrimSpace(k) != "" {
					verified[k] = v
				}
			}
			verified["buyer_external_id"] = tc.BuyerExternalID
			pkg, err := svc.Escalate(ctx, EscalateInput{
				WorkspaceID:       tc.WorkspaceID,
				ConversationID:    tc.ConversationID,
				Reason:            in.Reason,
				Intent:            in.Intent,
				VerifiedEntities:  verified,
				ActionsTaken:      in.ActionsTaken,
				SuggestedNextStep: in.SuggestedNextStep,
			})
			if err != nil {
				return nil, err
			}
			pkgID := uuid.UUID(pkg.ID.Bytes).String()
			if tc.SetOutcome != nil {
				tc.SetOutcome("handed_off")
			}
			if tc.EmitCustom != nil {
				tc.EmitCustom("HANDOFF_CREATED", map[string]any{
					"handoff_package_id":  pkgID,
					"reason":              pkg.Reason,
					"intent":              pkg.Intent,
					"suggested_next_step": pkg.SuggestedNextStep,
				})
			}
			return map[string]any{
				"status":             "handed_off",
				"handoff_package_id": pkgID,
			}, nil
		},
	)

	engine.RegisterTool(escalateTool)
}

// Claim assigns a Conversation to the calling Operator and switches it to human_handling.
func (s *Service) Claim(ctx context.Context, op auth.Principal, convID uuid.UUID) (sqlc.Conversation, error) {
	existing, err := s.convSvc.Get(ctx, op.WorkspaceID, convID)
	if err != nil {
		return sqlc.Conversation{}, err
	}
	opID := op.SubjectID
	opName := strings.TrimSpace(op.Name)
	if opName == "" {
		opName = "人工坐席"
	}
	alreadyClaimedBySelf := existing.Status == string(conversation.StatusHumanHandling) &&
		existing.AssignedOperatorID.Valid &&
		uuid.UUID(existing.AssignedOperatorID.Bytes) == opID

	conv, err := s.convSvc.UpdateStatus(ctx, op.WorkspaceID, convID, conversation.StatusHumanHandling, &opID)
	if err != nil {
		return sqlc.Conversation{}, err
	}
	s.tombstoneFence(ctx, op.WorkspaceID, convID, "claim")
	_ = s.queries.UpdateHandoffPackageStatus(ctx, sqlc.UpdateHandoffPackageStatusParams{
		WorkspaceID:    pgtype.UUID{Bytes: op.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		Status:         "claimed",
		ClaimedBy:      pgtype.UUID{Bytes: opID, Valid: true},
	})
	if !alreadyClaimedBySelf {
		_, _ = s.convSvc.AppendMessage(ctx, op.WorkspaceID, convID, "system", "system",
			fmt.Sprintf("专属人工坐席 %s 已接入，正在为您服务。", opName),
			map[string]any{"event": "operator_claimed", "operator_name": opName})
	}
	_ = s.authSvc.RecordAudit(ctx, op.WorkspaceID, "operator", opID.String(), "conversation.claim", "conversation", convID.String(), map[string]any{"operator_name": opName})

	if s.broker != nil {
		payload := map[string]any{"status": string(conversation.StatusHumanHandling), "operator_id": opID.String(), "operator_name": opName}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "STATUS_CHANGED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, op.WorkspaceID, realtime.Event{Type: "STATUS_CHANGED", ConversationID: convID.String(), Payload: payload})
	}
	return conv, nil
}

// ReplyAttachment represents an image attached to an Operator reply.
type ReplyAttachment struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	URL          string `json:"url"`
	AnalysisText string `json:"analysis_text,omitempty"`
}

// SendOperatorReply persists a public Operator reply and broadcasts it to both Workspace and Visitor streams.
func (s *Service) SendOperatorReply(ctx context.Context, op auth.Principal, convID uuid.UUID, content string) (sqlc.Message, error) {
	return s.SendOperatorReplyWithAttachments(ctx, op, convID, content, nil)
}

// SendOperatorReplyWithAttachments persists a public Operator reply with optional image attachments.
func (s *Service) SendOperatorReplyWithAttachments(ctx context.Context, op auth.Principal, convID uuid.UUID, content string, attachments []ReplyAttachment) (sqlc.Message, error) {
	content = strings.TrimSpace(content)
	if content == "" && len(attachments) == 0 {
		return sqlc.Message{}, apperror.BadRequest("empty_message", "reply content is required")
	}
	if s.convSvc == nil {
		return sqlc.Message{}, apperror.Internal("conversation service unavailable", nil)
	}
	existing, err := s.convSvc.Get(ctx, op.WorkspaceID, convID)
	if err != nil {
		return sqlc.Message{}, err
	}

	opName := strings.TrimSpace(op.Name)
	if opName == "" {
		opName = "人工坐席"
	}

	// Auto-claim unassigned or AI-handled conversations when an Operator sends a reply,
	// so the Visitor immediately transitions from "排队中" to "人工坐席接待中".
	if !existing.AssignedOperatorID.Valid || existing.Status != string(conversation.StatusHumanHandling) {
		opID := op.SubjectID
		if _, err := s.convSvc.UpdateStatus(ctx, op.WorkspaceID, convID, conversation.StatusHumanHandling, &opID); err == nil {
			s.tombstoneFence(ctx, op.WorkspaceID, convID, "operator_auto_claim")
			_ = s.queries.UpdateHandoffPackageStatus(ctx, sqlc.UpdateHandoffPackageStatusParams{
				WorkspaceID:    pgtype.UUID{Bytes: op.WorkspaceID, Valid: true},
				ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
				Status:         "claimed",
				ClaimedBy:      pgtype.UUID{Bytes: opID, Valid: true},
			})
			if s.broker != nil {
				statusPayload := map[string]any{"status": string(conversation.StatusHumanHandling), "operator_id": opID.String(), "operator_name": opName}
				_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "STATUS_CHANGED", Payload: statusPayload})
				_ = s.broker.PublishWorkspace(ctx, op.WorkspaceID, realtime.Event{Type: "STATUS_CHANGED", ConversationID: convID.String(), Payload: statusPayload})
			}
		}
	}

	meta := buildOperatorReplyMetadata(opName, attachments)
	msg, err := s.convSvc.AppendMessage(ctx, op.WorkspaceID, convID, "operator", op.SubjectID.String(), content, meta)
	if err != nil {
		return sqlc.Message{}, err
	}
	if s.adkSessionSvc != nil && strings.TrimSpace(content) != "" {
		var buyerExtID string
		if s.queries != nil {
			if ext, qErr := s.queries.GetConversationVisitorExternalID(ctx, sqlc.GetConversationVisitorExternalIDParams{
				ID:          pgtype.UUID{Bytes: convID, Valid: true},
				WorkspaceID: pgtype.UUID{Bytes: op.WorkspaceID, Valid: true},
			}); qErr == nil {
				buyerExtID = strings.TrimSpace(ext)
			}
		}
		adkUserID := adkruntime.ScopedUserID(op.WorkspaceID, uuid.UUID(existing.VisitorID.Bytes), buyerExtID)
		adkSessionID := cmp.Or(strings.TrimSpace(existing.ActiveAdkSessionID), convID.String())
		if aErr := s.adkSessionSvc.AppendOperatorReply(ctx, adkUserID, adkSessionID, convID, opName, content); aErr != nil {
			slog.Warn("sync operator reply to ADK session failed",
				"conversation_id", convID,
				"session_id", adkSessionID,
				"error", aErr,
			)
		}
	}

	payload := map[string]any{
		"message_id":    uuid.UUID(msg.ID.Bytes).String(),
		"role":          "operator",
		"operator_name": opName,
		"content":       content,
		"created_at":    msg.CreatedAt.Time,
	}
	if len(attachments) > 0 {
		payload["attachments"] = attachments
	}
	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, op.WorkspaceID, realtime.Event{
			Type:           "OPERATOR_MESSAGE",
			ConversationID: convID.String(),
			Payload:        payload,
		})
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{
			Type:    "OPERATOR_MESSAGE",
			Payload: payload,
		})
	}
	if s.onOperatorReply != nil {
		pushContent := cmp.Or(content, "[图片]")
		go func() {
			pushCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s.onOperatorReply(pushCtx, op.WorkspaceID, convID, opName, pushContent)
		}()
	}
	return msg, nil
}

func buildOperatorReplyMetadata(opName string, attachments []ReplyAttachment) map[string]any {
	meta := map[string]any{
		"operator_name": opName,
	}
	if len(attachments) > 0 {
		meta["attachments"] = attachments
	}
	return meta
}

// ReturnToAI hands Conversation ownership back from Operator to the AI Assistant.
func (s *Service) ReturnToAI(ctx context.Context, op auth.Principal, convID uuid.UUID) (sqlc.Conversation, error) {
	if _, err := s.convSvc.Get(ctx, op.WorkspaceID, convID); err != nil {
		return sqlc.Conversation{}, err
	}
	conv, err := s.convSvc.UpdateStatus(ctx, op.WorkspaceID, convID, conversation.StatusAIHandling, nil)
	if err != nil {
		return sqlc.Conversation{}, err
	}
	_ = s.queries.UpdateHandoffPackageStatus(ctx, sqlc.UpdateHandoffPackageStatusParams{
		WorkspaceID:    pgtype.UUID{Bytes: op.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		Status:         "returned_to_ai",
	})
	_, _ = s.convSvc.AppendMessage(ctx, op.WorkspaceID, convID, "system", "system",
		"人工服务已结束，已为您切回智能客服继续服务。",
		map[string]any{"event": "returned_to_ai"})
	_ = s.authSvc.RecordAudit(ctx, op.WorkspaceID, "operator", op.SubjectID.String(), "conversation.return_to_ai", "conversation", convID.String(), nil)

	if s.broker != nil {
		payload := map[string]any{"status": string(conversation.StatusAIHandling)}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "STATUS_CHANGED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, op.WorkspaceID, realtime.Event{Type: "STATUS_CHANGED", ConversationID: convID.String(), Payload: payload})
	}
	if s.onSlotFreed != nil {
		go s.onSlotFreed(op.WorkspaceID)
	}
	return conv, nil
}

// Resolve closes the Conversation and notifies the Visitor (triggering 1-click CSAT).
func (s *Service) Resolve(ctx context.Context, op auth.Principal, convID uuid.UUID, note string) (sqlc.Conversation, error) {
	if _, err := s.convSvc.Get(ctx, op.WorkspaceID, convID); err != nil {
		return sqlc.Conversation{}, err
	}
	opID := op.SubjectID
	conv, err := s.convSvc.UpdateStatus(ctx, op.WorkspaceID, convID, conversation.StatusResolved, &opID)
	if err != nil {
		return sqlc.Conversation{}, err
	}
	_ = s.queries.UpdateHandoffPackageStatus(ctx, sqlc.UpdateHandoffPackageStatusParams{
		WorkspaceID:    pgtype.UUID{Bytes: op.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		Status:         "resolved",
		ClaimedBy:      pgtype.UUID{Bytes: opID, Valid: true},
	})
	_, _ = s.queries.UpsertCSATInvite(ctx, sqlc.UpsertCSATInviteParams{
		WorkspaceID:    pgtype.UUID{Bytes: op.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		VisitorID:      conv.VisitorID,
	})
	_, _ = s.convSvc.AppendMessage(ctx, op.WorkspaceID, convID, "system", "system",
		"本次咨询已标记解决，感谢您的联系，欢迎点击评价本次服务。",
		map[string]any{"event": "conversation_resolved", "note": note})
	_ = s.authSvc.RecordAudit(ctx, op.WorkspaceID, "operator", opID.String(), "conversation.resolve", "conversation", convID.String(), map[string]any{"note": note})

	if s.broker != nil {
		payload := map[string]any{"status": string(conversation.StatusResolved), "note": note}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "CONVERSATION_RESOLVED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, op.WorkspaceID, realtime.Event{Type: "CONVERSATION_RESOLVED", ConversationID: convID.String(), Payload: payload})
	}
	if s.onResolve != nil {
		go s.onResolve(op.WorkspaceID, convID)
	}
	if s.onSlotFreed != nil {
		go s.onSlotFreed(op.WorkspaceID)
	}
	return conv, nil
}

// ListByWorkspace returns Handoff Packages for the Operator queue.
func (s *Service) ListByWorkspace(ctx context.Context, workspaceID uuid.UUID, status string, limit int32) ([]sqlc.HandoffPackage, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.queries.ListHandoffPackagesByWorkspace(ctx, sqlc.ListHandoffPackagesByWorkspaceParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Column2:     status,
		Limit:       limit,
	})
	if err != nil {
		return nil, apperror.Internal("list handoff packages", err)
	}
	return rows, nil
}

// GetLatestForConversation fetches the most recent Handoff Package for a conversation, or nil if none.
func (s *Service) GetLatestForConversation(ctx context.Context, workspaceID, convID uuid.UUID) (*sqlc.HandoffPackage, error) {
	pkg, err := s.queries.GetLatestHandoffPackageByConversation(ctx, sqlc.GetLatestHandoffPackageByConversationParams{
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, apperror.Internal("get handoff package", err)
	}
	return &pkg, nil
}

// CSATStatusDTO represents persisted CSAT survey state for a visitor conversation.
type CSATStatusDTO struct {
	Invited     bool       `json:"invited"`
	Submitted   bool       `json:"submitted"`
	Score       *int       `json:"score,omitempty"`
	Comment     string     `json:"comment,omitempty"`
	InvitedAt   *time.Time `json:"invited_at,omitempty"`
	SubmittedAt *time.Time `json:"submitted_at,omitempty"`
}

// GetCSATStatus returns persisted CSAT survey status for a conversation owned by visitor.
func (s *Service) GetCSATStatus(ctx context.Context, visitor auth.Principal, convID uuid.UUID) (CSATStatusDTO, error) {
	conv, err := s.convSvc.Get(ctx, visitor.WorkspaceID, convID)
	if err != nil {
		return CSATStatusDTO{}, err
	}
	if uuid.UUID(conv.VisitorID.Bytes) != visitor.SubjectID {
		return CSATStatusDTO{}, apperror.Forbidden("forbidden", "conversation belongs to another visitor")
	}
	row, err := s.queries.GetCSATSurveyByConversation(ctx, sqlc.GetCSATSurveyByConversationParams{
		WorkspaceID:    pgtype.UUID{Bytes: visitor.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CSATStatusDTO{Invited: false, Submitted: false}, nil
		}
		return CSATStatusDTO{}, apperror.Internal("load csat status", err)
	}
	out := CSATStatusDTO{
		Invited:   true,
		Submitted: row.Status == "submitted" && row.Score.Valid,
		Comment:   row.Comment,
	}
	if row.Score.Valid {
		sc := int(row.Score.Int32)
		out.Score = &sc
	}
	if row.InvitedAt.Valid {
		ts := row.InvitedAt.Time
		out.InvitedAt = &ts
	}
	if row.SubmittedAt.Valid {
		ts := row.SubmittedAt.Time
		out.SubmittedAt = &ts
	}
	return out, nil
}

// RecordCSAT persists a Visitor 1-5 satisfaction score on a resolved conversation.
func (s *Service) RecordCSAT(ctx context.Context, visitor auth.Principal, convID uuid.UUID, score int, comment string) error {
	if score < 1 || score > 5 {
		return apperror.BadRequest("invalid_score", "CSAT score must be between 1 and 5")
	}
	conv, err := s.convSvc.Get(ctx, visitor.WorkspaceID, convID)
	if err != nil {
		return err
	}
	if uuid.UUID(conv.VisitorID.Bytes) != visitor.SubjectID {
		return apperror.Forbidden("forbidden", "conversation belongs to another visitor")
	}
	cleanComment := strings.TrimSpace(comment)
	if _, err := s.queries.SubmitCSATSurvey(ctx, sqlc.SubmitCSATSurveyParams{
		WorkspaceID:    pgtype.UUID{Bytes: visitor.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		VisitorID:      conv.VisitorID,
		Score:          pgtype.Int4{Int32: int32(score), Valid: true},
		Comment:        cleanComment,
	}); err != nil {
		return apperror.Internal("persist csat survey", err)
	}
	if s.broker != nil {
		payload := map[string]any{"score": score, "comment": cleanComment}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "CSAT_SUBMITTED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, visitor.WorkspaceID, realtime.Event{Type: "CSAT_SUBMITTED", ConversationID: convID.String(), Payload: payload})
	}
	if s.authSvc != nil {
		return s.authSvc.RecordAudit(ctx, visitor.WorkspaceID, "visitor", visitor.SubjectID.String(), "conversation.csat", "conversation", convID.String(), map[string]any{
			"score":   score,
			"comment": cleanComment,
			"status":  conv.Status,
		})
	}
	return nil
}
