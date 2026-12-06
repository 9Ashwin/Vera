package channel

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// Send delivers an outbound text message via WebhookURL, reply-in-thread, or Open API im/v1/messages.
func (a *FeishuAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return NewNonRetryableError("empty_message", 0, ErrEmptyMessage)
	}

	if webhookURL := strings.TrimSpace(cfg.WebhookURL); webhookURL != "" {
		return a.sendViaWebhook(ctx, webhookURL, text)
	}

	contentJSON, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return NewNonRetryableError("marshal_content", 0, err)
	}
	_, err = a.sendRawMessage(ctx, cfg, msg, "text", string(contentJSON))
	return err
}

// SendInteractiveCard delivers a Feishu interactive card message (used for employee handoff notifications).
func (a *FeishuAdapter) SendInteractiveCard(ctx context.Context, cfg ChannelConfig, receiveIDType, receiveID string, cardPayload map[string]any) error {
	cardBytes, err := json.Marshal(cardPayload)
	if err != nil {
		return NewNonRetryableError("marshal_card", 0, err)
	}
	msg := OutboundMessage{
		ExternalUserID: receiveID,
		Metadata: map[string]any{
			"receive_id_type": cmp.Or(strings.TrimSpace(receiveIDType), "open_id"),
		},
	}
	_, err = a.sendRawMessage(ctx, cfg, msg, "interactive", string(cardBytes))
	return err
}

func (a *FeishuAdapter) sendRawMessage(ctx context.Context, cfg ChannelConfig, msg OutboundMessage, msgType, content string) (string, error) {
	token, err := a.resolveTenantAccessToken(ctx, cfg)
	if err != nil {
		return "", err
	}
	baseURL := a.resolveAPIBaseURL(cfg)

	replyID := cmp.Or(strings.TrimSpace(msg.ReplyToEventID), stringFromMap(msg.Metadata, "message_id"))
	if replyID != "" && feishuSafeIDRegexp.MatchString(replyID) {
		replyInThread := false
		if msg.Metadata != nil {
			if b, ok := msg.Metadata["reply_in_thread"].(bool); ok && b {
				replyInThread = true
			}
		}
		if !replyInThread && stringFromMap(msg.Metadata, "thread_id") != "" {
			replyInThread = true
		}
		endpoint := fmt.Sprintf("%s/open-apis/im/v1/messages/%s/reply", baseURL, url.PathEscape(replyID))
		reqPayload := map[string]any{
			"msg_type": msgType,
			"content":  content,
		}
		if replyInThread {
			reqPayload["reply_in_thread"] = true
		}
		body, rErr := a.http.postJSON(ctx, endpoint, map[string]string{
			"Authorization": "Bearer " + token,
		}, reqPayload, "feishu reply message")
		if rErr == nil {
			msgID, apiErr := parseFeishuSendResponse(body, "feishu reply message")
			if apiErr == nil {
				return msgID, nil
			}
			// Fall back to direct send only for known non-replyable/recalled message errors when a target exists.
			if !isFeishuReplyFallbackError(apiErr) || strings.TrimSpace(msg.ExternalUserID) == "" {
				return "", apiErr
			}
		} else if !isFeishuReplyFallbackError(rErr) || strings.TrimSpace(msg.ExternalUserID) == "" {
			return "", rErr
		}
	}

	receiveID := strings.TrimSpace(msg.ExternalUserID)
	if receiveID == "" {
		return "", NewNonRetryableError("missing_external_user_id", 0, errors.New("feishu im/v1/messages requires external_user_id"))
	}
	receiveIDType := cmp.Or(stringFromMap(msg.Metadata, "receive_id_type"), "open_id")

	endpoint := fmt.Sprintf("%s/open-apis/im/v1/messages?receive_id_type=%s", baseURL, url.QueryEscape(receiveIDType))
	body, err := a.http.postJSON(ctx, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, map[string]string{
		"receive_id": receiveID,
		"msg_type":   msgType,
		"content":    content,
	}, "feishu send message")
	if err != nil {
		return "", err
	}
	return parseFeishuSendResponse(body, "feishu send message")
}

func isFeishuReplyFallbackError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "code=230071") || strings.Contains(s, "code=230019") || strings.Contains(s, "code=230054")
}

