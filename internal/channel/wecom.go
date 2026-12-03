package channel

import (
	"bytes"
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	defaultWeComAPIBaseURL = "https://qyapi.weixin.qq.com"
	defaultKFSyncMaxPages  = 20
	defaultKFSyncPageLimit = 1000
)

// WeCom KF message origin values documented by WeCom Customer Service API.
const (
	WeComKFOriginCustomer = 3
	WeComKFOriginSystem   = 4
	WeComKFOriginServicer = 5
)

// WeComAdapter handles inbound webhooks and outbound sends for WeCom ("wecom")
// and WeCom Customer Service ("wxwork_kf").
type WeComAdapter struct {
	channelType string
	http        httpSender
}

// NewWeComAdapter creates an adapter for standard WeCom ("wecom").
func NewWeComAdapter(httpClient *http.Client) *WeComAdapter {
	return &WeComAdapter{
		channelType: TypeWeCom,
		http:        newHTTPSender(httpClient),
	}
}

// NewWeComKFAdapter creates an adapter for WeCom Customer Service ("wxwork_kf").
func NewWeComKFAdapter(httpClient *http.Client) *WeComAdapter {
	return &WeComAdapter{
		channelType: TypeWeComKF,
		http:        newHTTPSender(httpClient),
	}
}

// Type returns TypeWeCom or TypeWeComKF.
func (a *WeComAdapter) Type() string {
	return a.channelType
}

type weComXMLPayload struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string   `xml:"ToUserName"`
	FromUserName string   `xml:"FromUserName"`
	CreateTime   int64    `xml:"CreateTime"`
	MsgType      string   `xml:"MsgType"`
	Content      string   `xml:"Content"`
	MsgID        string   `xml:"MsgId"`
	Event        string   `xml:"Event"`
	Token        string   `xml:"Token"`
	OpenKfID     string   `xml:"OpenKfId"`
	EchoStr      string   `xml:"EchoStr"`
}

type weComJSONPayload struct {
	Challenge    string `json:"challenge"`
	EchoStr      string `json:"echostr"`
	Token        string `json:"token"`
	Event        string `json:"event"`
	OpenKfID     string `json:"open_kfid"`
	OpenKfIDAlt  string `json:"open_kf_id"`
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

// ParseWebhook parses WeCom / WeCom KF challenge callbacks, XML events/messages,
// WeCom KF sync triggers, and simplified JSON fallback payloads.
func (a *WeComAdapter) ParseWebhook(_ context.Context, cfg ChannelConfig, _ http.Header, body []byte) (ParseResult, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ParseResult{}, fmt.Errorf("%w: empty body", ErrInvalidPayload)
	}

	if trimmed[0] == '<' {
		return a.parseXMLWebhook(cfg, trimmed)
	}
	return a.parseJSONWebhook(cfg, trimmed)
}

func (a *WeComAdapter) parseXMLWebhook(cfg ChannelConfig, body []byte) (ParseResult, error) {
	var payload weComXMLPayload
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
	event := strings.ToLower(strings.TrimSpace(payload.Event))
	if msgType == "event" && event == "kf_msg_or_event" {
		return ParseResult{
			SyncTrigger: true,
			SyncToken:   strings.TrimSpace(payload.Token),
			OpenKfID:    cmp.Or(strings.TrimSpace(payload.OpenKfID), strings.TrimSpace(cfg.OpenKfID)),
		}, nil
	}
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
			ChannelType:     a.channelType,
			ExternalEventID: strings.TrimSpace(payload.MsgID),
			ExternalUserID:  strings.TrimSpace(payload.FromUserName),
			Text:            text,
			MsgType:         cmp.Or(msgType, "text"),
			RawPayload:      cloneRawPayload(body),
			ReceivedAt:      receivedAt,
		}},
	}, nil
}

