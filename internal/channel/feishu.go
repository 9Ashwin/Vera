package channel

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultFeishuAPIBaseURL = "https://open.feishu.cn"
	defaultLarkAPIBaseURL   = "https://open.larksuite.com"
	feishuTokenRefreshLead  = 5 * time.Minute
	feishuBotInfoCacheTTL   = 30 * time.Minute
	feishuStreamTTL         = 10 * time.Minute
)

var feishuSafeIDRegexp = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

var (
	_ Adapter        = (*FeishuAdapter)(nil)
	_ StreamSender   = (*FeishuAdapter)(nil)
	_ FileDownloader = (*FeishuAdapter)(nil)
)

type cachedFeishuToken struct {
	token     string
	expiresAt time.Time
}

type cachedFeishuBotInfo struct {
	openID    string
	expiresAt time.Time
}

type feishuStreamState struct {
	seq       int
	updatedAt time.Time
}

// FeishuAdapter handles inbound events, outbound replies, CardKit v1 streaming,
// and resource downloads for Feishu ("feishu") and Lark ("lark").
type FeishuAdapter struct {
	channelType    string
	defaultBaseURL string
	http           httpSender

	mu           sync.Mutex
	tokenCache   map[string]cachedFeishuToken
	botCache     map[string]cachedFeishuBotInfo
	streamStates map[string]*feishuStreamState
}

// NewFeishuAdapter constructs a Feishu adapter. If httpClient is nil, an SSRF-safe HTTP client is used.
func NewFeishuAdapter(httpClient *http.Client) *FeishuAdapter {
	return newFeishuFamilyAdapter(TypeFeishu, defaultFeishuAPIBaseURL, httpClient)
}

// NewLarkAdapter constructs a Lark international adapter. If httpClient is nil, an SSRF-safe HTTP client is used.
func NewLarkAdapter(httpClient *http.Client) *FeishuAdapter {
	return newFeishuFamilyAdapter(TypeLark, defaultLarkAPIBaseURL, httpClient)
}

func newFeishuFamilyAdapter(channelType, defaultBaseURL string, httpClient *http.Client) *FeishuAdapter {
	return &FeishuAdapter{
		channelType:    channelType,
		defaultBaseURL: defaultBaseURL,
		http:           newHTTPSender(httpClient),
		tokenCache:     make(map[string]cachedFeishuToken),
		botCache:       make(map[string]cachedFeishuBotInfo),
		streamStates:   make(map[string]*feishuStreamState),
	}
}

// Type returns TypeFeishu ("feishu") or TypeLark ("lark").
func (a *FeishuAdapter) Type() string {
	return a.channelType
}

func (a *FeishuAdapter) resolveAPIBaseURL(cfg ChannelConfig) string {
	return strings.TrimRight(cmp.Or(strings.TrimSpace(cfg.APIBaseURL), a.defaultBaseURL), "/")
}

type feishuMention struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	ID   struct {
		OpenID  string `json:"open_id"`
		UserID  string `json:"user_id"`
		UnionID string `json:"union_id"`
	} `json:"id"`
}

type feishuWebhookPayload struct {
	Schema    string `json:"schema"`
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Token     string `json:"token"`
	Encrypt   string `json:"encrypt"`

	Header struct {
		EventID    string `json:"event_id"`
		EventType  string `json:"event_type"`
		CreateTime string `json:"create_time"`
		Token      string `json:"token"`
		AppID      string `json:"app_id"`
		TenantKey  string `json:"tenant_key"`
	} `json:"header"`

	Event struct {
		Sender struct {
			SenderID struct {
				OpenID  string `json:"open_id"`
				UserID  string `json:"user_id"`
				UnionID string `json:"union_id"`
			} `json:"sender_id"`
			SenderType string `json:"sender_type"`
			TenantKey  string `json:"tenant_key"`
		} `json:"sender"`
		Message struct {
			MessageID   string          `json:"message_id"`
			RootID      string          `json:"root_id"`
			ParentID    string          `json:"parent_id"`
			ThreadID    string          `json:"thread_id"`
			ChatID      string          `json:"chat_id"`
			ChatType    string          `json:"chat_type"`
			MessageType string          `json:"message_type"`
			Content     string          `json:"content"`
			CreateTime  string          `json:"create_time"`
			Mentions    []feishuMention `json:"mentions"`
		} `json:"message"`
	} `json:"event"`

	// Simplified Vera webhook fallback fields (used by integration tests and lightweight webhook callers).
	ExternalID string `json:"external_id"`
	UserID     string `json:"user_id"`
	OpenID     string `json:"open_id"`
	UserName   string `json:"user_name"`
	SenderName string `json:"sender_name"`
	Message    string `json:"message"`
	Text       string `json:"text"`
	Content    string `json:"content"`
	EventID    string `json:"event_id"`
	MessageID  string `json:"message_id"`
	MsgType    string `json:"msg_type"`
}

