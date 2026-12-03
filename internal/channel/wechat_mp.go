package channel

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultWeChatMPAPIBaseURL = "https://api.weixin.qq.com"

// WeChatMPAdapter handles inbound webhooks and outbound customer-service sends for WeChat Official Accounts.
type WeChatMPAdapter struct {
	http httpSender
}

// NewWeChatMPAdapter constructs a WeChat MP adapter. If httpClient is nil, an SSRF-safe HTTP client is used.
func NewWeChatMPAdapter(httpClient *http.Client) *WeChatMPAdapter {
	return &WeChatMPAdapter{
		http: newHTTPSender(httpClient),
	}
}

// Type returns TypeWeChatMP ("wechat_mp").
func (a *WeChatMPAdapter) Type() string {
	return TypeWeChatMP
}

type weChatMPXMLPayload struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string   `xml:"ToUserName"`
	FromUserName string   `xml:"FromUserName"`
	CreateTime   int64    `xml:"CreateTime"`
	MsgType      string   `xml:"MsgType"`
	Content      string   `xml:"Content"`
	MsgID        string   `xml:"MsgId"`
	Event        string   `xml:"Event"`
	EchoStr      string   `xml:"EchoStr"`
}

type weChatMPJSONPayload struct {
	Challenge    string `json:"challenge"`
	EchoStr      string `json:"echostr"`
	Token        string `json:"token"`
	ExternalID   string `json:"external_id"`
	UserID       string `json:"user_id"`
	OpenID       string `json:"open_id"`
	FromUserName string `json:"from_user_name"`
	UserName     string `json:"user_name"`
	SenderName   string `json:"sender_name"`
	Message      string `json:"message"`
	Text         string `json:"text"`
	Content      string `json:"content"`
	EventID      string `json:"event_id"`
	MessageID    string `json:"message_id"`
	MsgID        string `json:"msg_id"`
	MsgType      string `json:"msg_type"`
	CreateTime   int64  `json:"create_time"`
}

// ParseWebhook parses WeChat MP XML payloads and simplified JSON fallback payloads.
func (a *WeChatMPAdapter) ParseWebhook(_ context.Context, cfg ChannelConfig, _ http.Header, body []byte) (ParseResult, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ParseResult{}, fmt.Errorf("%w: empty body", ErrInvalidPayload)
	}
	if trimmed[0] == '<' {
		return a.parseXML(trimmed)
	}
	return a.parseJSON(cfg, trimmed)
}

func (a *WeChatMPAdapter) parseXML(body []byte) (ParseResult, error) {
	var payload weChatMPXMLPayload
	if err := xml.Unmarshal(body, &payload); err != nil {
		return ParseResult{}, fmt.Errorf("%w: parse xml: %w", ErrInvalidPayload, err)
	}
	if echo := strings.TrimSpace(payload.EchoStr); echo != "" {
		return ParseResult{
			ChallengeResponse:    []byte(echo),
			ChallengeContentType: "text/plain; charset=utf-8",
		}, nil
	}

	msgType := strings.ToLower(strings.TrimSpace(payload.MsgType))
	if msgType == "event" {
		return ParseResult{}, nil
	}

	text := strings.TrimSpace(payload.Content)
	if text == "" {
		return ParseResult{}, ErrEmptyMessage
	}
	receivedAt := time.Now().UTC()
	if payload.CreateTime > 0 {
		receivedAt = time.Unix(payload.CreateTime, 0).UTC()
	}

	return ParseResult{
		Messages: []InboundMessage{{
			ChannelType:     TypeWeChatMP,
			ExternalEventID: strings.TrimSpace(payload.MsgID),
			ExternalUserID:  strings.TrimSpace(payload.FromUserName),
			Text:            text,
			MsgType:         cmp.Or(msgType, "text"),
			RawPayload:      cloneRawPayload(body),
			ReceivedAt:      receivedAt,
		}},
	}, nil
}