func (a *WeComAdapter) parseJSONWebhook(cfg ChannelConfig, body []byte) (ParseResult, error) {
	var payload weComJSONPayload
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

	if strings.EqualFold(strings.TrimSpace(payload.Event), "kf_msg_or_event") {
		return ParseResult{
			SyncTrigger: true,
			SyncToken:   strings.TrimSpace(payload.Token),
			OpenKfID:    cmp.Or(strings.TrimSpace(payload.OpenKfID), strings.TrimSpace(payload.OpenKfIDAlt), strings.TrimSpace(cfg.OpenKfID)),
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
			ChannelType:      a.channelType,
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

// Send delivers an outbound message via WeCom group bot WebhookURL, WeCom KF kf/send_msg,
// or WeCom application message/send.
func (a *WeComAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return NewNonRetryableError("empty_message", 0, ErrEmptyMessage)
	}

	if webhookURL := strings.TrimSpace(cfg.WebhookURL); webhookURL != "" {
		body, err := a.http.postJSON(ctx, webhookURL, nil, map[string]any{
			"msgtype": "text",
			"text": map[string]string{
				"content": text,
			},
		}, "wecom webhook send")
		if err != nil {
			return err
		}
		return checkWeChatErrCode(body, "wecom webhook send")
	}

	baseURL := strings.TrimRight(cmp.Or(strings.TrimSpace(cfg.APIBaseURL), defaultWeComAPIBaseURL), "/")
	token, err := fetchWeComAccessToken(ctx, a.http, baseURL, cfg)
	if err != nil {
		return err
	}

	toUser := strings.TrimSpace(msg.ExternalUserID)
	if toUser == "" {
		return NewNonRetryableError("missing_external_user_id", 0, errors.New("wecom send requires external_user_id"))
	}

	openKfID := cmp.Or(stringFromMap(msg.Metadata, "open_kfid", "open_kf_id"), strings.TrimSpace(cfg.OpenKfID))
	if a.channelType == TypeWeComKF || openKfID != "" {
		if openKfID == "" {
			return NewNonRetryableError("missing_open_kf_id", 0, errors.New("wxwork_kf send requires open_kf_id"))
		}
		endpoint := fmt.Sprintf("%s/cgi-bin/kf/send_msg?access_token=%s", baseURL, url.QueryEscape(token))
		body, err := a.http.postJSON(ctx, endpoint, nil, map[string]any{
			"touser":    toUser,
			"open_kfid": openKfID,
			"msgtype":   "text",
			"text": map[string]string{
				"content": text,
			},
		}, "wecom kf send_msg")
		if err != nil {
			return err
		}
		return checkWeChatErrCode(body, "wecom kf send_msg")
	}

	// Standard WeCom app message send.
	agentID := resolveWeComAgentID(cfg)
	endpoint := fmt.Sprintf("%s/cgi-bin/message/send?access_token=%s", baseURL, url.QueryEscape(token))
	payload := map[string]any{
		"touser":  toUser,
		"msgtype": "text",
		"text": map[string]string{
			"content": text,
		},
	}
	if agentID != 0 {
		payload["agentid"] = agentID
	}
	body, err := a.http.postJSON(ctx, endpoint, nil, payload, "wecom message send")
	if err != nil {
		return err
	}
	return checkWeChatErrCode(body, "wecom message send")
}

func fetchWeComAccessToken(ctx context.Context, sender httpSender, baseURL string, cfg ChannelConfig) (string, error) {
	if token := strings.TrimSpace(cfg.AccessToken); token != "" {
		return token, nil
	}
	corpID := strings.TrimSpace(cfg.CorpID)
	secret := strings.TrimSpace(cfg.AppSecret)
	if corpID == "" || secret == "" {
		return "", NewNonRetryableError("missing_wecom_credentials", 0, errors.New("wecom requires webhook_url, access_token, or corp_id+app_secret"))
	}
	endpoint := fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s",
		baseURL, url.QueryEscape(corpID), url.QueryEscape(secret))
	body, err := sender.getJSON(ctx, endpoint, "wecom gettoken")
	if err != nil {
		return "", err
	}
	var resp struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("wecom gettoken parse: %w", err)
	}
	if resp.ErrCode != 0 {
		return "", classifyWeChatErrCode(resp.ErrCode, resp.ErrMsg, "wecom gettoken")
	}
	if strings.TrimSpace(resp.AccessToken) == "" {
		return "", NewNonRetryableError("wecom_empty_token", 0, errors.New("empty access_token returned"))
	}
	return strings.TrimSpace(resp.AccessToken), nil
}

