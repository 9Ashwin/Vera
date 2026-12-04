package channel

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func encryptFeishuTestPayload(t *testing.T, encryptKey string, plain []byte) string {
	t.Helper()
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	padLen := aes.BlockSize - (len(plain) % aes.BlockSize)
	padded := append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
	iv := []byte("1234567890abcdef")
	out := make([]byte, aes.BlockSize+len(padded))
	copy(out[:aes.BlockSize], iv)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out[aes.BlockSize:], padded)
	return base64.StdEncoding.EncodeToString(out)
}

func TestLarkAdapterDefaults(t *testing.T) {
	lark := NewLarkAdapter(nil)
	if lark.Type() != TypeLark {
		t.Fatalf("Type() = %q, want %q", lark.Type(), TypeLark)
	}
	if got := lark.resolveAPIBaseURL(ChannelConfig{}); got != "https://open.larksuite.com" {
		t.Fatalf("Lark default base URL = %q", got)
	}
	feishu := NewFeishuAdapter(nil)
	if got := feishu.resolveAPIBaseURL(ChannelConfig{}); got != "https://open.feishu.cn" {
		t.Fatalf("Feishu default base URL = %q", got)
	}
}

func TestFeishuEncryptedWebhookAndSignature(t *testing.T) {
	adapter := NewFeishuAdapter(nil)
	encryptKey := "feishu-test-encrypt-key"
	plain := []byte(`{
		"schema":"2.0",
		"header":{"event_id":"evt_enc_1","event_type":"im.message.receive_v1","token":"tok_ok"},
		"event":{
			"sender":{"sender_id":{"open_id":"ou_sender_1"},"sender_type":"user"},
			"message":{"message_id":"om_enc_1","chat_id":"oc_chat_1","chat_type":"p2p","message_type":"text","content":"{\"text\":\"加密消息你好\"}"}
		}
	}`)
	encB64 := encryptFeishuTestPayload(t, encryptKey, plain)
	body, _ := json.Marshal(map[string]string{"encrypt": encB64})

	ts := "1733280000"
	nonce := "nonce_xyz"
	sum := sha256.Sum256([]byte(ts + nonce + encryptKey + string(body)))
	headers := http.Header{
		"X-Lark-Request-Timestamp": []string{ts},
		"X-Lark-Request-Nonce":     []string{nonce},
		"X-Lark-Signature":         []string{hex.EncodeToString(sum[:])},
	}

	cfg := ChannelConfig{EncryptKey: encryptKey, VerificationToken: "tok_ok"}
	res, err := adapter.ParseWebhook(t.Context(), cfg, headers, body)
	if err != nil {
		t.Fatalf("ParseWebhook encrypted failed: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Text != "加密消息你好" || res.Messages[0].ChatID != "oc_chat_1" {
		t.Fatalf("unexpected decrypted message: %+v", res.Messages)
	}

	badHeaders := headers.Clone()
	badHeaders.Set("X-Lark-Signature", "deadbeef")
	if _, err := adapter.ParseWebhook(t.Context(), cfg, badHeaders, body); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("expected ErrInvalidVerificationToken for bad signature, got %v", err)
	}
}