// ParseWebhook parses Feishu/Lark URL verification challenges, AES-256-CBC encrypted events,
// native v2 im.message.receive_v1 events, and simplified webhook JSON payloads.
func (a *FeishuAdapter) ParseWebhook(ctx context.Context, cfg ChannelConfig, headers http.Header, body []byte) (ParseResult, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ParseResult{}, fmt.Errorf("%w: empty body", ErrInvalidPayload)
	}

	if err := verifyFeishuSignature(cfg.EncryptKey, headers, trimmed); err != nil {
		return ParseResult{}, err
	}

	var envelope struct {
		Encrypt string `json:"encrypt"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err == nil && strings.TrimSpace(envelope.Encrypt) != "" {
		if strings.TrimSpace(cfg.EncryptKey) == "" {
			return ParseResult{}, fmt.Errorf("%w: encrypted payload requires encrypt_key", ErrInvalidPayload)
		}
		decrypted, err := decryptFeishuEvent(cfg.EncryptKey, envelope.Encrypt)
		if err != nil {
			return ParseResult{}, fmt.Errorf("%w: decrypt payload: %w", ErrInvalidPayload, err)
		}
		trimmed = bytes.TrimSpace(decrypted)
	}

	var payload feishuWebhookPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return ParseResult{}, fmt.Errorf("%w: %w", ErrInvalidPayload, err)
	}

	// 1. URL verification challenge (supports both {"type":"url_verification","challenge":"..."} and {"challenge":"..."}).
	if payload.Type == "url_verification" || strings.TrimSpace(payload.Challenge) != "" {
		if err := verifyFeishuToken(cfg.VerificationToken, cmp.Or(payload.Token, payload.Header.Token)); err != nil {
			return ParseResult{}, err
		}
		respBytes, err := json.Marshal(map[string]string{
			"challenge": payload.Challenge,
		})
		if err != nil {
			return ParseResult{}, err
		}
		return ParseResult{
			ChallengeResponse:    respBytes,
			ChallengeContentType: "application/json",
		}, nil
	}

	// 2. Validate VerificationToken when configured on the channel.
	if err := verifyFeishuToken(cfg.VerificationToken, cmp.Or(payload.Header.Token, payload.Token)); err != nil {
		return ParseResult{}, err
	}

	// 3. Native Feishu v2 event schema.
	isV2Event := payload.Schema == "2.0" ||
		strings.TrimSpace(payload.Header.EventType) != "" ||
		strings.TrimSpace(payload.Event.Message.MessageID) != ""
	if isV2Event {
		return a.parseNativeV2Event(ctx, cfg, &payload, trimmed)
	}

	// 4. Simplified Vera webhook JSON fallback.
	msgText := strings.TrimSpace(cmp.Or(payload.Message, payload.Text, payload.Content))
	if msgText == "" {
		return ParseResult{}, ErrEmptyMessage
	}
	extUserID := strings.TrimSpace(cmp.Or(payload.ExternalID, payload.UserID, payload.OpenID))
	extUserName := strings.TrimSpace(cmp.Or(payload.UserName, payload.SenderName))
	extEventID := strings.TrimSpace(cmp.Or(payload.EventID, payload.MessageID))

	return ParseResult{
		Messages: []InboundMessage{{
			ChannelType:      a.channelType,
			ExternalEventID:  extEventID,
			ExternalUserID:   extUserID,
			ExternalUserName: extUserName,
			Text:             msgText,
			MsgType:          cmp.Or(strings.TrimSpace(payload.MsgType), "text"),
			RawPayload:       cloneRawPayload(trimmed),
			ReceivedAt:       time.Now().UTC(),
		}},
	}, nil
}

type feishuEventInput struct {
	EventID    string
	EventType  string
	CreateTime string
	SenderType string
	OpenID     string
	UserID     string
	UnionID    string
	MessageID  string
	RootID     string
	ParentID   string
	ThreadID   string
	ChatID     string
	ChatType   string
	MsgType    string
	Content    string
	MsgTime    string
	Mentions   []feishuMention
}

func (a *FeishuAdapter) parseNativeV2Event(ctx context.Context, cfg ChannelConfig, payload *feishuWebhookPayload, raw []byte) (ParseResult, error) {
	in := feishuEventInput{
		EventID:    payload.Header.EventID,
		EventType:  payload.Header.EventType,
		CreateTime: payload.Header.CreateTime,
		SenderType: payload.Event.Sender.SenderType,
		OpenID:     payload.Event.Sender.SenderID.OpenID,
		UserID:     payload.Event.Sender.SenderID.UserID,
		UnionID:    payload.Event.Sender.SenderID.UnionID,
		MessageID:  payload.Event.Message.MessageID,
		RootID:     payload.Event.Message.RootID,
		ParentID:   payload.Event.Message.ParentID,
		ThreadID:   payload.Event.Message.ThreadID,
		ChatID:     payload.Event.Message.ChatID,
		ChatType:   payload.Event.Message.ChatType,
		MsgType:    payload.Event.Message.MessageType,
		Content:    payload.Event.Message.Content,
		MsgTime:    payload.Event.Message.CreateTime,
		Mentions:   payload.Event.Message.Mentions,
	}
	msg, accepted, err := a.convertV2Event(ctx, cfg, in, raw)
	if err != nil {
		return ParseResult{}, err
	}
	if !accepted {
		return ParseResult{}, nil
	}
	return ParseResult{Messages: []InboundMessage{msg}}, nil
}

func (a *FeishuAdapter) convertV2Event(ctx context.Context, cfg ChannelConfig, in feishuEventInput, raw []byte) (InboundMessage, bool, error) {
	eventType := strings.TrimSpace(in.EventType)
	if eventType != "" && eventType != "im.message.receive_v1" {
		return InboundMessage{}, false, nil
	}
	// Ignore bot/app self-echoes.
	if strings.EqualFold(strings.TrimSpace(in.SenderType), "app") {
		return InboundMessage{}, false, nil
	}

	chatType := strings.ToLower(strings.TrimSpace(in.ChatType))
	if chatType == "group" || chatType == "topic_group" {
		hasCreds := strings.TrimSpace(cfg.AppID) != "" && strings.TrimSpace(cfg.AppSecret) != ""
		if hasCreds || len(in.Mentions) > 0 {
			botOpenID, err := a.GetBotOpenID(ctx, cfg)
			if err != nil || botOpenID == "" {
				// Fail closed in group chats when the bot identity cannot be verified.
				return InboundMessage{}, false, nil
			}
			mentionedBot := false
			for _, m := range in.Mentions {
				if strings.TrimSpace(m.ID.OpenID) == botOpenID {
					mentionedBot = true
					break
				}
			}
			if !mentionedBot {
				return InboundMessage{}, false, nil
			}
		}
	}

	msgText, fileKey, fileName, normType := parseFeishuMessageContent(in.MsgType, in.Content, in.Mentions)
	if msgText == "" && fileKey == "" {
		return InboundMessage{}, false, ErrEmptyMessage
	}

	extUserID := cmp.Or(
		strings.TrimSpace(in.OpenID),
		strings.TrimSpace(in.UserID),
		strings.TrimSpace(in.UnionID),
	)
	extEventID := cmp.Or(
		strings.TrimSpace(in.EventID),
		strings.TrimSpace(in.MessageID),
	)
	receivedAt := parseFeishuTimestamp(cmp.Or(in.MsgTime, in.CreateTime))

	return InboundMessage{
		ChannelType:     a.channelType,
		ExternalEventID: extEventID,
		ExternalUserID:  extUserID,
		Text:            msgText,
		MsgType:         cmp.Or(normType, "text"),
		ChatID:          strings.TrimSpace(in.ChatID),
		ChatType:        chatType,
		MessageID:       strings.TrimSpace(in.MessageID),
		RootID:          strings.TrimSpace(in.RootID),
		ThreadID:        strings.TrimSpace(in.ThreadID),
		FileKey:         fileKey,
		FileName:        fileName,
		RawPayload:      cloneRawPayload(raw),
		ReceivedAt:      receivedAt,
	}, true, nil
}

// GetBotOpenID resolves and caches the bot's own open_id via GET /open-apis/bot/v3/info.
func (a *FeishuAdapter) GetBotOpenID(ctx context.Context, cfg ChannelConfig) (string, error) {
	baseURL := a.resolveAPIBaseURL(cfg)
	appID := strings.TrimSpace(cfg.AppID)
	cacheKey := baseURL + "|" + appID

	now := time.Now()
	if appID != "" {
		a.mu.Lock()
		cached, ok := a.botCache[cacheKey]
		a.mu.Unlock()
		if ok && now.Before(cached.expiresAt) && cached.openID != "" {
			return cached.openID, nil
		}
	}

	token, err := a.resolveTenantAccessToken(ctx, cfg)
	if err != nil {
		return "", err
	}
	endpoint := baseURL + "/open-apis/bot/v3/info"
	body, err := a.http.doJSON(ctx, http.MethodGet, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, nil, "feishu bot info")
	if err != nil {
		return "", err
	}
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Bot  struct {
			OpenID string `json:"open_id"`
		} `json:"bot"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("feishu bot info parse: %w", err)
	}
	if resp.Code != 0 {
		return "", classifyFeishuCode(resp.Code, resp.Msg, "feishu bot info")
	}
	openID := strings.TrimSpace(resp.Bot.OpenID)
	if openID == "" {
		return "", errors.New("feishu bot info returned empty open_id")
	}
	if appID != "" {
		a.mu.Lock()
		a.botCache[cacheKey] = cachedFeishuBotInfo{
			openID:    openID,
			expiresAt: now.Add(feishuBotInfoCacheTTL),
		}
		a.mu.Unlock()
	}
	return openID, nil
}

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