func resolveWeComAgentID(cfg ChannelConfig) int64 {
	if cfg.Extra != nil {
		switch v := cfg.Extra["agent_id"].(type) {
		case float64:
			return int64(v)
		case int:
			return int64(v)
		case int64:
			return v
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return n
			}
		}
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(cfg.AppID), 10, 64); err == nil {
		return n
	}
	return 0
}

func checkWeChatErrCode(body []byte, action string) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	var resp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return nil
	}
	if resp.ErrCode != 0 {
		return classifyWeChatErrCode(resp.ErrCode, resp.ErrMsg, action)
	}
	return nil
}

func classifyWeChatErrCode(errCode int, errMsg, action string) error {
	err := fmt.Errorf("%s failed (errcode=%d): %s", action, errCode, strings.TrimSpace(errMsg))
	// System busy (-1) and frequency limit (45009 / 45033) are retryable.
	switch errCode {
	case -1, 45009, 45033:
		return err
	}
	// Permanent credential, parameter, user, or session-window errors dead-letter immediately.
	switch {
	case errCode >= 40001 && errCode <= 40199:
		return NewNonRetryableError(action, 0, err)
	case errCode == 41001 || errCode == 42001 || errCode == 45015 || errCode == 48001:
		return NewNonRetryableError(action, 0, err)
	case errCode >= 95000 && errCode <= 95099:
		return NewNonRetryableError(action, 0, err)
	default:
		return err
	}
}

