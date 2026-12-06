package channel

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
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

// resolveTenantAccessToken returns a cached tenant_access_token or refreshes it from Feishu/Lark.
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