func (a *FeishuAdapter) resolveTenantAccessToken(ctx context.Context, cfg ChannelConfig) (string, error) {
	if token := strings.TrimSpace(cfg.AccessToken); token != "" {
		return token, nil
	}
	appID := strings.TrimSpace(cfg.AppID)
	appSecret := strings.TrimSpace(cfg.AppSecret)
	if appID == "" || appSecret == "" {
		return "", NewNonRetryableError("missing_feishu_credentials", 0, errors.New("feishu requires webhook_url, access_token, or app_id+app_secret"))
	}
	baseURL := a.resolveAPIBaseURL(cfg)
	cacheKey := baseURL + "|" + appID

	now := time.Now()
	a.mu.Lock()
	cached, ok := a.tokenCache[cacheKey]
	a.mu.Unlock()
	if ok && now.Before(cached.expiresAt) && cached.token != "" {
		return cached.token, nil
	}

	token, expireSec, err := a.fetchTenantAccessToken(ctx, baseURL, appID, appSecret)
	if err != nil {
		return "", err
	}
	if expireSec <= 0 {
		expireSec = 7200
	}
	ttl := max(time.Duration(expireSec)*time.Second-feishuTokenRefreshLead, 30*time.Second)

	a.mu.Lock()
	a.tokenCache[cacheKey] = cachedFeishuToken{
		token:     token,
		expiresAt: now.Add(ttl),
	}
	a.mu.Unlock()
	return token, nil
}

