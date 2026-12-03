package channel

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRegistryAndConfigParsing(t *testing.T) {
	reg := NewRegistry(nil)
	gotTypes := reg.Types()
	wantTypes := []string{TypeFeishu, TypeWebhook, TypeWeChatMP, TypeWeCom, TypeWeComKF}
	if !slices.Equal(gotTypes, wantTypes) {
		t.Fatalf("Types() = %v, want %v", gotTypes, wantTypes)
	}

	for _, typ := range append(slices.Clone(wantTypes), "wecom_kf") {
		if _, ok := reg.Get(typ); !ok {
			t.Fatalf("Registry.Get(%q) = false, want true", typ)
		}
	}
	if _, ok := reg.Get("unknown_channel"); ok {
		t.Fatal("Registry.Get(unknown_channel) = true, want false")
	}

	cfg, err := ParseChannelConfig(json.RawMessage(`{
		"app_id": "cli_123",
		"corp_secret": "sec_456",
		"open_kfid": "wk_kf_01",
		"verify_token": "tok_verify",
		"webhook": "https://example.com/hook",
		"debounce_ms": 250,
		"custom_flag": true
	}`))
	if err != nil {
		t.Fatalf("ParseChannelConfig failed: %v", err)
	}
	if cfg.AppID != "cli_123" || cfg.AppSecret != "sec_456" || cfg.OpenKfID != "wk_kf_01" ||
		cfg.VerificationToken != "tok_verify" || cfg.WebhookURL != "https://example.com/hook" {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}
	if cfg.Extra["debounce_ms"] != float64(250) || cfg.Extra["custom_flag"] != true {
		t.Fatalf("expected extra fields preserved, got: %+v", cfg.Extra)
	}
}

func TestFeishuAdapterParseWebhook(t *testing.T) {
	adapter := NewFeishuAdapter(nil)

	t.Run("url verification challenge", func(t *testing.T) {
		body := []byte(`{"type":"url_verification","challenge":"chal-xyz-123","token":"verify-ok"}`)
		res, err := adapter.ParseWebhook(t.Context(), ChannelConfig{VerificationToken: "verify-ok"}, nil, body)
		if err != nil {
			t.Fatalf("ParseWebhook challenge error: %v", err)
		}
		if res.ChallengeContentType != "application/json" {
			t.Fatalf("unexpected content type: %q", res.ChallengeContentType)
		}
		var out map[string]string
		if err := json.Unmarshal(res.ChallengeResponse, &out); err != nil {
			t.Fatalf("unmarshal challenge response: %v", err)
		}
		if out["challenge"] != "chal-xyz-123" {
			t.Fatalf("challenge = %q, want chal-xyz-123", out["challenge"])
		}
	})

	t.Run("verification token mismatch", func(t *testing.T) {
		body := []byte(`{"type":"url_verification","challenge":"chal-1","token":"wrong-token"}`)
		_, err := adapter.ParseWebhook(t.Context(), ChannelConfig{VerificationToken: "expected-token"}, nil, body)
		if !errors.Is(err, ErrInvalidVerificationToken) {
			t.Fatalf("expected ErrInvalidVerificationToken, got %v", err)
		}

		v2Body := []byte(`{
			"schema":"2.0",
			"header":{"event_id":"evt-1","event_type":"im.message.receive_v1","token":"bad"},
			"event":{"sender":{"sender_id":{"open_id":"ou_1"}},"message":{"message_id":"om_1","message_type":"text","content":"{\"text\":\"hi\"}"}}
		}`)
		_, err = adapter.ParseWebhook(t.Context(), ChannelConfig{VerificationToken: "expected-token"}, nil, v2Body)
		if !errors.Is(err, ErrInvalidVerificationToken) {
			t.Fatalf("expected ErrInvalidVerificationToken on v2 event, got %v", err)
		}
	})

	t.Run("native v2 im.message.receive_v1", func(t *testing.T) {
		body := []byte(`{
			"schema": "2.0",
			"header": {
				"event_id": "evt_feishu_1001",
				"event_type": "im.message.receive_v1",
				"create_time": "1733280000000",
				"token": "tok_v2"
			},
			"event": {
				"sender": {
					"sender_id": {
						"open_id": "ou_customer_99",
						"user_id": "u_99"
					},
					"sender_type": "user"
				},
				"message": {
					"message_id": "om_msg_1001",
					"message_type": "text",
					"content": "{\"text\":\"请问发货单号是多少？\"}",
					"create_time": "1733280000000"
				}
			}
		}`)
		res, err := adapter.ParseWebhook(t.Context(), ChannelConfig{VerificationToken: "tok_v2"}, nil, body)
		if err != nil {
			t.Fatalf("ParseWebhook v2 error: %v", err)
		}
		if len(res.Messages) != 1 {
			t.Fatalf("expected 1 message, got %d", len(res.Messages))
		}
		msg := res.Messages[0]
		if msg.ChannelType != TypeFeishu || msg.ExternalEventID != "evt_feishu_1001" ||
			msg.ExternalUserID != "ou_customer_99" || msg.Text != "请问发货单号是多少？" || msg.MsgType != "text" {
			t.Fatalf("unexpected v2 InboundMessage: %+v", msg)
		}
		if msg.ReceivedAt.UnixMilli() != 1733280000000 {
			t.Fatalf("ReceivedAt = %d, want 1733280000000", msg.ReceivedAt.UnixMilli())
		}
	})

	t.Run("simplified Vera webhook payload", func(t *testing.T) {
		body := []byte(`{"external_id":"feishu-user-burst-1","message":"FEISHU-PART-1 你好在吗"}`)
		res, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, body)
		if err != nil {
			t.Fatalf("ParseWebhook simplified error: %v", err)
		}
		if len(res.Messages) != 1 {
			t.Fatalf("expected 1 message, got %d", len(res.Messages))
		}
		msg := res.Messages[0]
		if msg.ExternalUserID != "feishu-user-burst-1" || msg.Text != "FEISHU-PART-1 你好在吗" || msg.ExternalEventID != "" {
			t.Fatalf("unexpected simplified InboundMessage: %+v", msg)
		}
	})
}