func TestFeishuPostImageFileAndGroupMentionGuard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t_bot_tok","expire":7200}`))
		case "/open-apis/bot/v3/info":
			_, _ = w.Write([]byte(`{"code":0,"bot":{"open_id":"ou_bot_self"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewFeishuAdapter(srv.Client())
	cfg := ChannelConfig{AppID: "cli_1", AppSecret: "sec_1", APIBaseURL: srv.URL}

	// 1. Group message NOT mentioning bot -> ignored cleanly (0 messages).
	noMention := []byte(`{
		"schema":"2.0",
		"header":{"event_id":"evt_g1","event_type":"im.message.receive_v1"},
		"event":{
			"sender":{"sender_id":{"open_id":"ou_u1"},"sender_type":"user"},
			"message":{"message_id":"om_g1","chat_id":"oc_grp","chat_type":"group","message_type":"text","content":"{\"text\":\"你们好\"}","mentions":[]}
		}
	}`)
	res1, err := adapter.ParseWebhook(t.Context(), cfg, nil, noMention)
	if err != nil || len(res1.Messages) != 0 {
		t.Fatalf("expected group non-@bot message ignored, got len=%d err=%v", len(res1.Messages), err)
	}

	// 2. Group message mentioning bot -> accepted and placeholder stripped.
	withMention := []byte(`{
		"schema":"2.0",
		"header":{"event_id":"evt_g2","event_type":"im.message.receive_v1"},
		"event":{
			"sender":{"sender_id":{"open_id":"ou_u1"},"sender_type":"user"},
			"message":{
				"message_id":"om_g2","chat_id":"oc_grp","chat_type":"group","thread_id":"omt_1",
				"message_type":"text","content":"{\"text\":\"@_user_1 查订单\"}",
				"mentions":[{"key":"@_user_1","id":{"open_id":"ou_bot_self"},"name":"Vera"}]
			}
		}
	}`)
	res2, err := adapter.ParseWebhook(t.Context(), cfg, nil, withMention)
	if err != nil || len(res2.Messages) != 1 || res2.Messages[0].Text != "查订单" || res2.Messages[0].ThreadID != "omt_1" {
		t.Fatalf("unexpected mentioned group result: %+v err=%v", res2, err)
	}

	// 3. Post, image, file content parsing in p2p chat.
	postBody := []byte(`{
		"schema":"2.0",
		"header":{"event_id":"evt_p1","event_type":"im.message.receive_v1"},
		"event":{
			"sender":{"sender_id":{"open_id":"ou_u2"},"sender_type":"user"},
			"message":{"message_id":"om_p1","chat_type":"p2p","message_type":"post","content":"{\"zh_cn\":{\"title\":\"退货申请\",\"content\":[[{\"tag\":\"text\",\"text\":\"商品有划痕\"},{\"tag\":\"img\",\"image_key\":\"img_v3_01\"}]]}}"}
		}
	}`)
	resPost, err := adapter.ParseWebhook(t.Context(), cfg, nil, postBody)
	if err != nil || len(resPost.Messages) != 1 {
		t.Fatalf("post parse failed: %+v err=%v", resPost, err)
	}
	if !strings.Contains(resPost.Messages[0].Text, "退货申请") || resPost.Messages[0].FileKey != "img_v3_01" {
		t.Fatalf("unexpected post message: %+v", resPost.Messages[0])
	}

	fileBody := []byte(`{
		"schema":"2.0",
		"header":{"event_id":"evt_f1","event_type":"im.message.receive_v1"},
		"event":{
			"sender":{"sender_id":{"open_id":"ou_u2"},"sender_type":"user"},
			"message":{"message_id":"om_f1","chat_type":"p2p","message_type":"file","content":"{\"file_key\":\"file_k_9\",\"file_name\":\"invoice.pdf\"}"}
		}
	}`)
	resFile, err := adapter.ParseWebhook(t.Context(), cfg, nil, fileBody)
	if err != nil || len(resFile.Messages) != 1 || resFile.Messages[0].FileKey != "file_k_9" || resFile.Messages[0].FileName != "invoice.pdf" {
		t.Fatalf("unexpected file message: %+v err=%v", resFile, err)
	}
}

func TestFeishuReplyFallbackCardKitStreamAndFileDownload(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var seqs []int
	var recalled atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()

		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok_card","expire":7200}`))
		case "/open-apis/im/v1/messages/om_reply_1/reply":
			_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_out_1"}}`))
		case "/open-apis/im/v1/messages/om_recalled/reply":
			recalled.Store(true)
			_, _ = w.Write([]byte(`{"code":230071,"msg":"message recalled"}`))
		case "/open-apis/im/v1/messages":
			_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_direct_2"}}`))
		case "/open-apis/cardkit/v1/cards":
			_, _ = w.Write([]byte(`{"code":0,"data":{"card_id":"card_777"}}`))
		case "/open-apis/cardkit/v1/cards/card_777/elements/streaming_content/content":
			var req struct {
				Sequence int `json:"sequence"`
			}
			_ = json.Unmarshal(bodyBytes, &req)
			mu.Lock()
			seqs = append(seqs, req.Sequence)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0}`))
		case "/open-apis/cardkit/v1/cards/card_777/settings":
			var req struct {
				Sequence int `json:"sequence"`
			}
			_ = json.Unmarshal(bodyBytes, &req)
			mu.Lock()
			seqs = append(seqs, req.Sequence)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0}`))
		case "/open-apis/im/v1/messages/om_f1/resources/img_key_1":
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''%E5%8F%91%E7%A5%A8.png")
			_, _ = w.Write([]byte("PNG_DATA_OK"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter := NewFeishuAdapter(srv.Client())
	cfg := ChannelConfig{AppID: "cli_c", AppSecret: "sec_c", APIBaseURL: srv.URL}

	// Reply fallback when message recalled (230071).
	if err := adapter.Send(t.Context(), cfg, OutboundMessage{
		ExternalUserID: "ou_1",
		ReplyToEventID: "om_recalled",
		Text:           "补发回复",
	}); err != nil {
		t.Fatalf("Send fallback failed: %v", err)
	}
	if !recalled.Load() {
		t.Fatal("expected reply endpoint attempt before fallback")
	}

	// Interactive card dispatch.
	if err := adapter.SendInteractiveCard(t.Context(), cfg, "open_id", "ou_emp_1", map[string]any{
		"header": map[string]any{"title": map[string]string{"tag": "plain_text", "content": "Handoff"}},
	}); err != nil {
		t.Fatalf("SendInteractiveCard failed: %v", err)
	}

	// CardKit streaming lifecycle.
	target := OutboundMessage{
		ExternalUserID: "ou_1",
		ReplyToEventID: "om_reply_1",
		Metadata:       map[string]any{"reply_in_thread": true},
	}
	cardID, err := adapter.StartStream(t.Context(), cfg, target)
	if err != nil || cardID != "card_777" {
		t.Fatalf("StartStream = (%q, %v), want card_777", cardID, err)
	}
	if err := adapter.SendStreamChunk(t.Context(), cfg, target, cardID, "正在查询"); err != nil {
		t.Fatalf("SendStreamChunk 1: %v", err)
	}
	if err := adapter.SendStreamChunk(t.Context(), cfg, target, cardID, "正在查询您的订单"); err != nil {
		t.Fatalf("SendStreamChunk 2: %v", err)
	}
	if err := adapter.EndStream(t.Context(), cfg, target, cardID, "已完成查询：已发货"); err != nil {
		t.Fatalf("EndStream: %v", err)
	}
	mu.Lock()
	gotSeqs := append([]int(nil), seqs...)
	mu.Unlock()
	if len(gotSeqs) != 4 || gotSeqs[0] != 1 || gotSeqs[1] != 2 || gotSeqs[2] != 3 || gotSeqs[3] != 4 {
		t.Fatalf("unexpected CardKit monotonic sequences: %v", gotSeqs)
	}

	// FileDownloader + path traversal guard.
	if _, _, _, err := adapter.DownloadFile(t.Context(), cfg, InboundMessage{MessageID: "om_f1", FileKey: "../secret"}); err == nil || !IsNonRetryable(err) {
		t.Fatalf("expected non-retryable path traversal rejection, got %v", err)
	}
	data, fname, ct, err := adapter.DownloadFile(t.Context(), cfg, InboundMessage{MessageID: "om_f1", FileKey: "img_key_1", MsgType: "image"})
	if err != nil {
		t.Fatalf("DownloadFile failed: %v", err)
	}
	if string(data) != "PNG_DATA_OK" || fname != "发票.png" || ct != "image/png" {
		t.Fatalf("unexpected DownloadFile result: data=%q fname=%q ct=%q", data, fname, ct)
	}
}