func (a *FeishuAdapter) fetchTenantAccessToken(ctx context.Context, baseURL, appID, appSecret string) (string, int, error) {
	endpoint := baseURL + "/open-apis/auth/v3/tenant_access_token/internal"
	body, err := a.http.postJSON(ctx, endpoint, nil, map[string]string{
		"app_id":     strings.TrimSpace(appID),
		"app_secret": strings.TrimSpace(appSecret),
	}, "feishu tenant_access_token")
	if err != nil {
		return "", 0, err
	}
	var resp struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", 0, fmt.Errorf("feishu tenant_access_token parse: %w", err)
	}
	if resp.Code != 0 {
		return "", 0, classifyFeishuCode(resp.Code, resp.Msg, "feishu tenant_access_token")
	}
	if strings.TrimSpace(resp.TenantAccessToken) == "" {
		return "", 0, NewNonRetryableError("feishu_empty_token", 0, errors.New("empty tenant_access_token returned"))
	}
	return strings.TrimSpace(resp.TenantAccessToken), resp.Expire, nil
}

func parseFeishuSendResponse(body []byte, action string) (string, error) {
	if err := checkFeishuAPIResponse(body, action); err != nil {
		return "", err
	}
	var resp struct {
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &resp)
	return strings.TrimSpace(resp.Data.MessageID), nil
}

