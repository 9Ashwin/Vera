package channel

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func encryptWeComTestPayload(t *testing.T, encodingAESKey, corpID string, msg []byte) string {
	t.Helper()
	aesKey, err := decodeWeComAESKey(encodingAESKey)
	if err != nil {
		t.Fatalf("decodeWeComAESKey: %v", err)
	}
	var buf bytes.Buffer
	buf.WriteString("0123456789abcdef") // 16-byte random prefix
	var lenBytes [4]byte
	binary.BigEndian.PutUint32(lenBytes[:], uint32(len(msg)))
	buf.Write(lenBytes[:])
	buf.Write(msg)
	buf.WriteString(corpID)

	raw := buf.Bytes()
	padLen := 32 - (len(raw) % 32)
	raw = append(raw, bytes.Repeat([]byte{byte(padLen)}, padLen)...)

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	out := make([]byte, len(raw))
	cipher.NewCBCEncrypter(block, aesKey[:16]).CryptBlocks(out, raw)
	return base64.StdEncoding.EncodeToString(out)
}

func wecomTestSignature(token, ts, nonce, enc string) string {
	parts := []string{token, ts, nonce, enc}
	slices.Sort(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

func TestWeComSignatureDecryptAndKFTransfer(t *testing.T) {
	encodingKey := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	token := "wecom_tok_1"
	corpID := "wwcorp123"
	ts := "1733280111"
	nonce := "n_wecom"

	adapter := NewWeComAdapter(nil)
	cfg := ChannelConfig{
		CorpID:         corpID,
		Token:          token,
		EncodingAESKey: encodingKey,
	}

	// 1. GET echostr decryption & SHA1 signature verification.
	encEcho := encryptWeComTestPayload(t, encodingKey, corpID, []byte("echo-challenge-ok"))
	hdr := http.Header{}
	hdr.Set("X-WeCom-Msg-Signature", wecomTestSignature(token, ts, nonce, encEcho))
	hdr.Set("X-WeCom-Timestamp", ts)
	hdr.Set("X-WeCom-Nonce", nonce)
	hdr.Set("X-WeCom-EchoStr", encEcho)
	resEcho, err := adapter.ParseWebhook(t.Context(), cfg, hdr, nil)
	if err != nil {
		t.Fatalf("ParseWebhook GET echostr failed: %v", err)
	}
	if string(resEcho.ChallengeResponse) != "echo-challenge-ok" {
		t.Fatalf("ChallengeResponse = %q, want echo-challenge-ok", resEcho.ChallengeResponse)
	}

	badHdr := hdr.Clone()
	badHdr.Set("X-WeCom-Msg-Signature", "0000")
	if _, err := adapter.ParseWebhook(t.Context(), cfg, badHdr, nil); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("expected ErrInvalidVerificationToken, got %v", err)
	}

	// 2. Encrypted XML POST callback decryption.
	innerXML := []byte(`<xml><FromUserName><![CDATA[zhangsan]]></FromUserName><CreateTime>1733280222</CreateTime><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[企微密文测试]]></Content><MsgId>wm_enc_1</MsgId></xml>`)
	encXML := encryptWeComTestPayload(t, encodingKey, corpID, innerXML)
	postBody := fmt.Appendf(nil, `<xml><ToUserName><![CDATA[%s]]></ToUserName><Encrypt><![CDATA[%s]]></Encrypt></xml>`, corpID, encXML)
	postHdr := http.Header{}
	postHdr.Set("X-WeCom-Msg-Signature", wecomTestSignature(token, ts, nonce, encXML))
	postHdr.Set("X-WeCom-Timestamp", ts)
	postHdr.Set("X-WeCom-Nonce", nonce)
	resPost, err := adapter.ParseWebhook(t.Context(), cfg, postHdr, postBody)
	if err != nil || len(resPost.Messages) != 1 || resPost.Messages[0].Text != "企微密文测试" || resPost.Messages[0].ExternalUserID != "zhangsan" {
		t.Fatalf("unexpected encrypted XML ParseResult: %+v err=%v", resPost, err)
	}

	// 3. WeCom KF servicer transfer API.
	var transferBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"wc_tok_1"}`))
		case "/cgi-bin/kf/service_state/trans":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &transferBody)
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	kfAdapter := NewWeComKFAdapter(srv.Client())
	if err := kfAdapter.TransferKFServicer(t.Context(), ChannelConfig{
		CorpID:     corpID,
		AppSecret:  "sec_kf",
		OpenKfID:   "wk_01",
		APIBaseURL: srv.URL,
	}, "", "wm_cust_1", "servicer_li"); err != nil {
		t.Fatalf("TransferKFServicer failed: %v", err)
	}
	if transferBody["servicer_userid"] != "servicer_li" || transferBody["service_state"] != float64(3) || transferBody["open_kfid"] != "wk_01" {
		t.Fatalf("unexpected transfer payload: %+v", transferBody)
	}
}

func TestWeComLongConnClientWSStreamingAndMediaDecrypt(t *testing.T) {
	encodingKey := "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	aesKey, _ := decodeWeComAESKey(encodingKey)
	plainImg := []byte("HELLO_ENCRYPTED_WECOM_IMAGE")
	padLen := 32 - (len(plainImg) % 32)
	paddedImg := append(append([]byte(nil), plainImg...), bytes.Repeat([]byte{byte(padLen)}, padLen)...)
	block, _ := aes.NewCipher(aesKey)
	cipherImg := make([]byte, len(paddedImg))
	cipher.NewCBCEncrypter(block, aesKey[:16]).CryptBlocks(cipherImg, paddedImg)

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var mu sync.Mutex
	var respondFrames []weComWSFrame
	doneStream := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/media/img1" {
			_, _ = w.Write(cipherImg)
			return
		}
		if r.URL.Path != "/ws" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		var sub weComWSFrame
		if err := conn.ReadJSON(&sub); err != nil {
			return
		}
		if sub.Cmd != "aibot_subscribe" {
			return
		}
		_ = conn.WriteJSON(map[string]any{
			"headers": map[string]string{"req_id": sub.Headers.ReqID},
			"errcode": 0,
			"errmsg":  "ok",
		})

		_ = conn.WriteJSON(map[string]any{
			"cmd": "aibot_msg_callback",
			"headers": map[string]string{
				"req_id": "req_cb_1",
			},
			"body": map[string]any{
				"msgid":    "msg_ws_1",
				"chatid":   "wr_grp_1",
				"chattype": "group",
				"from":     map[string]string{"userid": "emp_chen"},
				"msgtype":  "text",
				"text":     map[string]string{"content": "@VeraBot 退款怎么退"},
				"quote":    map[string]any{"msgtype": "text", "text": map[string]string{"content": "原订单 #1001"}},
			},
		})

		for {
			var f weComWSFrame
			if err := conn.ReadJSON(&f); err != nil {
				return
			}
			if f.Cmd == "aibot_respond_msg" {
				mu.Lock()
				respondFrames = append(respondFrames, f)
				var b struct {
					Stream struct {
						Finish  bool   `json:"finish"`
						Content string `json:"content"`
					} `json:"stream"`
				}
				_ = json.Unmarshal(f.Body, &b)
				isDone := b.Stream.Finish
				mu.Unlock()
				if isDone {
					close(doneStream)
					return
				}
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	receivedCh := make(chan InboundMessage, 1)

	var client *WeComLongConnClient
	var err error
	client, err = NewWeComLongConnClient(
		ChannelConfig{
			BotID:      "bot_1",
			BotSecret:  "sec_1",
			BotName:    "VeraBot",
			WSEndpoint: wsURL,
		},
		func(ctx context.Context, msg InboundMessage) {
			receivedCh <- msg
			target := buildIMOutboundTarget(ChannelConfig{Locale: "zh"}, msg)
			sid, sErr := client.StartStream(ctx, ChannelConfig{Locale: "zh"}, target)
			if sErr != nil {
				return
			}
			_ = client.SendStreamChunk(ctx, ChannelConfig{}, target, sid, "请提供订单号")
			_ = client.EndStream(ctx, ChannelConfig{}, target, sid, "已为您提交退款指引")
		},
		WithWeComWSDialer(websocket.DefaultDialer),
		WithWeComWSHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewWeComLongConnClient: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() {
		_ = client.Start(ctx)
	}()

	var got InboundMessage
	select {
	case got = <-receivedCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for inbound aibot_msg_callback")
	}
	if got.Text != "退款怎么退" || got.QuotedText != "原订单 #1001" || got.ExternalUserID != "emp_chen" {
		t.Fatalf("unexpected WS InboundMessage: %+v", got)
	}

	select {
	case <-doneStream:
	case <-ctx.Done():
		t.Fatal("timed out waiting for finished stream frame")
	}

	mu.Lock()
	frameCount := len(respondFrames)
	mu.Unlock()
	if frameCount < 3 {
		t.Fatalf("expected >= 3 stream frames (start, chunk, finish), got %d", frameCount)
	}

	// Test DownloadFile encrypted AES decrypt.
	decBytes, _, _, err := client.DownloadFile(t.Context(), ChannelConfig{}, InboundMessage{
		FileName: "photo.jpg",
		Extra: map[string]string{
			"file_url": srv.URL + "/media/img1",
			"aes_key":  encodingKey,
		},
	})
	if err != nil {
		t.Fatalf("WS DownloadFile decrypt failed: %v", err)
	}
	if string(decBytes) != string(plainImg) {
		t.Fatalf("decrypted media = %q, want %q", decBytes, plainImg)
	}
}
