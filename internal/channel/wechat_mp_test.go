package channel

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func computeWeChatMPSig(token, ts, nonce string) string {
	parts := []string{token, ts, nonce}
	slices.Sort(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

func TestWeChatMPGETChallengeImageAndDownload(t *testing.T) {
	adapter := NewWeChatMPAdapter(nil)
	cfg := ChannelConfig{Token: "vera_mp_token"}

	hdr := make(http.Header)
	hdr.Set("X-WeChat-Signature", computeWeChatMPSig("vera_mp_token", "1733280000", "nonce123"))
	hdr.Set("X-WeChat-Timestamp", "1733280000")
	hdr.Set("X-WeChat-Nonce", "nonce123")
	hdr.Set("X-WeChat-EchoStr", "echo_ok_999")

	res, err := adapter.ParseWebhook(t.Context(), cfg, hdr, nil)
	if err != nil {
		t.Fatalf("GET echostr verification failed: %v", err)
	}
	if string(res.ChallengeResponse) != "echo_ok_999" || res.ChallengeContentType != "text/plain; charset=utf-8" {
		t.Fatalf("unexpected challenge result: %q (%s)", res.ChallengeResponse, res.ChallengeContentType)
	}

	badHdr := hdr.Clone()
	badHdr.Set("X-WeChat-Signature", "0000bad")
	if _, err := adapter.ParseWebhook(t.Context(), cfg, badHdr, nil); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("expected ErrInvalidVerificationToken for invalid signature, got %v", err)
	}

	// XML image message parsing
	imgXML := []byte(`<xml>
		<ToUserName><![CDATA[gh_test]]></ToUserName>
		<FromUserName><![CDATA[oUser_img_1]]></FromUserName>
		<CreateTime>1733280500</CreateTime>
		<MsgType><![CDATA[image]]></MsgType>
		<PicUrl><![CDATA[https://example.com/pic.jpg]]></PicUrl>
		<MediaId><![CDATA[mp_media_777]]></MediaId>
		<MsgId>9988776655</MsgId>
	</xml>`)
	imgRes, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, imgXML)
	if err != nil || len(imgRes.Messages) != 1 {
		t.Fatalf("WeChat MP image XML parse failed: err=%v res=%+v", err, imgRes)
	}
	m := imgRes.Messages[0]
	if m.MsgType != "image" || m.Text != "[图片]" || m.FileKey != "mp_media_777" || m.Extra["file_url"] != "https://example.com/pic.jpg" {
		t.Fatalf("unexpected parsed MP image message: %+v", m)
	}

	// DownloadFile via /cgi-bin/media/get fallback
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/token":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"mp_tok_1"}`))
		case "/cgi-bin/media/get":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("JPEG_BYTES_OK"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dlAdapter := NewWeChatMPAdapter(srv.Client())
	raw, name, ct, err := dlAdapter.DownloadFile(t.Context(), ChannelConfig{
		AppID:      "wx_mp_app",
		AppSecret:  "wx_mp_sec",
		APIBaseURL: srv.URL,
	}, InboundMessage{FileKey: "mp_media_777"})
	if err != nil {
		t.Fatalf("DownloadFile failed: %v", err)
	}
	if string(raw) != "JPEG_BYTES_OK" || name != "mp_media_777" || ct != "image/jpeg" {
		t.Fatalf("unexpected DownloadFile output: raw=%q name=%q ct=%q", raw, name, ct)
	}
}