func checkFeishuAPIResponse(body []byte, action string) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	var resp struct {
		Code       int    `json:"code"`
		Msg        string `json:"msg"`
		StatusCode int    `json:"StatusCode"`
		StatusMsg  string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		// Non-JSON 2xx responses (e.g., proxy/mock OK) are treated as success.
		return nil
	}
	if resp.Code != 0 {
		return classifyFeishuCode(resp.Code, resp.Msg, action)
	}
	if resp.StatusCode != 0 {
		return classifyFeishuCode(resp.StatusCode, resp.StatusMsg, action)
	}
	return nil
}

func classifyFeishuCode(code int, msg, action string) error {
	err := fmt.Errorf("%s failed (code=%d): %s", action, code, strings.TrimSpace(msg))
	// Rate limit / transient server error codes remain retryable.
	switch code {
	case 99991400, 11232, 99991403:
		return err
	}
	// Known invalid credentials, invalid token, bad params, or webhook signature errors are permanent.
	switch {
	case code == 19021 || code == 19022 || code == 19024:
		return NewNonRetryableError(action, 0, err)
	case code >= 10000 && code < 20000:
		return NewNonRetryableError(action, 0, err)
	case code >= 230000 && code < 231000:
		return NewNonRetryableError(action, 0, err)
	case code == 99991663 || code == 99991668 || code == 99991672:
		return NewNonRetryableError(action, 0, err)
	default:
		return err
	}
}

func verifyFeishuToken(expected, provided string) error {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return nil
	}
	provided = strings.TrimSpace(provided)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		return ErrInvalidVerificationToken
	}
	return nil
}

func verifyFeishuSignature(encryptKey string, headers http.Header, rawBody []byte) error {
	key := strings.TrimSpace(encryptKey)
	if key == "" || headers == nil {
		return nil
	}
	sig := strings.TrimSpace(headers.Get("X-Lark-Signature"))
	if sig == "" {
		return nil
	}
	ts := headers.Get("X-Lark-Request-Timestamp")
	nonce := headers.Get("X-Lark-Request-Nonce")
	sum := sha256.Sum256([]byte(ts + nonce + key + string(rawBody)))
	expected := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(expected)) != 1 {
		return ErrInvalidVerificationToken
	}
	return nil
}

func decryptFeishuEvent(encryptKey, encrypted string) ([]byte, error) {
	cipherRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	if len(cipherRaw) < aes.BlockSize || len(cipherRaw)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext block length")
	}
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	iv := cipherRaw[:aes.BlockSize]
	ciphertext := cipherRaw[aes.BlockSize:]
	if len(ciphertext) == 0 {
		return nil, errors.New("empty ciphertext body")
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	return pkcs7Unpad(plain, aes.BlockSize)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("invalid padded length")
	}
	padLen := int(data[len(data)-1])
	if padLen == 0 || padLen > blockSize || padLen > len(data) {
		return nil, errors.New("invalid padding byte")
	}
	for _, b := range data[len(data)-padLen:] {
		if int(b) != padLen {
			return nil, errors.New("corrupt padding bytes")
		}
	}
	return data[:len(data)-padLen], nil
}

var feishuMentionPlaceholderRegexp = regexp.MustCompile(`@_user_\d+\s*`)

