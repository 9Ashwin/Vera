package channel

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQiyuAdapter_ParseWebhookAndAuth(t *testing.T) {
	t.Parallel()

	adapter := NewQiyuAdapter(nil)
	body := []byte(`{
		"session_id": "qy_sess_1001",
		"message_id": "qy_msg_9001",
		"user_id": "qy_uid_42",
		"user_name": "Alice",
		"query": "Where is my parcel?",
		"staff_id": "staff_7",
		"timestamp": 1735689600
	}`)

	cfg := ChannelConfig{
		AppSecret:         "qiyu-hmac-secret",
		VerificationToken: "qiyu-bearer-tok",
	}

	// Missing signature must fail closed.
	if _, err := adapter.ParseWebhook(t.Context(), cfg, http.Header{}, body); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatalf("missing signature err = %v, want ErrInvalidVerificationToken", err)
	}

	// Valid HMAC signature + Bearer token succeeds.
	hdr := make(http.Header)
	hdr.Set(qiyuTimestampHeader, "1735689600")
	hdr.Set(qiyuSignatureHeader, "sha256="+ComputeQiyuSignature(cfg.AppSecret, "1735689600", body))
	hdr.Set("Authorization", "Bearer "+cfg.VerificationToken)

	res, err := adapter.ParseWebhook(t.Context(), cfg, hdr, body)
	if err != nil {
		t.Fatalf("ParseWebhook failed: %v", err)
	}
	if len(res.Messages) != 1 {
		t.Fatalf("len(Messages) = %d, want 1", len(res.Messages))
	}
	msg := res.Messages[0]
	if msg.ChannelType != TypeQiyu || msg.ExternalEventID != "qy_msg_9001" || msg.ExternalUserID != "qy_uid_42" ||
		msg.ExternalUserName != "Alice" || msg.ChatID != "qy_sess_1001" || msg.Text != "Where is my parcel?" ||
		msg.Extra["staff_id"] != "staff_7" {
		t.Fatalf("unexpected normalized message: %+v", msg)
	}

	// URL verification challenge.
	challengeBody := []byte(`{"type":"url_verification","challenge":"qy_ok_123"}`)
	chHdr := make(http.Header)
	chHdr.Set(qiyuSignatureHeader, ComputeQiyuSignature(cfg.AppSecret, "", challengeBody))
	chHdr.Set(qiyuTokenHeader, cfg.VerificationToken)
	chRes, err := adapter.ParseWebhook(t.Context(), cfg, chHdr, challengeBody)
	if err != nil {
		t.Fatalf("challenge ParseWebhook failed: %v", err)
	}
	if !strings.Contains(string(chRes.ChallengeResponse), `"qy_ok_123"`) {
		t.Fatalf("unexpected challenge response: %s", string(chRes.ChallengeResponse))
	}
}

func TestQiyuAdapter_SendAndSSE(t *testing.T) {
	t.Parallel()

	var gotSig, gotAuth string
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get(qiyuSignatureHeader)
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	adapter := NewQiyuAdapter(srv.Client())
	cfg := ChannelConfig{
		WebhookURL:  srv.URL,
		AppSecret:   "outbound-secret",
		AccessToken: "outbound-token",
	}

	err := adapter.Send(t.Context(), cfg, OutboundMessage{
		ExternalUserID: "qy_uid_42",
		Text:           "Transferring you to a specialist.",
		ReplyToEventID: "qy_msg_9001",
		Metadata:       map[string]any{"transfer_to_human": true},
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if !strings.HasPrefix(gotSig, "sha256=") || gotAuth != "Bearer outbound-token" {
		t.Fatalf("unexpected headers: sig=%q auth=%q", gotSig, gotAuth)
	}
	if gotPayload["transfer_to_human"] != true || gotPayload["answer"] != "Transferring you to a specialist." {
		t.Fatalf("unexpected outbound payload: %#v", gotPayload)
	}

	// SSE frame encoding check.
	frame, err := FormatQiyuSSEFrame(QiyuSSEEvent{
		Event:          "message",
		ConversationID: "qy_sess_1001",
		Answer:         "Hello",
	})
	if err != nil {
		t.Fatalf("FormatQiyuSSEFrame failed: %v", err)
	}
	if !strings.HasPrefix(string(frame), "data: ") || !strings.HasSuffix(string(frame), "\n\n") {
		t.Fatalf("unexpected SSE frame: %q", string(frame))
	}
}

func TestQiyuRequiresCredentialsAndIdentifiableEvents(t *testing.T) {
	adapter := NewQiyuAdapter(nil)
	if _, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, nil, []byte(`{"user_id":"a","message_id":"b","query":"hi"}`)); !errors.Is(err, ErrInvalidVerificationToken) {
		t.Fatal("unconfigured bridge should reject requests")
	}
	cfg := ChannelConfig{VerificationToken: "test"}
	h := http.Header{}
	h.Set(qiyuTokenHeader, "test")
	for _, body := range []string{`{"query":"hi","message_id":"b"}`, `{"query":"hi","user_id":"a"}`} {
		if _, err := adapter.ParseWebhook(t.Context(), cfg, h, []byte(body)); !errors.Is(err, ErrInvalidPayload) {
			t.Fatalf("accepted ambiguous callback: %s", body)
		}
	}
}