func verifyOptionalToken(expected, provided string) error {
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

// ============================================================================
// WeCom KF Pull-Sync (sync_msg) Client & Service
// ============================================================================

// KFSyncTextPayload holds text content inside a WeCom KF sync_msg entry.
type KFSyncTextPayload struct {
	Content string `json:"content"`
	MenuID  string `json:"menu_id,omitzero"`
}

// KFSyncMessage represents a single item returned by WeCom KF sync_msg.
type KFSyncMessage struct {
	MsgID          string            `json:"msgid"`
	OpenKfID       string            `json:"open_kfid"`
	ExternalUserID string            `json:"external_userid"`
	SendTime       int64             `json:"send_time"`
	Origin         int               `json:"origin"`
	ServicerUserID string            `json:"servicer_userid,omitzero"`
	MsgType        string            `json:"msgtype"`
	Text           KFSyncTextPayload `json:"text,omitzero"`
	Raw            json.RawMessage   `json:"-"`
}

// KFSyncPage represents one page of WeCom KF sync_msg results.
type KFSyncPage struct {
	NextCursor string          `json:"next_cursor"`
	HasMore    bool            `json:"has_more"`
	Messages   []KFSyncMessage `json:"msg_list"`
}

// KFSyncClient pulls paginated WeCom KF messages starting from cursor.
type KFSyncClient interface {
	SyncMessages(ctx context.Context, cfg ChannelConfig, cursor, syncToken, openKfID string) (KFSyncPage, error)
}

// HTTPKFSyncClient is the production HTTP implementation of KFSyncClient calling /cgi-bin/kf/sync_msg.
type HTTPKFSyncClient struct {
	http  httpSender
	limit int
}

// NewHTTPKFSyncClient constructs a WeCom KF HTTP sync client.
func NewHTTPKFSyncClient(httpClient *http.Client) *HTTPKFSyncClient {
	return &HTTPKFSyncClient{
		http:  newHTTPSender(httpClient),
		limit: defaultKFSyncPageLimit,
	}
}

// SyncMessages fetches a single page from WeCom KF /cgi-bin/kf/sync_msg.
func (c *HTTPKFSyncClient) SyncMessages(ctx context.Context, cfg ChannelConfig, cursor, syncToken, openKfID string) (KFSyncPage, error) {
	baseURL := strings.TrimRight(cmp.Or(strings.TrimSpace(cfg.APIBaseURL), defaultWeComAPIBaseURL), "/")
	token, err := fetchWeComAccessToken(ctx, c.http, baseURL, cfg)
	if err != nil {
		return KFSyncPage{}, err
	}

	reqBody := map[string]any{
		"limit": cmp.Or(c.limit, defaultKFSyncPageLimit),
	}
	if cur := strings.TrimSpace(cursor); cur != "" {
		reqBody["cursor"] = cur
	}
	if tok := strings.TrimSpace(syncToken); tok != "" {
		reqBody["token"] = tok
	}
	if kfID := cmp.Or(strings.TrimSpace(openKfID), strings.TrimSpace(cfg.OpenKfID)); kfID != "" {
		reqBody["open_kfid"] = kfID
	}

	endpoint := fmt.Sprintf("%s/cgi-bin/kf/sync_msg?access_token=%s", baseURL, url.QueryEscape(token))
	body, err := c.http.postJSON(ctx, endpoint, nil, reqBody, "wecom kf sync_msg")
	if err != nil {
		return KFSyncPage{}, err
	}

	var resp struct {
		ErrCode    int               `json:"errcode"`
		ErrMsg     string            `json:"errmsg"`
		NextCursor string            `json:"next_cursor"`
		HasMore    int               `json:"has_more"`
		MsgList    []json.RawMessage `json:"msg_list"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return KFSyncPage{}, fmt.Errorf("wecom kf sync_msg parse: %w", err)
	}
	if resp.ErrCode != 0 {
		return KFSyncPage{}, classifyWeChatErrCode(resp.ErrCode, resp.ErrMsg, "wecom kf sync_msg")
	}

	msgs := make([]KFSyncMessage, 0, len(resp.MsgList))
	for _, rawItem := range resp.MsgList {
		var m KFSyncMessage
		if err := json.Unmarshal(rawItem, &m); err != nil {
			continue
		}
		m.Raw = cloneRawPayload(rawItem)
		msgs = append(msgs, m)
	}

	return KFSyncPage{
		NextCursor: strings.TrimSpace(resp.NextCursor),
		HasMore:    resp.HasMore == 1,
		Messages:   msgs,
	}, nil
}

// SyncResult summarizes one WeCom KF cursor-based pull-sync cycle.
type SyncResult struct {
	PagesFetched  int
	Messages      []InboundMessage
	SkippedDupes  int
	SkippedEchoes int
	SkippedEvents int
	LastCursor    string
}

// SyncServiceOption configures SyncService behavior.
type SyncServiceOption func(*SyncService)

// WithMaxSyncPages bounds the maximum pages pulled in a single Sync invocation.
func WithMaxSyncPages(maxPages int) SyncServiceOption {
	return func(s *SyncService) {
		if maxPages > 0 {
			s.maxPages = maxPages
		}
	}
}

// SyncService orchestrates paginated WeCom KF message pulling with PostgreSQL cursor persistence
// and inbound event deduplication.
type SyncService struct {
	queries  *sqlc.Queries
	client   KFSyncClient
	maxPages int
}

// NewSyncService creates a SyncService backed by sqlc.Queries and a KFSyncClient.
func NewSyncService(queries *sqlc.Queries, client KFSyncClient, opts ...SyncServiceOption) *SyncService {
	s := &SyncService{
		queries:  queries,
		client:   client,
		maxPages: defaultKFSyncMaxPages,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Sync pulls new inbound customer messages for channelID, deduplicates each msgid via
// channel_inbound_dedup, and advances channel_sync_cursors atomically after every page.
func (s *SyncService) Sync(ctx context.Context, channelID pgtype.UUID, cfg ChannelConfig, syncToken, openKfID string) (SyncResult, error) {
	if s.queries == nil {
		return SyncResult{}, errors.New("sync service queries is nil")
	}
	if s.client == nil {
		return SyncResult{}, errors.New("sync service client is nil")
	}
	if !channelID.Valid {
		return SyncResult{}, errors.New("sync service requires valid channel_id")
	}

	var cursor string
	cursorRow, err := s.queries.GetChannelSyncCursor(ctx, channelID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return SyncResult{}, fmt.Errorf("get channel sync cursor: %w", err)
		}
	} else {
		cursor = strings.TrimSpace(cursorRow.CursorValue)
	}

	effectiveOpenKfID := cmp.Or(strings.TrimSpace(openKfID), strings.TrimSpace(cfg.OpenKfID))
	res := SyncResult{
		LastCursor: cursor,
	}

	for pageNum := 0; pageNum < s.maxPages; pageNum++ {
		page, err := s.client.SyncMessages(ctx, cfg, cursor, syncToken, effectiveOpenKfID)
		if err != nil {
			return res, fmt.Errorf("kf sync_msg page %d: %w", pageNum+1, err)
		}
		res.PagesFetched++

		for _, item := range page.Messages {
			// Ignore servicer/bot echoes.
			if item.Origin == WeComKFOriginServicer || strings.TrimSpace(item.ServicerUserID) != "" {
				res.SkippedEchoes++
				continue
			}
			// Ignore system / control events.
			msgType := strings.ToLower(strings.TrimSpace(item.MsgType))
			if item.Origin == WeComKFOriginSystem || msgType == "event" {
				res.SkippedEvents++
				continue
			}
			// Only accept customer-origin messages (origin == 3, or omitted 0 in simplified fixtures).
			if item.Origin != 0 && item.Origin != WeComKFOriginCustomer {
				res.SkippedEchoes++
				continue
			}
			if msgType != "text" {
				res.SkippedEvents++
				continue
			}

			extUserID := strings.TrimSpace(item.ExternalUserID)
			text := strings.TrimSpace(item.Text.Content)
			if extUserID == "" || text == "" {
				res.SkippedEvents++
				continue
			}

			msgID := strings.TrimSpace(item.MsgID)
			if msgID != "" {
				affected, dErr := s.queries.InsertChannelInboundDedup(ctx, sqlc.InsertChannelInboundDedupParams{
					ChannelID:       channelID,
					ExternalEventID: msgID,
				})
				if dErr != nil {
					return res, fmt.Errorf("insert channel inbound dedup %s: %w", msgID, dErr)
				}
				if affected == 0 {
					res.SkippedDupes++
					continue
				}
			}

			raw := item.Raw
			if len(raw) == 0 {
				raw, _ = json.Marshal(item)
			}
			receivedAt := time.Now().UTC()
			if item.SendTime > 0 {
				receivedAt = time.Unix(item.SendTime, 0).UTC()
			}
			res.Messages = append(res.Messages, InboundMessage{
				ChannelType:     TypeWeComKF,
				ExternalEventID: msgID,
				ExternalUserID:  extUserID,
				Text:            text,
				MsgType:         "text",
				RawPayload:      raw,
				ReceivedAt:      receivedAt,
			})
		}

		nextCursor := strings.TrimSpace(page.NextCursor)
		if nextCursor != "" {
			if _, err := s.queries.UpsertChannelSyncCursor(ctx, sqlc.UpsertChannelSyncCursorParams{
				ChannelID:   channelID,
				CursorValue: nextCursor,
			}); err != nil {
				return res, fmt.Errorf("upsert channel sync cursor: %w", err)
			}
			res.LastCursor = nextCursor
		}

		if !page.HasMore || nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}

	return res, nil
}
