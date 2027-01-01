package handlers

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// --- Multi-Channel Adapters & Inbound Webhook ---

type channelWithRuntimeStatus struct {
	sqlc.Channel
	RuntimeStatus *channel.IMChannelRuntimeStatus `json:"runtime_status,omitzero"`
}

func (h *WorkspaceSuiteHandler) ListChannels(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.settingsSvc.ListChannels(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager == nil {
		writeJSON(w, http.StatusOK, map[string]any{"channels": rows})
		return
	}
	out := make([]channelWithRuntimeStatus, 0, len(rows))
	for _, row := range rows {
		st := h.imManager.Status(uuid.UUID(row.ID.Bytes))
		out = append(out, channelWithRuntimeStatus{
			Channel:       row,
			RuntimeStatus: &st,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}

func (h *WorkspaceSuiteHandler) CreateChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Kind   string         `json:"kind"`
		Name   string         `json:"name"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.settingsSvc.CreateChannel(r.Context(), p, req.Kind, req.Name, req.Config)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.ReloadChannel(context.Background(), row)
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *WorkspaceSuiteHandler) UpdateChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	var req struct {
		Name   string         `json:"name"`
		Status string         `json:"status"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.settingsSvc.UpdateChannel(r.Context(), p, id, req.Name, req.Status, req.Config)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.ReloadChannel(context.Background(), row)
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *WorkspaceSuiteHandler) DeleteChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	if err := h.settingsSvc.DeleteChannel(r.Context(), p, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.StopChannel(id)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// TestChannelApprovalNotify sends a synchronous sample approval card using the channel's saved Feishu/Lark notification targets.
func (h *WorkspaceSuiteHandler) TestChannelApprovalNotify(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	ch, err := h.settingsSvc.GetChannel(r.Context(), id)
	if err != nil || !ch.WorkspaceID.Valid || uuid.UUID(ch.WorkspaceID.Bytes) != p.WorkspaceID {
		apperror.WriteHTTP(w, apperror.NotFound("channel_not_found", "渠道不存在"))
		return
	}
	if h.approvalNotifyTester == nil {
		apperror.WriteHTTP(w, apperror.Internal("approval_notifier_unconfigured", errors.New("approval notify tester is not configured")))
		return
	}
	actorName := cmp.Or(strings.TrimSpace(p.Name), strings.TrimSpace(p.Email), p.SubjectID.String())
	if err := h.approvalNotifyTester(r.Context(), ch, actorName); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

// HandleChannelWebhook receives normalized inbound messages from Feishu / WeCom / WeCom KF / WeChat MP / Generic Webhook
// via internal/channel.Registry + DedupStore, routes them into the workspace Conversation Queue + AI Assistant,
// and durably enqueues outbound channel replies via OutboxService.
func (h *WorkspaceSuiteHandler) HandleChannelWebhook(w http.ResponseWriter, r *http.Request) {
	chID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	ch, err := h.settingsSvc.GetChannel(r.Context(), chID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if ch.Status != "active" {
		apperror.WriteHTTP(w, apperror.Forbidden("channel_paused", "该接入渠道已暂停"))
		return
	}

	var rawBody []byte
	if r.Method != http.MethodGet {
		rawBody, err = io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("read_body_failed", "读取消息体失败"))
			return
		}
	}

	// Verify X-Channel-Secret header or JSON "secret" when configured on the channel (skip for GET callback URL verification).
	if r.Method != http.MethodGet && ch.WebhookSecret != "" {
		providedSecret := strings.TrimSpace(r.Header.Get("X-Channel-Secret"))
		if providedSecret == "" {
			var secretEnvelope struct {
				Secret string `json:"secret"`
			}
			if json.Unmarshal(rawBody, &secretEnvelope) == nil {
				providedSecret = strings.TrimSpace(secretEnvelope.Secret)
			}
		}
		if providedSecret != "" && providedSecret != ch.WebhookSecret {
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_secret", "渠道密钥校验失败"))
			return
		}
	}

	chCfg, err := channel.ParseChannelConfig(ch.Config)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("parse channel config", err))
		return
	}

	reg := h.channelRegistry
	if reg == nil {
		reg = channel.NewRegistry(nil)
	}
	adapter, ok := reg.Get(ch.Kind)
	if !ok {
		adapter, _ = reg.Get(channel.TypeWebhook)
	}

	headers := r.Header.Clone()
	q := r.URL.Query()
	if v := strings.TrimSpace(q.Get("signature")); v != "" {
		headers.Set("X-WeChat-Signature", v)
	}
	if v := strings.TrimSpace(q.Get("msg_signature")); v != "" {
		headers.Set("X-WeCom-Msg-Signature", v)
	}
	if v := strings.TrimSpace(q.Get("timestamp")); v != "" {
		headers.Set("X-WeCom-Timestamp", v)
		headers.Set("X-WeChat-Timestamp", v)
	}
	if v := strings.TrimSpace(q.Get("nonce")); v != "" {
		headers.Set("X-WeCom-Nonce", v)
		headers.Set("X-WeChat-Nonce", v)
	}
	if v := strings.TrimSpace(q.Get("echostr")); v != "" {
		headers.Set("X-WeCom-EchoStr", v)
		headers.Set("X-WeChat-EchoStr", v)
	}

	parseRes, parseErr := adapter.ParseWebhook(r.Context(), chCfg, headers, rawBody)
	if parseErr != nil {
		switch {
		case errors.Is(parseErr, channel.ErrInvalidVerificationToken):
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_token", "渠道校验令牌无效"))
		case errors.Is(parseErr, channel.ErrEmptyMessage):
			apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "消息内容不能为空"))
		default:
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_payload", "消息体格式无效"))
		}
		return
	}

	// Handle platform URL verification challenge (Feishu, WeCom, WeChat MP, Webhook).
	if len(parseRes.ChallengeResponse) > 0 {
		w.Header().Set("Content-Type", cmp.Or(parseRes.ChallengeContentType, "application/json; charset=utf-8"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(parseRes.ChallengeResponse)
		return
	}

	trimmedBody := bytes.TrimSpace(rawBody)
	isXMLBody := len(trimmedBody) > 0 && trimmedBody[0] == '<'

	// Trigger asynchronous WeCom KF cursor pull-sync when kf_msg_or_event arrives.
	if parseRes.SyncTrigger {
		if h.imManager != nil {
			h.imManager.TriggerWeComKFSync(ch, chCfg, parseRes.SyncToken, parseRes.OpenKfID)
		}
		if isXMLBody {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("success"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "syncing",
			"channel_kind": ch.Kind,
			"sync_trigger": true,
			"reply":        "",
		})
		return
	}

	// Ignore non-message callbacks (e.g., Feishu app echoes, platform events).
	if len(parseRes.Messages) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "ignored",
			"channel_kind": ch.Kind,
			"sync_trigger": false,
			"reply":        "",
		})
		return
	}

	inMsg := parseRes.Messages[0]
	msgText := strings.TrimSpace(inMsg.Text)
	if msgText == "" && strings.TrimSpace(inMsg.FileKey) == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "消息内容不能为空"))
		return
	}

	stream := ch.Kind == channel.TypeQiyu && strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	// Deduplicate redelivered external webhook events via channel_inbound_dedup.
	if h.dedupStore != nil && strings.TrimSpace(inMsg.ExternalEventID) != "" {
		isNew, dedupErr := h.dedupStore.CheckAndRecord(r.Context(), ch.ID, inMsg.ExternalEventID)
		if dedupErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("dedup channel webhook", dedupErr))
			return
		}
		if !isNew {
			if stream {
				_ = writeQiyuFrame(w, channel.QiyuSSEEvent{Event: "duplicate", MessageID: inMsg.MessageID})
				return
			}
			if isXMLBody {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("success"))
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"status":       "duplicate",
				"duplicate":    true,
				"channel_kind": ch.Kind,
				"event_id":     inMsg.ExternalEventID,
				"reply":        "",
			})
			return
		}
	}

	if h.imManager == nil {
		apperror.WriteHTTP(w, apperror.Internal("im_manager_unavailable", errors.New("IM manager is not initialized")))
		return
	}

	// Acknowledge native WeChat XML callbacks immediately (<5s platform limit) and process AI/outbox asynchronously.
	kindNorm := channel.NormalizeChannelType(ch.Kind)
	if isXMLBody && (kindNorm == channel.TypeWeChatMP || kindNorm == channel.TypeWeCom || kindNorm == channel.TypeWeComKF) {
		h.imManager.EnqueueAsyncWebhookMessage(r.Context(), ch, chCfg, inMsg)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("success"))
		return
	}

	if stream {
		h.streamQiyu(w, r, ch, chCfg, inMsg)
		return
	}
	res, err := h.imManager.HandleWebhookMessage(r.Context(), ch, chCfg, inMsg, nil)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if res.RoutedToOperator {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation_id":    res.ConversationID,
			"channel_kind":       ch.Kind,
			"routed_to_operator": true,
			"reply":              "",
		})
		return
	}
	if res.Superseded {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation_id": res.ConversationID,
			"channel_kind":    ch.Kind,
			"superseded":      true,
			"reply":           "",
		})
		return
	}

	resp := map[string]any{
		"conversation_id": res.ConversationID,
		"channel_kind":    ch.Kind,
		"reply":           res.Reply,
	}
	if ch.Kind == channel.TypeQiyu && res.TransferToHuman {
		resp["transfer_to_human"] = true
	}
	if res.OutboxID != "" {
		resp["outbox_id"] = res.OutboxID
	}
	writeJSON(w, http.StatusOK, resp)
}
