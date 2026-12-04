package channel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// GenFeishuWebhookSign computes the base64 HMAC-SHA256 signature required by Feishu
// custom group bots when signature verification is enabled ("<timestamp>\n<secret>").
func GenFeishuWebhookSign(secret string, timestamp int64) (string, error) {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" {
		return "", NewNonRetryableError("missing_webhook_secret", 0, errors.New("feishu webhook secret is required"))
	}
	stringToSign := fmt.Sprintf("%d\n%s", timestamp, trimmed)
	mac := hmac.New(sha256.New, []byte(stringToSign))
	if _, err := mac.Write(nil); err != nil {
		return "", fmt.Errorf("feishu webhook sign: %w", err)
	}
	return base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// SendWebhookCard delivers a Feishu interactive card payload to a custom group bot webhook,
// signing the request with timestamp + HMAC-SHA256 when webhookSecret is provided.
func (a *FeishuAdapter) SendWebhookCard(ctx context.Context, webhookURL, webhookSecret string, cardPayload map[string]any) error {
	targetURL := strings.TrimSpace(webhookURL)
	if targetURL == "" {
		return NewNonRetryableError("missing_webhook_url", 0, errors.New("feishu webhook_url is required"))
	}
	if len(cardPayload) == 0 {
		return NewNonRetryableError("empty_card_payload", 0, errors.New("feishu card payload is required"))
	}

	payload := map[string]any{
		"msg_type": "interactive",
		"card":     cardPayload,
	}
	if secret := strings.TrimSpace(webhookSecret); secret != "" {
		ts := time.Now().Unix()
		sign, err := GenFeishuWebhookSign(secret, ts)
		if err != nil {
			return err
		}
		payload["timestamp"] = strconv.FormatInt(ts, 10)
		payload["sign"] = sign
	}

	body, err := a.http.postJSON(ctx, targetURL, nil, payload, "feishu webhook card")
	if err != nil {
		return err
	}
	return checkFeishuAPIResponse(body, "feishu webhook card")
}