func parseFeishuMessageContent(msgType, rawContent string, mentions []feishuMention) (text, fileKey, fileName, normalizedType string) {
	normType := strings.ToLower(strings.TrimSpace(msgType))
	if normType == "" {
		normType = "text"
	}
	trimmed := strings.TrimSpace(rawContent)
	if trimmed == "" {
		return "", "", "", normType
	}

	switch normType {
	case "image":
		var imgObj struct {
			ImageKey string `json:"image_key"`
		}
		if json.Unmarshal([]byte(trimmed), &imgObj) == nil && strings.TrimSpace(imgObj.ImageKey) != "" {
			key := strings.TrimSpace(imgObj.ImageKey)
			return "[图片]", key, key + ".png", "image"
		}
	case "file":
		var fileObj struct {
			FileKey  string `json:"file_key"`
			FileName string `json:"file_name"`
		}
		if json.Unmarshal([]byte(trimmed), &fileObj) == nil && strings.TrimSpace(fileObj.FileKey) != "" {
			key := strings.TrimSpace(fileObj.FileKey)
			name := cmp.Or(strings.TrimSpace(fileObj.FileName), key)
			return "[文件: " + name + "]", key, name, "file"
		}
	case "post":
		txt, imgKey := extractFeishuPostContent(trimmed)
		txt = stripFeishuMentions(txt, mentions)
		if imgKey != "" {
			if txt == "" {
				txt = "[图文消息]"
			}
			return txt, imgKey, imgKey + ".png", "post"
		}
		if txt != "" {
			return txt, "", "", "post"
		}
	default:
		var textObj struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(trimmed), &textObj) == nil && strings.TrimSpace(textObj.Text) != "" {
			return stripFeishuMentions(textObj.Text, mentions), "", "", normType
		}
	}

	return stripFeishuMentions(trimmed, mentions), "", "", normType
}

func extractFeishuPostContent(rawContent string) (string, string) {
	var rawMap map[string]any
	if err := json.Unmarshal([]byte(rawContent), &rawMap); err != nil {
		return "", ""
	}
	var root map[string]any
	if _, hasContent := rawMap["content"]; hasContent {
		root = rawMap
	} else {
		for _, v := range rawMap {
			if localized, ok := v.(map[string]any); ok {
				root = localized
				break
			}
		}
	}
	if root == nil {
		return "", ""
	}
	var lines []string
	var firstImageKey string
	if title, _ := root["title"].(string); strings.TrimSpace(title) != "" {
		lines = append(lines, strings.TrimSpace(title))
	}
	if rows, ok := root["content"].([]any); ok {
		for _, r := range rows {
			elems, ok := r.([]any)
			if !ok {
				continue
			}
			var lineBuf strings.Builder
			for _, elem := range elems {
				m, ok := elem.(map[string]any)
				if !ok {
					continue
				}
				tag, _ := m["tag"].(string)
				switch tag {
				case "text", "a":
					if t, _ := m["text"].(string); t != "" {
						lineBuf.WriteString(t)
					}
				case "img":
					if firstImageKey == "" {
						if k, _ := m["image_key"].(string); strings.TrimSpace(k) != "" {
							firstImageKey = strings.TrimSpace(k)
						}
					}
				case "media":
					if firstImageKey == "" {
						if k, _ := m["file_key"].(string); strings.TrimSpace(k) != "" {
							firstImageKey = strings.TrimSpace(k)
						}
					}
				}
			}
			if line := strings.TrimSpace(lineBuf.String()); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), firstImageKey
}

func stripFeishuMentions(text string, mentions []feishuMention) string {
	out := text
	for _, m := range mentions {
		if key := strings.TrimSpace(m.Key); key != "" {
			out = strings.ReplaceAll(out, key+" ", "")
			out = strings.ReplaceAll(out, key, "")
		}
	}
	out = feishuMentionPlaceholderRegexp.ReplaceAllString(out, "")
	return strings.TrimSpace(out)
}

func parseFeishuTimestamp(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now().UTC()
	}
	val, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || val <= 0 {
		return time.Now().UTC()
	}
	// Feishu v2 create_time is epoch milliseconds (13 digits); accept seconds too.
	if val >= 1_000_000_000_000 {
		return time.UnixMilli(val).UTC()
	}
	return time.Unix(val, 0).UTC()
}
