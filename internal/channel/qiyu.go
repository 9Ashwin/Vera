package channel

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	qiyuSignatureHeader = "X-Qiyu-Signature"
	qiyuTimestampHeader = "X-Qiyu-Timestamp"
	qiyuTokenHeader     = "X-Qiyu-Token"
)

// QiyuAdapter implements Vera's experimental Qiyu bridge contract
// (inbound webhook parsing, HMAC-SHA256 and/or token verification, outbound
// reply delivery, and SSE frame encoding for synchronous streaming bridges).
type QiyuAdapter struct {
	sender httpSender
}

// NewQiyuAdapter creates a NetEase Qiyu AI-Agent channel adapter.
func NewQiyuAdapter(httpClient *http.Client) *QiyuAdapter {
	return &QiyuAdapter{sender: newHTTPSender(httpClient)}
}

// Type returns TypeQiyu ("qiyu").
func (a *QiyuAdapter) Type() string {
	return TypeQiyu
}

// QiyuSSEEvent represents a single Server-Sent Event frame emitted to Qiyu's
// third-party AI Agent streaming bridge.
type QiyuSSEEvent struct {
	Event          string         `json:"event"`
	ConversationID string         `json:"conversation_id,omitempty"`
	MessageID      string         `json:"message_id,omitempty"`
	Answer         string         `json:"answer,omitempty"`
	Transfer       bool           `json:"transfer_to_human,omitzero"`
	Metadata       map[string]any `json:"metadata,omitempty"`
}

// FormatQiyuSSEFrame encodes a QiyuSSEEvent into a standard SSE `data: ...\n\n` frame.
func FormatQiyuSSEFrame(ev QiyuSSEEvent) ([]byte, error) {
	payload, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("marshal qiyu sse event: %w", err)
	}
	out := make([]byte, 0, len(payload)+8)
	out = append(out, "data: "...)
	out = append(out, payload...)
	out = append(out, '\n', '\n')
	return out, nil
}

// ComputeQiyuSignature computes the hex-encoded HMAC-SHA256 signature over
// `<timestamp>\n<body>` (or raw `<body>` when timestamp is empty).
func ComputeQiyuSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	if strings.TrimSpace(timestamp) != "" {
		mac.Write([]byte(strings.TrimSpace(timestamp)))
		mac.Write([]byte{'\n'})
	}
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *QiyuAdapter) verifyInbound(cfg ChannelConfig, headers http.Header, body []byte) error {
	if strings.TrimSpace(cfg.AppSecret) == "" && strings.TrimSpace(cfg.VerificationToken) == "" && strings.TrimSpace(cfg.Token) == "" {
		return ErrInvalidVerificationToken
	}
	if secret := strings.TrimSpace(cfg.AppSecret); secret != "" {
		sig := strings.TrimSpace(headers.Get(qiyuSignatureHeader))
		sig = strings.TrimPrefix(sig, "sha256=")
		if sig == "" {
			return ErrInvalidVerificationToken
		}
		ts := strings.TrimSpace(headers.Get(qiyuTimestampHeader))
		want := ComputeQiyuSignature(secret, ts, body)
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(strings.ToLower(want))) != 1 {
			return ErrInvalidVerificationToken
		}
	}

	if expected := cmp.Or(strings.TrimSpace(cfg.VerificationToken), strings.TrimSpace(cfg.Token)); expected != "" {
		provided := strings.TrimSpace(headers.Get(qiyuTokenHeader))
		if provided == "" {
			authHdr := strings.TrimSpace(headers.Get("Authorization"))
			if tok, ok := strings.CutPrefix(authHdr, "Bearer "); ok {
				provided = strings.TrimSpace(tok)
			}
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			return ErrInvalidVerificationToken
		}
	}
	return nil
}

