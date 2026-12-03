package channel

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultFeishuAPIBaseURL = "https://open.feishu.cn"

// FeishuAdapter handles inbound webhooks and outbound messaging for Feishu / Lark.
type FeishuAdapter struct {
	http httpSender
}

// NewFeishuAdapter constructs a Feishu adapter. If httpClient is nil, an SSRF-safe HTTP client is used.
func NewFeishuAdapter(httpClient *http.Client) *FeishuAdapter {
	return &FeishuAdapter{
		http: newHTTPSender(httpClient),
	}
}

// Type returns TypeFeishu ("feishu").
func (a *FeishuAdapter) Type() string {
	return TypeFeishu
}

type feishuWebhookPayload struct {
	Schema    string `json:"schema"`
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Token     string `json:"token"`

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
		} `json:"sender"`
		Message struct {
			MessageID   string `json:"message_id"`
			ChatID      string `json:"chat_id"`
			ChatType    string `json:"chat_type"`
			MessageType string `json:"message_type"`
			Content     string `json:"content"`
			CreateTime  string `json:"create_time"`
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

// ParseWebhook parses Feishu URL verification challenges, native v2 im.message.receive_v1 events,
// and Vera's simplified webhook JSON payloads.
func (a *FeishuAdapter) ParseWebhook(_ context.Context, cfg ChannelConfig, _ http.Header, body []byte) (ParseResult, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ParseResult{}, fmt.Errorf("%w: empty body", ErrInvalidPayload)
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
		eventType := strings.TrimSpace(payload.Header.EventType)
		if eventType != "" && eventType != "im.message.receive_v1" {
			return ParseResult{}, nil
		}
		// Ignore bot/app self-echoes.
		if strings.EqualFold(strings.TrimSpace(payload.Event.Sender.SenderType), "app") {
			return ParseResult{}, nil
		}

		msgText := extractFeishuContentText(payload.Event.Message.Content)
		if msgText == "" {
			return ParseResult{}, ErrEmptyMessage
		}
		extUserID := cmp.Or(
			strings.TrimSpace(payload.Event.Sender.SenderID.OpenID),
			strings.TrimSpace(payload.Event.Sender.SenderID.UserID),
			strings.TrimSpace(payload.Event.Sender.SenderID.UnionID),
		)
		extEventID := cmp.Or(
			strings.TrimSpace(payload.Header.EventID),
			strings.TrimSpace(payload.Event.Message.MessageID),
		)
		receivedAt := parseFeishuTimestamp(cmp.Or(payload.Event.Message.CreateTime, payload.Header.CreateTime))
		return ParseResult{
			Messages: []InboundMessage{{
				ChannelType:     TypeFeishu,
				ExternalEventID: extEventID,
				ExternalUserID:  extUserID,
				Text:            msgText,
				MsgType:         cmp.Or(strings.TrimSpace(payload.Event.Message.MessageType), "text"),
				RawPayload:      cloneRawPayload(trimmed),
				ReceivedAt:      receivedAt,
			}},
		}, nil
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
			ChannelType:      TypeFeishu,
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

// Send delivers an outbound message via Feishu bot WebhookURL or Open API im/v1/messages.
func (a *FeishuAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return NewNonRetryableError("empty_message", 0, ErrEmptyMessage)
	}

	if webhookURL := strings.TrimSpace(cfg.WebhookURL); webhookURL != "" {
		return a.sendViaWebhook(ctx, webhookURL, text)
	}

	token := strings.TrimSpace(cfg.AccessToken)
	baseURL := strings.TrimRight(cmp.Or(strings.TrimSpace(cfg.APIBaseURL), defaultFeishuAPIBaseURL), "/")
	if token == "" {
		if strings.TrimSpace(cfg.AppID) == "" || strings.TrimSpace(cfg.AppSecret) == "" {
			return NewNonRetryableError("missing_feishu_credentials", 0, errors.New("feishu requires webhook_url, access_token, or app_id+app_secret"))
		}
		var err error
		token, err = a.fetchTenantAccessToken(ctx, baseURL, cfg.AppID, cfg.AppSecret)
		if err != nil {
			return err
		}
	}

	receiveID := strings.TrimSpace(msg.ExternalUserID)
	if receiveID == "" {
		return NewNonRetryableError("missing_external_user_id", 0, errors.New("feishu im/v1/messages requires external_user_id"))
	}
	receiveIDType := cmp.Or(stringFromMap(msg.Metadata, "receive_id_type"), "open_id")

	contentJSON, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return NewNonRetryableError("marshal_content", 0, err)
	}
	endpoint := fmt.Sprintf("%s/open-apis/im/v1/messages?receive_id_type=%s", baseURL, url.QueryEscape(receiveIDType))
	body, err := a.http.postJSON(ctx, endpoint, map[string]string{
		"Authorization": "Bearer " + token,
	}, map[string]string{
		"receive_id": receiveID,
		"msg_type":   "text",
		"content":    string(contentJSON),
	}, "feishu send message")
	if err != nil {
		return err
	}
	return checkFeishuAPIResponse(body, "feishu send message")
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

func (a *FeishuAdapter) fetchTenantAccessToken(ctx context.Context, baseURL, appID, appSecret string) (string, error) {
	endpoint := baseURL + "/open-apis/auth/v3/tenant_access_token/internal"
	body, err := a.http.postJSON(ctx, endpoint, nil, map[string]string{
		"app_id":     strings.TrimSpace(appID),
		"app_secret": strings.TrimSpace(appSecret),
	}, "feishu tenant_access_token")
	if err != nil {
		return "", err
	}
	var resp struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("feishu tenant_access_token parse: %w", err)
	}
	if resp.Code != 0 {
		return "", classifyFeishuCode(resp.Code, resp.Msg, "feishu tenant_access_token")
	}
	if strings.TrimSpace(resp.TenantAccessToken) == "" {
		return "", NewNonRetryableError("feishu_empty_token", 0, errors.New("empty tenant_access_token returned"))
	}
	return strings.TrimSpace(resp.TenantAccessToken), nil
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

func extractFeishuContentText(rawContent string) string {
	trimmed := strings.TrimSpace(rawContent)
	if trimmed == "" {
		return ""
	}
	var contentObj struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(trimmed), &contentObj); err == nil && strings.TrimSpace(contentObj.Text) != "" {
		return strings.TrimSpace(contentObj.Text)
	}
	return trimmed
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
