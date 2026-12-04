package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ChatHandler serves Visitor and Operator conversation endpoints plus AG-UI SSE streaming.
type ChatHandler struct {
	convSvc         *conversation.Service
	engine          *assistant.Engine
	handoffSvc      *handoff.Service
	broker          *realtime.Broker
	runRegistry     *realtime.RunRegistry
	memorySvc       *memory.Service
	settingsSvc     *settings.Service
	opsProSvc       *opspro.Service
	automationSvc   *automation.Service
	authSvc         *auth.Service
	sandboxMaxTurns int
	queries         *sqlc.Queries
}

func NewChatHandler(convSvc *conversation.Service, engine *assistant.Engine, handoffSvc *handoff.Service, broker *realtime.Broker) *ChatHandler {
	return &ChatHandler{
		convSvc:    convSvc,
		engine:     engine,
		handoffSvc: handoffSvc,
		broker:     broker,
	}
}

// ConfigurePhase4 wires optional Phase 4 services (long-term memory, workspace settings, channel kind tagging).
func (h *ChatHandler) ConfigurePhase4(memSvc *memory.Service, setSvc *settings.Service, queries *sqlc.Queries) {
	h.memorySvc = memSvc
	h.settingsSvc = setSvc
	h.queries = queries
}

// ConfigureOpsPro wires declarative Agent Profiles & editable Workspace Skills enforcement into chat turns.
func (h *ChatHandler) ConfigureOpsPro(svc *opspro.Service) {
	h.opsProSvc = svc
}

// ConfigureAutomation wires declarative event automation rules into visitor conversation events.
func (h *ChatHandler) ConfigureAutomation(svc *automation.Service) {
	h.automationSvc = svc
}

// ConfigureRunRegistry wires active AI run tracking for instant stop-generation and handoff interruption.
func (h *ChatHandler) ConfigureRunRegistry(reg *realtime.RunRegistry) {
	h.runRegistry = reg
}

// ConfigureSandboxGuard enforces per-sandbox AI turn quotas on ephemeral demo workspaces.
func (h *ChatHandler) ConfigureSandboxGuard(authSvc *auth.Service, maxTurns int) {
	h.authSvc = authSvc
	h.sandboxMaxTurns = maxTurns
}

