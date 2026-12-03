package channel

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// WebhookAdapter normalizes arbitrary JSON webhook payloads and delivers outbound JSON POST callbacks.
type WebhookAdapter struct {
	http httpSender
}

// NewWebhookAdapter constructs a generic webhook adapter. If httpClient is nil, an SSRF-safe HTTP client is used.
func NewWebhookAdapter(httpClient *http.Client) *WebhookAdapter {
	return &WebhookAdapter{
		http: newHTTPSender(httpClient),
	}
}

// Type returns TypeWebhook ("webhook").
func (a *WebhookAdapter) Type() string {
	return TypeWebhook
}

type genericWebhookPayload struct {
	Challenge   string          `json:"challenge"`
	Token       string          `json:"token"`
	ExternalID  string          `json:"external_id"`
	UserID      string          `json:"user_id"`
	SenderID    string          `json:"sender_id"`
	OpenID      string          `json:"open_id"`
	UserName    string          `json:"user_name"`
	SenderName  string          `json:"sender_name"`
	DisplayName string          `json:"display_name"`
	Message     string          `json:"message"`
	Text        string          `json:"text"`
	Content     string          `json:"content"`
	EventID     string          `json:"event_id"`
	MessageID   string          `json:"message_id"`
	MsgID       string          `json:"msg_id"`
	ID          string          `json:"id"`
	MsgType     string          `json:"msg_type"`
	Timestamp   json.RawMessage `json:"timestamp"`
	CreatedAt   json.RawMessage `json:"created_at"`
	SendTime    json.RawMessage `json:"send_time"`
}

// ParseWebhook normalizes arbitrary webhook JSON payloads into InboundMessage items.
// It only derives a deterministic SHA-256 ExternalEventID when an explicit timestamp is present
// and no explicit event/message ID was provided; otherwise ExternalEventID remains empty so
// non-idempotent test pings are never wrongly dropped.
func (a *WebhookAdapter) ParseWebhook(_ context.Context, cfg ChannelConfig, headers http.Header, body []byte) (ParseResult, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ParseResult{}, fmt.Errorf("%w: empty body", ErrInvalidPayload)
	}

	var payload genericWebhookPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return ParseResult{}, fmt.Errorf("%w: %w", ErrInvalidPayload, err)
	}

	providedToken := cmp.Or(
		strings.TrimSpace(payload.Token),
		headerGet(headers, "X-Webhook-Token"),
		headerGet(headers, "X-Verification-Token"),
	)

	if challenge := strings.TrimSpace(payload.Challenge); challenge != "" {
		if err := verifyOptionalToken(cfg.VerificationToken, providedToken); err != nil {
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

	if err := verifyOptionalToken(cfg.VerificationToken, providedToken); err != nil {
		return ParseResult{}, err
	}

	text := strings.TrimSpace(cmp.Or(payload.Message, payload.Text, payload.Content))
	if text == "" {
		return ParseResult{}, ErrEmptyMessage
	}

	extUserID := strings.TrimSpace(cmp.Or(payload.ExternalID, payload.UserID, payload.SenderID, payload.OpenID))
	extUserName := strings.TrimSpace(cmp.Or(payload.UserName, payload.SenderName, payload.DisplayName))
	extEventID := strings.TrimSpace(cmp.Or(payload.EventID, payload.MessageID, payload.MsgID, payload.ID))

	rawTimestamp := cmp.Or(
		normalizeRawTimestamp(payload.Timestamp),
		normalizeRawTimestamp(payload.CreatedAt),
		normalizeRawTimestamp(payload.SendTime),
		headerGet(headers, "X-Webhook-Timestamp"),
		headerGet(headers, "X-Event-Timestamp"),
	)
	if extEventID == "" && rawTimestamp != "" {
		sum := sha256.Sum256([]byte(extUserID + "\x00" + rawTimestamp + "\x00" + text))
		extEventID = "sha256:" + hex.EncodeToString(sum[:])
	}

	receivedAt := parseFlexibleTimestamp(rawTimestamp)

	return ParseResult{
		Messages: []InboundMessage{{
			ChannelType:      TypeWebhook,
			ExternalEventID:  extEventID,
			ExternalUserID:   extUserID,
			ExternalUserName: extUserName,
			Text:             text,
			MsgType:          cmp.Or(strings.TrimSpace(payload.MsgType), "text"),
			RawPayload:       cloneRawPayload(trimmed),
			ReceivedAt:       receivedAt,
		}},
	}, nil
}

// Send POSTs an outbound message JSON payload to cfg.WebhookURL.
func (a *WebhookAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return NewNonRetryableError("empty_message", 0, ErrEmptyMessage)
	}
	webhookURL := strings.TrimSpace(cfg.WebhookURL)
	if webhookURL == "" {
		return NewNonRetryableError("missing_webhook_url", 0, errors.New("webhook channel requires webhook_url"))
	}

	headers := map[string]string{}
	if tok := cmp.Or(strings.TrimSpace(cfg.AccessToken), strings.TrimSpace(cfg.Token)); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}

	payload := map[string]any{
		"external_user_id": strings.TrimSpace(msg.ExternalUserID),
		"text":             text,
		"content_type":     cmp.Or(strings.TrimSpace(msg.ContentType), "text"),
	}
	if msg.ReplyToEventID != "" {
		payload["reply_to_event_id"] = msg.ReplyToEventID
	}
	if len(msg.Metadata) > 0 {
		payload["metadata"] = msg.Metadata
	}

	_, err := a.http.postJSON(ctx, webhookURL, headers, payload, "webhook send")
	return err
}