// ParseWebhook normalizes a NetEase Qiyu third-party AI Agent webhook callback.
func (a *QiyuAdapter) ParseWebhook(_ context.Context, cfg ChannelConfig, headers http.Header, body []byte) (ParseResult, error) {
	if err := a.verifyInbound(cfg, headers, body); err != nil {
		return ParseResult{}, err
	}

	var payload struct {
		Type           string         `json:"type"`
		Challenge      string         `json:"challenge"`
		SessionID      string         `json:"session_id"`
		ConversationID string         `json:"conversation_id"`
		MessageID      string         `json:"message_id"`
		MsgID          string         `json:"msg_id"`
		UserID         string         `json:"user_id"`
		UID            string         `json:"uid"`
		UserName       string         `json:"user_name"`
		Query          string         `json:"query"`
		Content        string         `json:"content"`
		Text           string         `json:"text"`
		MsgType        string         `json:"msg_type"`
		StaffID        string         `json:"staff_id"`
		Timestamp      int64          `json:"timestamp"`
		Metadata       map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ParseResult{}, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}

	if strings.EqualFold(strings.TrimSpace(payload.Type), "url_verification") || strings.TrimSpace(payload.Challenge) != "" {
		resp, err := json.Marshal(map[string]string{"challenge": strings.TrimSpace(payload.Challenge)})
		if err != nil {
			return ParseResult{}, err
		}
		return ParseResult{
			ChallengeResponse:    resp,
			ChallengeContentType: "application/json",
		}, nil
	}

	text := cmp.Or(
		strings.TrimSpace(payload.Query),
		strings.TrimSpace(payload.Content),
		strings.TrimSpace(payload.Text),
	)
	if text == "" {
		return ParseResult{}, ErrEmptyMessage
	}

	sessionID := cmp.Or(strings.TrimSpace(payload.SessionID), strings.TrimSpace(payload.ConversationID))
	userID := cmp.Or(strings.TrimSpace(payload.UserID), strings.TrimSpace(payload.UID), sessionID)
	if userID == "" {
		return ParseResult{}, ErrInvalidPayload
	}
	msgID := cmp.Or(strings.TrimSpace(payload.MessageID), strings.TrimSpace(payload.MsgID))
	if msgID == "" && payload.Timestamp <= 0 {
		return ParseResult{}, ErrInvalidPayload
	}
	if msgID == "" {
		sum := sha256.Sum256(body)
		msgID = "qiyu:" + hex.EncodeToString(sum[:16])
	}

	receivedAt := time.Now().UTC()
	if payload.Timestamp > 0 {
		ts := payload.Timestamp
		if ts > 1_000_000_000_000 {
			receivedAt = time.UnixMilli(ts).UTC()
		} else {
			receivedAt = time.Unix(ts, 0).UTC()
		}
	}

	extra := make(map[string]string)
	if staffID := strings.TrimSpace(payload.StaffID); staffID != "" {
		extra["staff_id"] = staffID
	}
	if sessionID != "" {
		extra["session_id"] = sessionID
	}
	if len(extra) == 0 {
		extra = nil
	}

	return ParseResult{
		Messages: []InboundMessage{
			{
				ChannelType:      TypeQiyu,
				ExternalEventID:  msgID,
				ExternalUserID:   userID,
				ExternalUserName: strings.TrimSpace(payload.UserName),
				Text:             text,
				MsgType:          cmp.Or(strings.TrimSpace(payload.MsgType), "text"),
				ChatID:           sessionID,
				MessageID:        msgID,
				Extra:            extra,
				RawPayload:       append([]byte(nil), body...),
				ReceivedAt:       receivedAt,
			},
		},
	}, nil
}

// Send delivers a normalized reply or human-handoff signal to the configured Qiyu callback URL.
func (a *QiyuAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	endpoint := strings.TrimSpace(cfg.WebhookURL)
	if endpoint == "" {
		return NewNonRetryableError("qiyu webhook_url is required", 0, nil)
	}

	transfer := false
	if v, ok := msg.Metadata["transfer_to_human"].(bool); ok {
		transfer = v
	}

	bodyMap := map[string]any{
		"channel":           TypeQiyu,
		"user_id":           msg.ExternalUserID,
		"answer":            msg.Text,
		"content_type":      cmp.Or(strings.TrimSpace(msg.ContentType), "text"),
		"reply_to_event_id": msg.ReplyToEventID,
		"transfer_to_human": transfer,
	}
	if len(msg.Metadata) > 0 {
		bodyMap["metadata"] = msg.Metadata
	}

	rawBody, err := json.Marshal(bodyMap)
	if err != nil {
		return NewNonRetryableError("marshal_payload", 0, err)
	}

	headers := map[string]string{}
	if tok := strings.TrimSpace(cfg.AccessToken); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}
	if secret := strings.TrimSpace(cfg.AppSecret); secret != "" {
		ts := fmt.Sprintf("%d", time.Now().Unix())
		headers[qiyuTimestampHeader] = ts
		headers[qiyuSignatureHeader] = "sha256=" + ComputeQiyuSignature(secret, ts, rawBody)
	}

	_, err = a.sender.postJSON(ctx, endpoint, headers, json.RawMessage(rawBody), "qiyu_send_reply")
	return err
}