func TestFeishuAdapterSendAndSSRF(t *testing.T) {
	t.Run("default SSRF client blocks loopback webhook", func(t *testing.T) {
		adapter := NewFeishuAdapter(nil)
		err := adapter.Send(t.Context(), ChannelConfig{WebhookURL: "http://127.0.0.1:9999/hook"}, OutboundMessage{
			ExternalUserID: "ou_1",
			Text:           "hello",
		})
		if err == nil || !IsNonRetryable(err) {
			t.Fatalf("expected non-retryable SSRF error, got %v", err)
		}
	})

	t.Run("webhook and open api send with injected test client", func(t *testing.T) {
		var webhookCalls atomic.Int32
		var tokenCalls atomic.Int32
		var imCalls atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			switch r.URL.Path {
			case "/bot/hook":
				webhookCalls.Add(1)
				if !strings.Contains(string(raw), "hello bot") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"StatusCode":0,"StatusMessage":"success"}`))
			case "/open-apis/auth/v3/tenant_access_token/internal":
				tokenCalls.Add(1)
				_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-token-123"}`))
			case "/open-apis/im/v1/messages":
				imCalls.Add(1)
				if r.Header.Get("Authorization") != "Bearer t-token-123" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		adapter := NewFeishuAdapter(srv.Client())
		if err := adapter.Send(t.Context(), ChannelConfig{WebhookURL: srv.URL + "/bot/hook"}, OutboundMessage{Text: "hello bot"}); err != nil {
			t.Fatalf("webhook send failed: %v", err)
		}
		if err := adapter.Send(t.Context(), ChannelConfig{
			AppID:      "cli_a",
			AppSecret:  "sec_b",
			APIBaseURL: srv.URL,
		}, OutboundMessage{ExternalUserID: "ou_user_1", Text: "hello api"}); err != nil {
			t.Fatalf("open api send failed: %v", err)
		}
		if webhookCalls.Load() != 1 || tokenCalls.Load() != 1 || imCalls.Load() != 1 {
			t.Fatalf("unexpected call counts webhook=%d token=%d im=%d", webhookCalls.Load(), tokenCalls.Load(), imCalls.Load())
		}
	})
}

