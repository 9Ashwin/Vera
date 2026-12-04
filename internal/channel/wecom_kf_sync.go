package channel

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// KFSyncTextPayload holds text content inside a WeCom KF sync_msg entry.
type KFSyncTextPayload struct {
	Content string `json:"content"`
	MenuID  string `json:"menu_id,omitzero"`
}

// KFSyncMediaPayload holds media_id for image/file messages in WeCom KF sync_msg.
type KFSyncMediaPayload struct {
	MediaID string `json:"media_id,omitzero"`
}

// KFSyncEventPayload captures structured WeCom KF event payloads (e.g., enter_session).
type KFSyncEventPayload struct {
	EventType      string `json:"event_type,omitzero"`
	OpenKfID       string `json:"open_kfid,omitzero"`
	ExternalUserID string `json:"external_userid,omitzero"`
	Scene          string `json:"scene,omitzero"`
	SceneParam     string `json:"scene_param,omitzero"`
	WelcomeCode    string `json:"welcome_code,omitzero"`
}

// KFSyncMessage represents a single item returned by WeCom KF sync_msg.
type KFSyncMessage struct {
	MsgID          string             `json:"msgid"`
	OpenKfID       string             `json:"open_kfid"`
	ExternalUserID string             `json:"external_userid"`
	SendTime       int64              `json:"send_time"`
	Origin         int                `json:"origin"`
	ServicerUserID string             `json:"servicer_userid,omitzero"`
	MsgType        string             `json:"msgtype"`
	Text           KFSyncTextPayload  `json:"text,omitzero"`
	Image          KFSyncMediaPayload `json:"image,omitzero"`
	File           KFSyncMediaPayload `json:"file,omitzero"`
	Event          KFSyncEventPayload `json:"event,omitzero"`
	Raw            json.RawMessage    `json:"-"`
}

// KFEnterSessionEvent records a visitor entering a WeCom KF customer service session.
type KFEnterSessionEvent struct {
	OpenKfID       string
	ExternalUserID string
	Scene          string
	SceneParam     string
	WelcomeCode    string
	SendTime       int64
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

type kfSyncStore interface {
	GetChannelSyncCursor(ctx context.Context, channelID pgtype.UUID) (sqlc.ChannelSyncCursor, error)
	InsertChannelInboundDedup(ctx context.Context, arg sqlc.InsertChannelInboundDedupParams) (int64, error)
	UpsertChannelSyncCursor(ctx context.Context, arg sqlc.UpsertChannelSyncCursorParams) (sqlc.ChannelSyncCursor, error)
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
	EnterEvents   []KFEnterSessionEvent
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
	store    kfSyncStore
	client   KFSyncClient
	maxPages int
}

// NewSyncService creates a SyncService backed by sqlc.Queries and a KFSyncClient.
func NewSyncService(queries *sqlc.Queries, client KFSyncClient, opts ...SyncServiceOption) *SyncService {
	var store kfSyncStore
	if queries != nil {
		store = queries
	}
	return newSyncServiceWithStore(store, client, opts...)
}

func newSyncServiceWithStore(store kfSyncStore, client KFSyncClient, opts ...SyncServiceOption) *SyncService {
	s := &SyncService{
		store:    store,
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
	if s.store == nil {
		return SyncResult{}, errors.New("sync service queries is nil")
	}
	if s.client == nil {
		return SyncResult{}, errors.New("sync service client is nil")
	}
	if !channelID.Valid {
		return SyncResult{}, errors.New("sync service requires valid channel_id")
	}

	var cursor string
	cursorRow, err := s.store.GetChannelSyncCursor(ctx, channelID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return SyncResult{}, fmt.Errorf("get channel sync cursor: %w", err)
		}
	} else {
		cursor = strings.TrimSpace(cursorRow.CursorValue)
	}

	effectiveOpenKfID := cmp.Or(strings.TrimSpace(openKfID), strings.TrimSpace(cfg.OpenKfID))
	res := SyncResult{LastCursor: cursor}

	for pageNum := 0; pageNum < s.maxPages; pageNum++ {
		page, err := s.client.SyncMessages(ctx, cfg, cursor, syncToken, effectiveOpenKfID)
		if err != nil {
			return res, fmt.Errorf("kf sync_msg page %d: %w", pageNum+1, err)
		}
		res.PagesFetched++

		for _, item := range page.Messages {
			if item.Origin == WeComKFOriginServicer || strings.TrimSpace(item.ServicerUserID) != "" {
				res.SkippedEchoes++
				continue
			}

			msgType := strings.ToLower(strings.TrimSpace(item.MsgType))
			if item.Origin == WeComKFOriginSystem || msgType == "event" {
				if strings.EqualFold(strings.TrimSpace(item.Event.EventType), "enter_session") {
					res.EnterEvents = append(res.EnterEvents, KFEnterSessionEvent{
						OpenKfID:       cmp.Or(strings.TrimSpace(item.Event.OpenKfID), strings.TrimSpace(item.OpenKfID), effectiveOpenKfID),
						ExternalUserID: cmp.Or(strings.TrimSpace(item.Event.ExternalUserID), strings.TrimSpace(item.ExternalUserID)),
						Scene:          strings.TrimSpace(item.Event.Scene),
						SceneParam:     strings.TrimSpace(item.Event.SceneParam),
						WelcomeCode:    strings.TrimSpace(item.Event.WelcomeCode),
						SendTime:       item.SendTime,
					})
				}
				res.SkippedEvents++
				continue
			}

			if item.Origin != 0 && item.Origin != WeComKFOriginCustomer {
				res.SkippedEchoes++
				continue
			}

			var text, normType, fileKey string
			switch msgType {
			case "text":
				text = strings.TrimSpace(item.Text.Content)
				normType = "text"
			case "image":
				fileKey = strings.TrimSpace(item.Image.MediaID)
				if fileKey != "" {
					text = "[图片]"
					normType = "image"
				}
			default:
				res.SkippedEvents++
				continue
			}

			extUserID := strings.TrimSpace(item.ExternalUserID)
			if extUserID == "" || text == "" {
				res.SkippedEvents++
				continue
			}

			msgID := strings.TrimSpace(item.MsgID)
			if msgID != "" {
				affected, dErr := s.store.InsertChannelInboundDedup(ctx, sqlc.InsertChannelInboundDedupParams{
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
			var extra map[string]string
			if itemKf := cmp.Or(strings.TrimSpace(item.OpenKfID), effectiveOpenKfID); itemKf != "" {
				extra = map[string]string{"open_kfid": itemKf}
			}
			res.Messages = append(res.Messages, InboundMessage{
				ChannelType:     TypeWeComKF,
				ExternalEventID: msgID,
				ExternalUserID:  extUserID,
				Text:            text,
				MsgType:         normType,
				MessageID:       msgID,
				FileKey:         fileKey,
				Extra:           extra,
				RawPayload:      raw,
				ReceivedAt:      receivedAt,
			})
		}

		nextCursor := strings.TrimSpace(page.NextCursor)
		if nextCursor != "" {
			if _, err := s.store.UpsertChannelSyncCursor(ctx, sqlc.UpsertChannelSyncCursorParams{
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
