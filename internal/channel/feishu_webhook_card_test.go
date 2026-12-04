package channel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestGenFeishuWebhookSign(t *testing.T) {
	if _, err := GenFeishuWebhookSign("   ", 1700000000); err == nil {
		t.Fatal("expected error for empty webhook secret")
	}

	const secret = "sec_test_123"
	const ts int64 = 1700000000
	got, err := GenFeishuWebhookSign(secret, ts)
	if err != nil {
		t.Fatalf("GenFeishuWebhookSign error: %v", err)
	}

	mac := hmac.New(sha256.New, []byte("1700000000\nsec_test_123"))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if got != want {
		t.Fatalf("sign mismatch: got %q, want %q", got, want)
	}
}

func TestFeishuAdapterSendWebhookCard(t *testing.T) {
	t.Run("signed request", func(t *testing.T) {
		var captured map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			_, _ = w.Write([]byte(`{"StatusCode":0,"StatusMessage":"success"}`))
		}))
		defer srv.Close()

		adapter := NewFeishuAdapter(srv.Client())
		card := map[string]any{"header": map[string]any{"title": map[string]any{"tag": "plain_text", "content": "Test"}}}
		if err := adapter.SendWebhookCard(context.Background(), srv.URL, "hook-secret", card); err != nil {
			t.Fatalf("SendWebhookCard error: %v", err)
		}

		if captured["msg_type"] != "interactive" {
			t.Fatalf("unexpected msg_type: %v", captured["msg_type"])
		}
		tsStr, _ := captured["timestamp"].(string)
		ts, err := strconv.ParseInt(tsStr, 10, 64)
		if err != nil || ts <= 0 {
			t.Fatalf("invalid timestamp: %v", captured["timestamp"])
		}
		wantSign, err := GenFeishuWebhookSign("hook-secret", ts)
		if err != nil {
			t.Fatalf("GenFeishuWebhookSign: %v", err)
		}
		if captured["sign"] != wantSign {
			t.Fatalf("sign mismatch: got %v, want %v", captured["sign"], wantSign)
		}
	})

	t.Run("unsigned and api error", func(t *testing.T) {
		var hasSign bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, hasSign = body["sign"]
			_, _ = w.Write([]byte(`{"code":19021,"msg":"sign match fail"}`))
		}))
		defer srv.Close()

		adapter := NewFeishuAdapter(srv.Client())
		err := adapter.SendWebhookCard(context.Background(), srv.URL, "", map[string]any{"elements": []any{}})
		if err == nil || !strings.Contains(err.Error(), "19021") {
			t.Fatalf("expected error containing code 19021, got %v", err)
		}
		if hasSign {
			t.Fatal("expected sign field to be omitted when secret is empty")
		}
	})
}