func (a *WeChatMPAdapter) parseJSON(cfg ChannelConfig, body []byte) (ParseResult, error) {
	var payload weChatMPJSONPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return ParseResult{}, fmt.Errorf("%w: %w", ErrInvalidPayload, err)
	}

	if challenge := strings.TrimSpace(payload.Challenge); challenge != "" {
		if err := verifyOptionalToken(cfg.VerificationToken, payload.Token); err != nil {
			return ParseResult{}, err
		}
		respBytes, err := json.Marshal(map[string]string{"challenge": challenge})
		if err != nil {
			return ParseResult{}, err
		}
		return ParseResult{
			ChallengeResponse:    respBytes,
			ChallengeContentType: "application/json",
		}, nil
	}
	if echo := strings.TrimSpace(payload.EchoStr); echo != "" {
		return ParseResult{
			ChallengeResponse:    []byte(echo),
			ChallengeContentType: "text/plain; charset=utf-8",
		}, nil
	}
	if err := verifyOptionalToken(cfg.VerificationToken, payload.Token); err != nil {
		return ParseResult{}, err
	}

	text := strings.TrimSpace(cmp.Or(payload.Message, payload.Text, payload.Content))
	if text == "" {
		return ParseResult{}, ErrEmptyMessage
	}
	extUserID := strings.TrimSpace(cmp.Or(payload.ExternalID, payload.UserID, payload.OpenID, payload.FromUserName))
	extUserName := strings.TrimSpace(cmp.Or(payload.UserName, payload.SenderName))
	extEventID := strings.TrimSpace(cmp.Or(payload.EventID, payload.MessageID, payload.MsgID))
	receivedAt := time.Now().UTC()
	if payload.CreateTime > 0 {
		receivedAt = time.Unix(payload.CreateTime, 0).UTC()
	}

	return ParseResult{
		Messages: []InboundMessage{{
			ChannelType:      TypeWeChatMP,
			ExternalEventID:  extEventID,
			ExternalUserID:   extUserID,
			ExternalUserName: extUserName,
			Text:             text,
			MsgType:          cmp.Or(strings.TrimSpace(payload.MsgType), "text"),
			RawPayload:       cloneRawPayload(body),
			ReceivedAt:       receivedAt,
		}},
	}, nil
}

// Send delivers an outbound message via configured WebhookURL or WeChat MP /cgi-bin/message/custom/send.
func (a *WeChatMPAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return NewNonRetryableError("empty_message", 0, ErrEmptyMessage)
	}

	if webhookURL := strings.TrimSpace(cfg.WebhookURL); webhookURL != "" {
		body, err := a.http.postJSON(ctx, webhookURL, nil, map[string]any{
			"touser":  strings.TrimSpace(msg.ExternalUserID),
			"msgtype": "text",
			"text": map[string]string{
				"content": text,
			},
		}, "wechat_mp webhook send")
		if err != nil {
			return err
		}
		return checkWeChatErrCode(body, "wechat_mp webhook send")
	}

	baseURL := strings.TrimRight(cmp.Or(strings.TrimSpace(cfg.APIBaseURL), defaultWeChatMPAPIBaseURL), "/")
	token, err := a.fetchAccessToken(ctx, baseURL, cfg)
	if err != nil {
		return err
	}

	toUser := strings.TrimSpace(msg.ExternalUserID)
	if toUser == "" {
		return NewNonRetryableError("missing_external_user_id", 0, errors.New("wechat_mp message/custom/send requires external_user_id"))
	}

	endpoint := fmt.Sprintf("%s/cgi-bin/message/custom/send?access_token=%s", baseURL, url.QueryEscape(token))
	body, err := a.http.postJSON(ctx, endpoint, nil, map[string]any{
		"touser":  toUser,
		"msgtype": "text",
		"text": map[string]string{
			"content": text,
		},
	}, "wechat_mp custom send")
	if err != nil {
		return err
	}
	return checkWeChatErrCode(body, "wechat_mp custom send")
}

func (a *WeChatMPAdapter) fetchAccessToken(ctx context.Context, baseURL string, cfg ChannelConfig) (string, error) {
	if token := strings.TrimSpace(cfg.AccessToken); token != "" {
		return token, nil
	}
	appID := strings.TrimSpace(cfg.AppID)
	appSecret := strings.TrimSpace(cfg.AppSecret)
	if appID == "" || appSecret == "" {
		return "", NewNonRetryableError("missing_wechat_mp_credentials", 0, errors.New("wechat_mp requires webhook_url, access_token, or app_id+app_secret"))
	}
	endpoint := fmt.Sprintf("%s/cgi-bin/token?grant_type=client_credential&appid=%s&secret=%s",
		baseURL, url.QueryEscape(appID), url.QueryEscape(appSecret))
	body, err := a.http.getJSON(ctx, endpoint, "wechat_mp token")
	if err != nil {
		return "", err
	}
	var resp struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("wechat_mp token parse: %w", err)
	}
	if resp.ErrCode != 0 {
		return "", classifyWeChatErrCode(resp.ErrCode, resp.ErrMsg, "wechat_mp token")
	}
	if strings.TrimSpace(resp.AccessToken) == "" {
		return "", NewNonRetryableError("wechat_mp_empty_token", 0, errors.New("empty access_token returned"))
	}
	return strings.TrimSpace(resp.AccessToken), nil
}