func TestWeComAndWeChatMPParsing(t *testing.T) {
	t.Run("WeCom KF XML sync trigger", func(t *testing.T) {
		adapter := NewWeComKFAdapter(nil)
		xmlBody := []byte(`<xml>
			<ToUserName><![CDATA[ww123456]]></ToUserName>
			<CreateTime>1733280100</CreateTime>
			<MsgType><![CDATA[event]]></MsgType>
			<Event><![CDATA[kf_msg_or_event]]></Event>
			<Token><![CDATA[SYNC_TOK_99]]></Token>
			<OpenKfId><![CDATA[wk_open_kf_01]]></OpenKfId>
		</xml>`)
		res, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, xmlBody)
		if err != nil {
			t.Fatalf("ParseWebhook WeCom KF XML failed: %v", err)
		}
		if !res.SyncTrigger || res.SyncToken != "SYNC_TOK_99" || res.OpenKfID != "wk_open_kf_01" {
			t.Fatalf("unexpected WeCom KF ParseResult: %+v", res)
		}
	})

	t.Run("WeCom simplified JSON fallback", func(t *testing.T) {
		adapter := NewWeComAdapter(nil)
		res, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, []byte(`{"external_id":"wm_u1","message":"查下订单"}`))
		if err != nil {
			t.Fatalf("ParseWebhook WeCom JSON failed: %v", err)
		}
		if len(res.Messages) != 1 || res.Messages[0].ExternalUserID != "wm_u1" || res.Messages[0].Text != "查下订单" {
			t.Fatalf("unexpected WeCom JSON result: %+v", res)
		}
	})

	t.Run("WeChat MP XML & JSON", func(t *testing.T) {
		adapter := NewWeChatMPAdapter(nil)
		xmlBody := []byte(`<xml>
			<ToUserName><![CDATA[gh_official]]></ToUserName>
			<FromUserName><![CDATA[oUser_wx_88]]></FromUserName>
			<CreateTime>1733280200</CreateTime>
			<MsgType><![CDATA[text]]></MsgType>
			<Content><![CDATA[公众号咨询退款进度]]></Content>
			<MsgId>665544332211</MsgId>
		</xml>`)
		res, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, xmlBody)
		if err != nil {
			t.Fatalf("WeChat MP XML parse failed: %v", err)
		}
		if len(res.Messages) != 1 {
			t.Fatalf("expected 1 message, got %d", len(res.Messages))
		}
		msg := res.Messages[0]
		if msg.ChannelType != TypeWeChatMP || msg.ExternalUserID != "oUser_wx_88" ||
			msg.ExternalEventID != "665544332211" || msg.Text != "公众号咨询退款进度" {
			t.Fatalf("unexpected WeChat MP XML message: %+v", msg)
		}

		jsonBody := []byte(`{"user_id":"wx_json_user","content":"发票怎么申请","event_id":"wx_evt_2"}`)
		resJSON, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, jsonBody)
		if err != nil {
			t.Fatalf("WeChat MP JSON parse failed: %v", err)
		}
		if len(resJSON.Messages) != 1 || resJSON.Messages[0].ExternalUserID != "wx_json_user" ||
			resJSON.Messages[0].ExternalEventID != "wx_evt_2" || resJSON.Messages[0].Text != "发票怎么申请" {
			t.Fatalf("unexpected WeChat MP JSON result: %+v", resJSON)
		}
	})
}

func TestWebhookAdapterEventIDRules(t *testing.T) {
	adapter := NewWebhookAdapter(nil)

	// 1. Explicit event_id preserved.
	res1, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, []byte(`{
		"external_id":"u-1","message":"hello","event_id":"evt-explicit-1"
	}`))
	if err != nil {
		t.Fatalf("ParseWebhook explicit id failed: %v", err)
	}
	if res1.Messages[0].ExternalEventID != "evt-explicit-1" {
		t.Fatalf("ExternalEventID = %q, want evt-explicit-1", res1.Messages[0].ExternalEventID)
	}

	// 2. Explicit timestamp without event_id derives deterministic SHA-256 event ID.
	payloadWithTS := []byte(`{"sender_id":"u-2","text":"ping","timestamp":1733280300}`)
	res2a, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, payloadWithTS)
	if err != nil {
		t.Fatalf("ParseWebhook timestamp failed: %v", err)
	}
	res2b, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, payloadWithTS)
	if err != nil {
		t.Fatalf("ParseWebhook timestamp repeat failed: %v", err)
	}
	if !strings.HasPrefix(res2a.Messages[0].ExternalEventID, "sha256:") ||
		res2a.Messages[0].ExternalEventID != res2b.Messages[0].ExternalEventID {
		t.Fatalf("expected deterministic sha256 event id, got %q vs %q",
			res2a.Messages[0].ExternalEventID, res2b.Messages[0].ExternalEventID)
	}

	// 3. No event_id and no timestamp leaves ExternalEventID empty so manual test pings are not dropped.
	res3, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, []byte(`{"user_id":"u-3","content":"manual test ping"}`))
	if err != nil {
		t.Fatalf("ParseWebhook manual ping failed: %v", err)
	}
	if res3.Messages[0].ExternalEventID != "" {
		t.Fatalf("expected empty ExternalEventID when id and timestamp are absent, got %q", res3.Messages[0].ExternalEventID)
	}
}