func headerGet(h http.Header, key string) string {
	if h == nil {
		return ""
	}
	return strings.TrimSpace(h.Get(key))
}

func normalizeRawTimestamp(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err == nil && n > 0 {
		return strconv.FormatInt(n, 10)
	}
	var f float64
	if err := json.Unmarshal(trimmed, &f); err == nil && f > 0 {
		return strconv.FormatInt(int64(f), 10)
	}
	return ""
}

func parseFlexibleTimestamp(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now().UTC()
	}
	if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil && n > 0 {
		if n >= 1_000_000_000_000 {
			return time.UnixMilli(n).UTC()
		}
		return time.Unix(n, 0).UTC()
	}
	if t, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

// ============================================================================
// Shared Inbound Event Deduplicator
// ============================================================================

// DedupStore records processed external event IDs in channel_inbound_dedup to prevent
// duplicate message ingestion across webhook retries and pull-sync overlaps.
type DedupStore struct {
	queries *sqlc.Queries
}

// NewDedupStore constructs a DedupStore backed by *sqlc.Queries.
func NewDedupStore(queries *sqlc.Queries) *DedupStore {
	return &DedupStore{queries: queries}
}

// CheckAndRecord records externalEventID for channelID.
// If externalEventID is empty, it returns (true, nil) immediately without inserting.
// Otherwise it returns (true, nil) on first sight and (false, nil) on duplicate deliveries.
func (s *DedupStore) CheckAndRecord(ctx context.Context, channelID pgtype.UUID, externalEventID string) (bool, error) {
	eventID := strings.TrimSpace(externalEventID)
	if eventID == "" {
		return true, nil
	}
	if s.queries == nil {
		return false, errors.New("dedup store queries is nil")
	}
	if !channelID.Valid {
		return false, errors.New("dedup store requires valid channel_id")
	}
	affected, err := s.queries.InsertChannelInboundDedup(ctx, sqlc.InsertChannelInboundDedupParams{
		ChannelID:       channelID,
		ExternalEventID: eventID,
	})
	if err != nil {
		return false, fmt.Errorf("insert channel inbound dedup: %w", err)
	}
	return affected > 0, nil
}

// PruneBefore deletes deduplication entries older than cutoff and returns the number of rows removed.
func (s *DedupStore) PruneBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	if s.queries == nil {
		return 0, errors.New("dedup store queries is nil")
	}
	deleted, err := s.queries.PruneChannelInboundDedup(ctx, pgtype.Timestamptz{
		Time:  cutoff.UTC(),
		Valid: true,
	})
	if err != nil {
		return 0, fmt.Errorf("prune channel inbound dedup: %w", err)
	}
	return deleted, nil
}