// StartStream creates a CardKit v1 streaming card (Card JSON 2.0) and posts it to the target conversation/thread.
func (a *FeishuAdapter) StartStream(ctx context.Context, cfg ChannelConfig, target OutboundMessage) (string, error) {
	if strings.TrimSpace(cfg.WebhookURL) != "" {
		return "", errors.New("feishu custom webhook does not support CardKit streaming")
	}
	token, err := a.resolveTenantAccessToken(ctx, cfg)
	if err != nil {
		return "", err
	}
	baseURL := a.resolveAPIBaseURL(cfg)

	cardDataBytes, err := json.Marshal(map[string]any{
		"schema": "2.0",
		"config": map[string]any{
			"streaming_mode": true,
			"summary": map[string]any{
				"content": "",
			},
		},
		"body": map[string]any{
			"elements": []map[string]any{
				{
					"tag":        "markdown",
					"element_id": "streaming_content",
					"content":    "",
				},
			},
		},
	})
	if err != nil {
		return "", err
	}

	createEndpoint := baseURL + "/open-apis/cardkit/v1/cards"
	body, err := a.http.postJSON(ctx, createEndpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, map[string]string{
		"type": "card_json",
		"data": string(cardDataBytes),
	}, "feishu cardkit create")
	if err != nil {
		return "", err
	}

	var createResp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			CardID string `json:"card_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &createResp); err != nil {
		return "", fmt.Errorf("feishu cardkit create parse: %w", err)
	}
	if createResp.Code != 0 {
		return "", classifyFeishuCode(createResp.Code, createResp.Msg, "feishu cardkit create")
	}
	cardID := strings.TrimSpace(createResp.Data.CardID)
	if !feishuSafeIDRegexp.MatchString(cardID) {
		return "", fmt.Errorf("invalid card_id returned: %q", cardID)
	}

	msgContent, err := json.Marshal(map[string]any{
		"type": "card",
		"data": map[string]string{"card_id": cardID},
	})
	if err != nil {
		return "", err
	}
	if _, err := a.sendRawMessage(ctx, cfg, target, "interactive", string(msgContent)); err != nil {
		return "", err
	}

	now := time.Now()
	a.mu.Lock()
	a.reapExpiredStreamsLocked(now)
	a.streamStates[cardID] = &feishuStreamState{seq: 0, updatedAt: now}
	a.mu.Unlock()
	return cardID, nil
}

// SendStreamChunk updates the streaming markdown element of an active CardKit v1 card with full cumulative content.
func (a *FeishuAdapter) SendStreamChunk(ctx context.Context, cfg ChannelConfig, _ OutboundMessage, streamID, content string) error {
	if !feishuSafeIDRegexp.MatchString(streamID) {
		return NewNonRetryableError("invalid_stream_id", 0, errors.New("invalid card_id"))
	}
	token, err := a.resolveTenantAccessToken(ctx, cfg)
	if err != nil {
		return err
	}
	baseURL := a.resolveAPIBaseURL(cfg)
	seq := a.nextStreamSeq(streamID, false)

	endpoint := fmt.Sprintf("%s/open-apis/cardkit/v1/cards/%s/elements/streaming_content/content",
		baseURL, url.PathEscape(streamID))
	body, err := a.http.doJSON(ctx, http.MethodPut, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, map[string]any{
		"content":  content,
		"sequence": seq,
	}, "feishu cardkit update content")
	if err != nil {
		return err
	}
	return checkFeishuAPIResponse(body, "feishu cardkit update content")
}

// EndStream flushes the final content (when provided) and closes CardKit streaming_mode.
func (a *FeishuAdapter) EndStream(ctx context.Context, cfg ChannelConfig, target OutboundMessage, streamID, finalContent string) error {
	if !feishuSafeIDRegexp.MatchString(streamID) {
		return NewNonRetryableError("invalid_stream_id", 0, errors.New("invalid card_id"))
	}
	if strings.TrimSpace(finalContent) != "" {
		if err := a.SendStreamChunk(ctx, cfg, target, streamID, finalContent); err != nil {
			a.deleteStreamState(streamID)
			return err
		}
	}
	token, err := a.resolveTenantAccessToken(ctx, cfg)
	if err != nil {
		a.deleteStreamState(streamID)
		return err
	}
	baseURL := a.resolveAPIBaseURL(cfg)
	seq := a.nextStreamSeq(streamID, true)

	settingsJSON := `{"config":{"streaming_mode":false}}`
	endpoint := fmt.Sprintf("%s/open-apis/cardkit/v1/cards/%s/settings", baseURL, url.PathEscape(streamID))
	body, err := a.http.doJSON(ctx, http.MethodPatch, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, map[string]any{
		"settings": settingsJSON,
		"sequence": seq,
	}, "feishu cardkit close stream")
	if err != nil {
		return err
	}
	return checkFeishuAPIResponse(body, "feishu cardkit close stream")
}

func (a *FeishuAdapter) nextStreamSeq(streamID string, remove bool) int {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reapExpiredStreamsLocked(now)
	st, ok := a.streamStates[streamID]
	if !ok {
		st = &feishuStreamState{seq: 0, updatedAt: now}
		a.streamStates[streamID] = st
	}
	st.seq++
	st.updatedAt = now
	seq := st.seq
	if remove {
		delete(a.streamStates, streamID)
	}
	return seq
}

func (a *FeishuAdapter) deleteStreamState(streamID string) {
	a.mu.Lock()
	delete(a.streamStates, streamID)
	a.mu.Unlock()
}

func (a *FeishuAdapter) reapExpiredStreamsLocked(now time.Time) {
	for id, st := range a.streamStates {
		if now.Sub(st.updatedAt) > feishuStreamTTL {
			delete(a.streamStates, id)
		}
	}
}

// DownloadFile fetches an inbound Feishu/Lark image or file resource capped at 20 MiB.
func (a *FeishuAdapter) DownloadFile(ctx context.Context, cfg ChannelConfig, msg InboundMessage) ([]byte, string, string, error) {
	msgID := strings.TrimSpace(msg.MessageID)
	fileKey := strings.TrimSpace(msg.FileKey)
	if !feishuSafeIDRegexp.MatchString(msgID) || !feishuSafeIDRegexp.MatchString(fileKey) {
		return nil, "", "", NewNonRetryableError("invalid_resource_id", http.StatusBadRequest, errors.New("invalid feishu message_id or file_key"))
	}
	token, err := a.resolveTenantAccessToken(ctx, cfg)
	if err != nil {
		return nil, "", "", err
	}
	baseURL := a.resolveAPIBaseURL(cfg)

	resType := "file"
	if strings.EqualFold(strings.TrimSpace(msg.MsgType), "image") {
		resType = "image"
	}
	endpoint := fmt.Sprintf("%s/open-apis/im/v1/messages/%s/resources/%s?type=%s",
		baseURL, url.PathEscape(msgID), url.PathEscape(fileKey), url.QueryEscape(resType))
	raw, contentType, contentDisp, err := a.http.getRaw(ctx, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, maxDownloadFileBytes, "feishu download resource")
	if err != nil {
		return nil, "", "", err
	}

	filename := extractDispositionFilename(contentDisp)
	if filename == "" {
		filename = cmp.Or(strings.TrimSpace(msg.FileName), fileKey)
	}
	return raw, filepath.Base(filename), contentType, nil
}

func extractDispositionFilename(disp string) string {
	trimmed := strings.TrimSpace(disp)
	if trimmed == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(trimmed)
	if err == nil {
		if name := strings.TrimSpace(params["filename"]); name != "" {
			return name
		}
	}
	// Fallback for raw filename*=UTF-8''... if ParseMediaType didn't decode.
	for part := range strings.SplitSeq(trimmed, ";") {
		p := strings.TrimSpace(part)
		lower := strings.ToLower(p)
		if strings.HasPrefix(lower, "filename*=") {
			val := strings.TrimSpace(p[len("filename*="):])
			if _, encoded, ok := strings.Cut(val, "''"); ok {
				if decoded, uErr := url.PathUnescape(strings.Trim(encoded, `"`)); uErr == nil && decoded != "" {
					return decoded
				}
			}
		}
	}
	return ""
}

func (a *FeishuAdapter) sendViaWebhook(ctx context.Context, webhookURL, text string) error {
	payload := map[string]any{
		"msg_type": "text",
		"content": map[string]string{
			"text": text,
		},
	}
	body, err := a.http.postJSON(ctx, webhookURL, nil, payload, "feishu webhook send")
	if err != nil {
		return err
	}
	return checkFeishuAPIResponse(body, "feishu webhook send")
}
