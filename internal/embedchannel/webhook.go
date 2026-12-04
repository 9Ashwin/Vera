package embedchannel

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/channel"
)

const (
	webhookTimeout   = 5 * time.Second
	webhookUserAgent = "Vera-Embed-Webhook/1.0"
)

// ValidateWebhookURL validates that an Embed Channel outbound webhook uses https://
// and does not point to localhost or private/internal IP literals.
func ValidateWebhookURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || !parsed.IsAbs() {
		return "", errors.New("webhook_url must be an absolute URL")
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return "", errors.New("webhook_url must use https://")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return "", errors.New("webhook_url hostname is required")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return "", errors.New("webhook_url cannot target local or internal hostnames")
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := channel.ValidatePublicIP(ip); err != nil {
			return "", err
		}
	}
	return parsed.String(), nil
}

// WebhookEvent is the JSON envelope emitted for Embed Channel lifecycle events.
type WebhookEvent struct {
	Type           string         `json:"type"`
	ChannelID      string         `json:"channel_id"`
	ConversationID string         `json:"conversation_id"`
	Timestamp      string         `json:"timestamp"`
	Query          string         `json:"query,omitempty"`
	Content        string         `json:"content,omitempty"`
	Reason         string         `json:"reason,omitempty"`
	Payload        map[string]any `json:"payload,omitempty"`
}

// WebhookDispatcher delivers HMAC-signed Embed Channel callbacks via an SSRF-safe HTTP client.
type WebhookDispatcher struct {
	client *http.Client
}

// NewWebhookDispatcher creates a dispatcher using a strict SSRF-safe HTTP client with 5s timeout.
func NewWebhookDispatcher(customClient *http.Client) *WebhookDispatcher {
	client := customClient
	if client == nil {
		client = channel.NewSSRFSafeHTTPClient(webhookTimeout)
	}
	return &WebhookDispatcher{client: client}
}

// DispatchAsync triggers best-effort async webhook delivery in a bounded background goroutine.
func (d *WebhookDispatcher) DispatchAsync(webhookURL, secret string, evt WebhookEvent) {
	webhookURL = strings.TrimSpace(webhookURL)
	if d == nil || webhookURL == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), webhookTimeout)
		defer cancel()
		if err := d.DispatchSync(ctx, webhookURL, secret, evt); err != nil {
			slog.Warn("embed webhook delivery failed",
				"channel_id", evt.ChannelID,
				"conversation_id", evt.ConversationID,
				"event_type", evt.Type,
				"error", err,
			)
		}
	}()
}

// DispatchSync posts a signed JSON webhook event synchronously and returns any transport or 4xx/5xx error.
func (d *WebhookDispatcher) DispatchSync(ctx context.Context, webhookURL, secret string, evt WebhookEvent) error {
	webhookURL = strings.TrimSpace(webhookURL)
	if webhookURL == "" {
		return nil
	}
	if evt.Timestamp == "" {
		evt.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	body, err := json.Marshal(evt)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", webhookUserAgent)
	if strings.TrimSpace(secret) != "" {
		mac := hmac.New(sha256.New, []byte(strings.TrimSpace(secret)))
		mac.Write(body)
		req.Header.Set("X-Vera-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("webhook endpoint returned HTTP " + resp.Status)
	}
	return nil
}