func (h *ChatHandler) CreateVisitorConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		ChannelKind string `json:"channel_kind"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	conv, err := h.convSvc.Create(r.Context(), p.WorkspaceID, p.SubjectID, p.ExternalID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if req.ChannelKind != "" && h.queries != nil {
		_ = h.queries.UpdateConversationChannelKind(r.Context(), sqlc.UpdateConversationChannelKindParams{
			ID:          conv.ID,
			ChannelKind: req.ChannelKind,
		})
	}
	if h.automationSvc != nil {
		convUUID := uuid.UUID(conv.ID.Bytes)
		go func() {
			offHours := false
			if h.settingsSvc != nil {
				within, _ := h.settingsSvc.CheckWorkingHours(context.Background(), p.WorkspaceID, time.Now())
				offHours = !within
			}
			h.automationSvc.EvaluateEvent(context.Background(), automation.EventContext{
				WorkspaceID:    p.WorkspaceID,
				ConversationID: convUUID,
				VisitorID:      p.SubjectID,
				EventType:      "conversation_created",
				SkillGroup:     conv.SkillGroupSlug,
				OffHours:       offHours,
			})
		}()
	}
	writeJSON(w, http.StatusCreated, conv)
}

func (h *ChatHandler) ListVisitorConversations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.convSvc.ListByVisitor(r.Context(), p.WorkspaceID, p.SubjectID, 30)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": rows})
}

func (h *ChatHandler) ListVisitorMessages(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	allMsgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	visible := make([]any, 0, len(allMsgs))
	for _, m := range allMsgs {
		var meta map[string]any
		_ = json.Unmarshal(m.Metadata, &meta)
		if meta["visibility"] == "internal" {
			continue
		}
		visible = append(visible, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversation": conv, "messages": visible})
}

// RequestHumanHandoff allows a visitor (or embed SDK) to directly request human agent handoff without waiting for LLM.
func (h *ChatHandler) RequestHumanHandoff(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	if h.runRegistry != nil {
		h.runRegistry.Cancel(r.Context(), convID, "handoff_requested")
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "访客主动点击转人工客服"
	}

	withinHours := true
	offHoursMsg := ""
	if h.settingsSvc != nil {
		withinHours, offHoursMsg = h.settingsSvc.CheckWorkingHours(r.Context(), p.WorkspaceID, time.Now())
	}

	pkg, err := h.handoffSvc.Escalate(r.Context(), handoff.EscalateInput{
		WorkspaceID:       p.WorkspaceID,
		ConversationID:    convID,
		Reason:            "visitor_button_handoff",
		Intent:            reason,
		VerifiedEntities:  map[string]any{"buyer_external_id": p.ExternalID, "off_hours": !withinHours},
		ActionsTaken:      []string{"visitor_direct_handoff"},
		SuggestedNextStep: "客户主动发起人工服务请求，历史对话与订单/图片凭证已同步，请坐席尽快接管。",
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	var offlineTicketID string
	if !withinHours {
		if h.opsProSvc != nil {
			if tid, tErr := h.opsProSvc.CreateOfflineLeaveMessage(r.Context(), p, convID, reason); tErr == nil {
				offlineTicketID = tid
			}
		}
		if offHoursMsg != "" {
			_, _ = h.convSvc.AppendMessage(r.Context(), p.WorkspaceID, convID, "assistant", "vera", offHoursMsg, map[string]any{
				"off_hours":         true,
				"offline_ticket_id": offlineTicketID,
			})
		}
	}

	if h.automationSvc != nil {
		h.automationSvc.EvaluateEvent(r.Context(), automation.EventContext{
			WorkspaceID:    p.WorkspaceID,
			ConversationID: convID,
			VisitorID:      p.SubjectID,
			EventType:      "handoff_created",
			MessageText:    reason,
			SkillGroup:     conv.SkillGroupSlug,
			OffHours:       !withinHours,
		})
	}

	resp := map[string]any{
		"status":          "human_handling",
		"handoff_package": pkg,
		"off_hours":       !withinHours,
	}
	if !withinHours {
		resp["off_hours_message"] = offHoursMsg
		if offlineTicketID != "" {
			resp["offline_ticket_id"] = offlineTicketID
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// CancelActiveRun immediately aborts any in-flight AI stream for the visitor's conversation.
func (h *ChatHandler) CancelActiveRun(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "visitor_stopped"
	}
	canceled := false
	activeRunID := ""
	if h.runRegistry != nil {
		canceled, activeRunID = h.runRegistry.Cancel(r.Context(), convID, reason)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled": canceled,
		"run_id":   activeRunID,
		"reason":   reason,
	})
}

type messageAttachmentInput struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	URL          string `json:"url"`
	AnalysisText string `json:"analysis_text"`
}

func (h *ChatHandler) SendVisitorMessage(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Content     string                   `json:"content"`
		Card        map[string]any           `json:"card,omitempty"`
		Attachments []messageAttachmentInput `json:"attachments,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" && req.Card != nil {
		if oid, ok := req.Card["order_id"].(string); ok && oid != "" {
			req.Content = "我发送了订单卡片：" + oid + "，请帮我查看并协助处理。"
		}
	}
	if req.Content == "" && len(req.Attachments) > 0 {
		req.Content = fmt.Sprintf("我上传了 %d 张图片凭证，请帮我核实并协助处理。", len(req.Attachments))
	}
	if req.Content == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "message content is required"))
		return
	}

	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	if h.authSvc != nil && h.sandboxMaxTurns > 0 {
		if qErr := h.authSvc.CheckSandboxAIQuota(r.Context(), p.WorkspaceID, h.sandboxMaxTurns); qErr != nil {
			apperror.WriteHTTP(w, qErr)
			return
		}
	}

	visitorMeta := map[string]any{}
	if req.Card != nil {
		visitorMeta["card"] = req.Card
	}
	if len(req.Attachments) > 0 {
		visitorMeta["attachments"] = req.Attachments
	}
	var metaArg map[string]any
	if len(visitorMeta) > 0 {
		metaArg = visitorMeta
	}

	msg, err := h.convSvc.AppendMessage(r.Context(), p.WorkspaceID, convID, "visitor", p.SubjectID.String(), req.Content, metaArg)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	var activeProfile *opspro.AgentProfile
	if h.opsProSvc != nil {
		if prof, pErr := h.opsProSvc.ResolveAgentProfile(r.Context(), p.WorkspaceID, conv.SkillGroupSlug); pErr == nil {
			activeProfile = prof
		}
	}
	profileMemoryEnabled := activeProfile == nil || activeProfile.MemoryEnabled

	// Automatically extract durable cross-session facts/preferences and schedule debounced LLM distillation.
	if h.memorySvc != nil {
		go h.memorySvc.OnVisitorMessage(context.Background(), p.WorkspaceID, convID, p.SubjectID, req.Content, profileMemoryEnabled)
	}
	// Update real-time visitor emotion/intent insight snapshot asynchronously with zero chat latency.
	if h.opsProSvc != nil {
		go h.opsProSvc.RecordVisitorInsightFromMessage(context.Background(), p.WorkspaceID, p.SubjectID, req.Content)
	}
	// Evaluate declarative event automation rules asynchronously so chat latency is unaffected.
	if h.automationSvc != nil {
		msgContent := req.Content
		skillGroup := conv.SkillGroupSlug
		go func() {
			offHours := false
			if h.settingsSvc != nil {
				within, _ := h.settingsSvc.CheckWorkingHours(context.Background(), p.WorkspaceID, time.Now())
				offHours = !within
			}
			h.automationSvc.EvaluateEvent(context.Background(), automation.EventContext{
				WorkspaceID:    p.WorkspaceID,
				ConversationID: convID,
				VisitorID:      p.SubjectID,
				EventType:      "visitor_message",
				MessageText:    msgContent,
				SkillGroup:     skillGroup,
				OffHours:       offHours,
			})
		}()
	}

	if h.broker != nil {
		_ = h.broker.PublishWorkspace(r.Context(), p.WorkspaceID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"message_id":  uuid.UUID(msg.ID.Bytes).String(),
				"role":        "visitor",
				"content":     req.Content,
				"attachments": req.Attachments,
				"created_at":  msg.CreatedAt.Time,
			},
		})
	}

	runID := uuid.NewString()
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Vera-Run-ID", runID)
	flusher, _ := w.(http.Flusher)

	if h.broker != nil {
		_ = h.broker.StartStreamRun(context.Background(), convID, runID)
		defer func() {
			finCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = h.broker.FinishStreamRun(finCtx, convID, runID)
		}()
	}

	emit := func(evt assistant.AGUIEvent) {
		if evt.RunID == "" {
			evt.RunID = runID
		}
		var offset int64
		if h.broker != nil {
			if raw, jErr := json.Marshal(evt); jErr == nil {
				offset, _ = h.broker.AppendStreamEvent(context.Background(), convID, runID, raw)
			}
		}
		if frame, mErr := evt.MarshalSSE(); mErr == nil {
			if offset > 0 {
				_, _ = fmt.Fprintf(w, "id: %d\n", offset)
			}
			_, _ = w.Write(frame)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}

	if conv.Status == string(conversation.StatusHumanHandling) {
		emit(assistant.AGUIEvent{
			Type:      "CUSTOM",
			ThreadID:  convID.String(),
			Name:      "ROUTED_TO_OPERATOR",
			Value:     map[string]any{"status": conv.Status},
			Timestamp: time.Now().UnixMilli(),
		})
		emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
		return
	}

	if h.handoffSvc != nil {
		triggerMatched, hitProfileTrigger := opspro.MatchesHandoffTrigger(activeProfile, req.Content)
		if handoff.IsExplicitHumanRequest(req.Content) || hitProfileTrigger {
			if h.runRegistry != nil {
				h.runRegistry.Cancel(r.Context(), convID, "handoff_requested")
			}
			reason := "visitor_requested_human"
			nextStep := "访客主动要求人工服务，请坐席立即接待。"
			actions := []string{"explicit_human_request_guardrail"}
			if hitProfileTrigger {
				reason = "agent_profile_handoff_trigger:" + triggerMatched
				nextStep = i18n.Get(i18n.LocaleZH).Handoff.ProfileTriggerNextStep
				actions = []string{"agent_profile_handoff_trigger"}
			}
			pkg, hErr := h.handoffSvc.Escalate(r.Context(), handoff.EscalateInput{
				WorkspaceID:       p.WorkspaceID,
				ConversationID:    convID,
				Reason:            reason,
				Intent:            req.Content,
				VerifiedEntities:  map[string]any{"buyer_external_id": p.ExternalID},
				ActionsTaken:      actions,
				SuggestedNextStep: nextStep,
			})
			if hErr != nil {
				emit(assistant.AGUIEvent{Type: "RUN_ERROR", ThreadID: convID.String(), Message: hErr.Error(), Timestamp: time.Now().UnixMilli()})
				return
			}
			emit(assistant.AGUIEvent{
				Type:     "CUSTOM",
				ThreadID: convID.String(),
				Name:     "HANDOFF_CREATED",
				Value: map[string]any{
					"handoff_package_id":  uuid.UUID(pkg.ID.Bytes).String(),
					"reason":              pkg.Reason,
					"intent":              pkg.Intent,
					"suggested_next_step": pkg.SuggestedNextStep,
				},
				Timestamp: time.Now().UnixMilli(),
			})
			emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
			return
		}
	}

	lockToken := uuid.NewString()
	if h.runRegistry != nil {
		// Preempt any in-flight AI run for this conversation so rapid follow-up messages
		// supersede stale generation and trigger one coherent reply over the full PG history.
		h.runRegistry.Cancel(r.Context(), convID, "superseded_by_new_message")
	}
	if h.broker != nil {
		acquired, lErr := acquireConvLockWithPreempt(r.Context(), h.broker, convID, lockToken, 60*time.Second, 1500*time.Millisecond)
		if lErr == nil && !acquired {
			_ = h.broker.EnqueueBurst(r.Context(), convID, req.Content)
			emit(assistant.AGUIEvent{
				Type:      "CUSTOM",
				ThreadID:  convID.String(),
				Name:      "MESSAGE_QUEUED",
				Value:     map[string]any{"queued": true},
				Timestamp: time.Now().UnixMilli(),
			})
			emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
			return
		}
		defer func() {
			relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = h.broker.ReleaseConvLock(relCtx, convID, lockToken)
		}()
	}

	// Enrich prompt with vision analysis from any uploaded image attachments.
	currentPrompt := req.Content
	if len(req.Attachments) > 0 {
		var sb strings.Builder
		sb.WriteString(req.Content)
		sb.WriteString("\n\n【客户随消息上传的图片凭证解析】")
		for i, att := range req.Attachments {
			fmt.Fprintf(&sb, "\n%d. 文件：%s — %s", i+1, att.Filename, att.AnalysisText)
		}
		currentPrompt = sb.String()
	}

	var customInstructions string
	if h.settingsSvc != nil {
		if wsCfg, err := h.settingsSvc.Get(r.Context(), p.WorkspaceID); err == nil && strings.TrimSpace(wsCfg.SystemPrompt) != "" {
			customInstructions = wsCfg.SystemPrompt
		}
	}
	var allowedTools []string
	if activeProfile != nil {
		if strings.TrimSpace(activeProfile.SystemPrompt) != "" {
			if customInstructions != "" {
				customInstructions += "\n\n[Active Agent Profile: " + activeProfile.Name + "]\n" + activeProfile.SystemPrompt
			} else {
				customInstructions = activeProfile.SystemPrompt
			}
		}
		if len(activeProfile.AllowedTools) > 0 {
			allowedTools = activeProfile.AllowedTools
		}
	}
	var kbCategories []string
	var profileSlug string
	if activeProfile != nil {
		kbCategories = activeProfile.KBCategories
		profileSlug = activeProfile.Slug
	}

	runCtx := r.Context()
	if h.runRegistry != nil {
		var cleanupRun func()
		runCtx, cleanupRun = h.runRegistry.Register(r.Context(), convID, runID)
		defer cleanupRun()
	}

	for {
		canceled := false
		for evt, streamErr := range h.engine.RunStream(runCtx, assistant.RunInput{
			WorkspaceID:      p.WorkspaceID,
			ConversationID:   convID,
			VisitorID:        p.SubjectID,
			BuyerExternalID:  p.ExternalID,
			UserMessage:      currentPrompt,
			Instructions:     customInstructions,
			AllowedTools:     allowedTools,
			KBCategories:     kbCategories,
			AgentProfileSlug: profileSlug,
			MemoryEnabled:    &profileMemoryEnabled,
		}) {
			if reason, ok := realtime.CancelReason(context.Cause(runCtx)); ok {
				canceled = true
				emit(assistant.AGUIEvent{
					Type:      "CUSTOM",
					ThreadID:  convID.String(),
					Name:      "RUN_CANCELED",
					Value:     map[string]any{"reason": reason, "run_id": runID},
					Timestamp: time.Now().UnixMilli(),
				})
				emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
				break
			}
			emit(evt)
			if streamErr != nil {
				return
			}
		}
		if canceled {
			return
		}
		if reason, ok := realtime.CancelReason(context.Cause(runCtx)); ok {
			emit(assistant.AGUIEvent{
				Type:      "CUSTOM",
				ThreadID:  convID.String(),
				Name:      "RUN_CANCELED",
				Value:     map[string]any{"reason": reason, "run_id": runID},
				Timestamp: time.Now().UnixMilli(),
			})
			emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
			return
		}

		if h.broker != nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = h.broker.PublishWorkspace(pubCtx, p.WorkspaceID, realtime.Event{
				Type:           "ASSISTANT_MESSAGE",
				ConversationID: convID.String(),
				Payload: map[string]any{
					"role":      "assistant",
					"run_id":    runID,
					"timestamp": time.Now().UnixMilli(),
				},
			})
			cancel()
		}

		if h.broker == nil {
			return
		}
		queued, qErr := h.broker.DrainBurst(r.Context(), convID)
		if qErr != nil || len(queued) == 0 {
			return
		}
		currentPrompt = strings.Join(queued, "\n")
	}
}

