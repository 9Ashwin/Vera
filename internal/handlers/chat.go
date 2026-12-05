package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/9Ashwin/vera/internal/turn"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// ChatHandlerConfig configures ChatHandler and its shared turn Orchestrator.
type ChatHandlerConfig struct {
	ConvSvc         *conversation.Service
	HandoffSvc      *handoff.Service
	Broker          *realtime.Broker
	SettingsSvc     *settings.Service
	OpsProSvc       *opspro.Service
	AutomationSvc   *automation.Service
	AuthSvc         *auth.Service
	AttachSvc       *attachments.Service
	Queries         *sqlc.Queries
	SandboxMaxTurns int
	TurnOrch        *turn.Orchestrator
}

// ChatHandler serves Visitor and Operator conversation endpoints plus AG-UI SSE streaming.
type ChatHandler struct {
	convSvc         *conversation.Service
	handoffSvc      *handoff.Service
	broker          *realtime.Broker
	settingsSvc     *settings.Service
	opsProSvc       *opspro.Service
	automationSvc   *automation.Service
	authSvc         *auth.Service
	attachSvc       *attachments.Service
	sandboxMaxTurns int
	queries         *sqlc.Queries
	turnOrch        *turn.Orchestrator
}

// NewChatHandler constructs a ChatHandler from cfg.
func NewChatHandler(cfg ChatHandlerConfig) *ChatHandler {
	return &ChatHandler{
		convSvc:         cfg.ConvSvc,
		handoffSvc:      cfg.HandoffSvc,
		broker:          cfg.Broker,
		settingsSvc:     cfg.SettingsSvc,
		opsProSvc:       cfg.OpsProSvc,
		automationSvc:   cfg.AutomationSvc,
		authSvc:         cfg.AuthSvc,
		attachSvc:       cfg.AttachSvc,
		sandboxMaxTurns: cfg.SandboxMaxTurns,
		queries:         cfg.Queries,
		turnOrch:        cfg.TurnOrch,
	}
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
	if h.turnOrch != nil {
		h.turnOrch.CancelActiveRun(r.Context(), convID, "handoff_requested")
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
	if h.turnOrch != nil {
		canceled, activeRunID = h.turnOrch.CancelActiveRun(r.Context(), convID, reason)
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

	// Build prompt enrichment & turn-time vision inspection so image uploads stay non-blocking.
	promptText := buildAttachmentPrompt(req.Content, req.Attachments)
	var preparePrompt func(ctx context.Context, emit func(assistant.AGUIEvent)) (string, error)
	if len(req.Attachments) > 0 {
		attsCopy := slices.Clone(req.Attachments)
		convIDStr := convID.String()
		wsID := p.WorkspaceID
		baseContent := req.Content
		preparePrompt = func(runCtx context.Context, emit func(assistant.AGUIEvent)) (string, error) {
			if h.attachSvc == nil {
				return buildAttachmentPrompt(baseContent, attsCopy), nil
			}
			pendingIdxs := make([]int, 0, len(attsCopy))
			for i, att := range attsCopy {
				if strings.TrimSpace(att.AnalysisText) == "" {
					if _, uErr := uuid.Parse(att.ID); uErr == nil {
						pendingIdxs = append(pendingIdxs, i)
					}
				}
			}
			if len(pendingIdxs) == 0 {
				return buildAttachmentPrompt(baseContent, attsCopy), nil
			}

			var visionOverride *attachments.VisionConfig
			if h.settingsSvc != nil {
				if wsRaw, sErr := h.settingsSvc.GetRaw(runCtx, wsID); sErr == nil {
					visionOverride = &attachments.VisionConfig{
						BaseURL: wsRaw.LlmBaseUrl,
						APIKey:  wsRaw.LlmApiKey,
						Model:   strings.TrimSpace(wsRaw.VisionModel),
					}
					if visionOverride.Model == "" {
						visionOverride.Model = strings.TrimSpace(wsRaw.PrimaryModel)
					}
				}
			}

			const visionCallID = "vision-inspect"
			emit(assistant.AGUIEvent{
				Type:         "TOOL_CALL_START",
				ThreadID:     convIDStr,
				ToolCallID:   visionCallID,
				ToolCallName: "analyze_image",
				Value:        map[string]any{"target": fmt.Sprintf("%d 张图片", len(pendingIdxs))},
				Timestamp:    time.Now().UnixMilli(),
			})

			aCtx, cancel := context.WithTimeout(runCtx, 15*time.Second)
			var wg sync.WaitGroup
			for _, idx := range pendingIdxs {
				wg.Go(func() {
					attID, _ := uuid.Parse(attsCopy[idx].ID)
					if analysis, aErr := h.attachSvc.AnalyzeAttachment(aCtx, wsID, attID, visionOverride); aErr == nil {
						attsCopy[idx].AnalysisText = analysis
					}
				})
			}
			wg.Wait()
			cancel()

			emit(assistant.AGUIEvent{
				Type:         "TOOL_CALL_END",
				ThreadID:     convIDStr,
				ToolCallID:   visionCallID,
				ToolCallName: "analyze_image",
				Value:        map[string]any{"summary": "已完成图片凭证核验"},
				Timestamp:    time.Now().UnixMilli(),
			})
			return buildAttachmentPrompt(baseContent, attsCopy), nil
		}
	}

	flusher, _ := w.(http.Flusher)
	res, err := h.turnOrch.Execute(r.Context(), turn.Request{
		WorkspaceID:                p.WorkspaceID,
		ConversationID:             convID,
		VisitorID:                  p.SubjectID,
		BuyerExternalID:            p.ExternalID,
		ConversationStatus:         conv.Status,
		SkillGroupSlug:             conv.SkillGroupSlug,
		Content:                    req.Content,
		PromptText:                 promptText,
		PreparePrompt:              preparePrompt,
		MessageMetadata:            metaArg,
		VisitorEventPayloadExtras:  map[string]any{"attachments": req.Attachments},
		TrackStreamRun:             true,
		QueueBurstOnLockContention: true,
		OnVisitorPersisted: func(_ sqlc.Message, runID string) {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache, no-store")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Vera-Run-ID", runID)
		},
	}, func(evt assistant.AGUIEvent, offset int64) {
		if frame, mErr := evt.MarshalSSE(); mErr == nil {
			if offset > 0 {
				_, _ = fmt.Fprintf(w, "id: %d\n", offset)
			}
			_, _ = w.Write(frame)
			if flusher != nil {
				flusher.Flush()
			}
		}
	})
	if err != nil && !res.VisitorMessagePersisted {
		apperror.WriteHTTP(w, err)
		return
	}
}

func buildAttachmentPrompt(content string, atts []messageAttachmentInput) string {
	if len(atts) == 0 {
		return content
	}
	var sb strings.Builder
	sb.WriteString(content)
	sb.WriteString("\n\n【客户随消息上传的图片凭证解析】")
	for i, att := range atts {
		if analysis := strings.TrimSpace(att.AnalysisText); analysis != "" {
			fmt.Fprintf(&sb, "\n%d. 文件：%s — %s", i+1, att.Filename, analysis)
		} else {
			fmt.Fprintf(&sb, "\n%d. 文件：%s — 已随消息上传", i+1, att.Filename)
		}
	}
	return sb.String()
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
	shutdownDone := h.broker.Done()
	select {
	case <-shutdownDone:
		return
	default:
	}

	ch := pubsub.Channel()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-shutdownDone:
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