// acquireConvLockWithPreempt tries to acquire the per-conversation Redis lock, retrying briefly
// so a just-preempted AI run has time to unwind and release its lock before falling back to burst queueing.
func acquireConvLockWithPreempt(ctx context.Context, broker *realtime.Broker, convID uuid.UUID, token string, ttl, waitBudget time.Duration) (bool, error) {
	if broker == nil {
		return true, nil
	}
	acquired, err := broker.AcquireConvLock(ctx, convID, token, ttl)
	if err != nil || acquired || waitBudget <= 0 {
		return acquired, err
	}
	deadline := time.Now().Add(waitBudget)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
			acquired, err = broker.AcquireConvLock(ctx, convID, token, ttl)
			if err != nil || acquired {
				return acquired, err
			}
		}
	}
	return false, nil
}

func (h *ChatHandler) ListDeskConversations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	status := r.URL.Query().Get("status")
	limit := int32(50)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = int32(v)
		}
	}
	rows, err := h.convSvc.ListByWorkspace(r.Context(), p.WorkspaceID, status, limit)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": rows})
}

func (h *ChatHandler) GetDeskConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	msgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var latestHandoff any
	if h.handoffSvc != nil {
		if pkg, err := h.handoffSvc.GetLatestForConversation(r.Context(), p.WorkspaceID, convID); err == nil && pkg != nil {
			latestHandoff = pkg
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation":    conv,
		"messages":        msgs,
		"handoff_package": latestHandoff,
	})
}

// ResumeVisitorStream replays missed Redis-buffered AG-UI stream events after a network drop or page reload.
// Supports ?run_id=..., ?offset=..., standard Last-Event-ID header, and optional SSE tailing (Accept: text/event-stream or ?mode=sse).
func (h *ChatHandler) ResumeVisitorStream(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	if h.broker == nil {
		writeJSON(w, http.StatusOK, map[string]any{"run_id": "", "active": false, "next_offset": 0, "events": []any{}})
		return
	}

	runID := strings.TrimSpace(r.URL.Query().Get("run_id"))
	if runID == "" {
		latest, _, lErr := h.broker.GetLatestStreamRun(r.Context(), convID)
		if lErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("load latest stream run", lErr))
			return
		}
		runID = latest
	}

	var offset int64
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, pErr := strconv.ParseInt(raw, 10, 64); pErr == nil && v >= 0 {
			offset = v
		}
	} else if lastID := strings.TrimSpace(r.Header.Get("Last-Event-ID")); lastID != "" {
		if v, pErr := strconv.ParseInt(lastID, 10, 64); pErr == nil && v >= 0 {
			offset = v
		}
	}

	wantSSE := strings.EqualFold(r.URL.Query().Get("mode"), "sse") ||
		strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if !wantSSE {
		events, nextOff, active, gErr := h.broker.GetStreamEvents(r.Context(), convID, runID, offset)
		if gErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("replay stream events", gErr))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"run_id":      runID,
			"active":      active,
			"next_offset": nextOff,
			"events":      events,
		})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	if runID != "" {
		w.Header().Set("X-Vera-Run-ID", runID)
	}
	flusher, _ := w.(http.Flusher)

	flushSlice := func(cur int64) (int64, bool, error) {
		events, nextOff, active, gErr := h.broker.GetStreamEvents(r.Context(), convID, runID, cur)
		if gErr != nil {
			return cur, false, gErr
		}
		for i, raw := range events {
			id := cur + int64(i) + 1
			_, _ = fmt.Fprintf(w, "id: %d\ndata: %s\n\n", id, raw)
		}
		if flusher != nil && len(events) > 0 {
			flusher.Flush()
		}
		return nextOff, active, nil
	}

	nextOff, active, gErr := flushSlice(offset)
	if gErr != nil || !active || runID == "" {
		return
	}

	pubsub := h.broker.SubscribeStreamRun(r.Context(), convID, runID)
	defer pubsub.Close()
	ch := pubsub.Channel()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		case _, ok := <-ch:
			if !ok {
				return
			}
			var stillActive bool
			nextOff, stillActive, gErr = flushSlice(nextOff)
			if gErr != nil || !stillActive {
				return
			}
		}
	}
}

var _ pgtype.UUID
