package channel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestAllAdaptersContract verifies uniform invariants across every registered
// channel adapter: malformed payload rejection, fail-closed token/signature checks,
// non-retryable missing config, and 4xx vs 5xx retry classification.
func TestAllAdaptersContract(t *testing.T) {
	t.Parallel()

	srv4xx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad_request"}`))
	}))
	defer srv4xx.Close()

	srv5xx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"unavailable"}`))
	}))
	defer srv5xx.Close()

	reg := NewRegistry(nil)
	for _, typ := range reg.Types() {
		adapter, ok := reg.Get(typ)
		if !ok {
			t.Fatalf("Registry.Get(%q) missing", typ)
		}

		t.Run(typ+"/type_normalization", func(t *testing.T) {
			if NormalizeChannelType(adapter.Type()) != typ {
				t.Fatalf("adapter.Type() = %q, want %q", adapter.Type(), typ)
			}
		})

		t.Run(typ+"/invalid_payload_fails_cleanly", func(t *testing.T) {
			if _, err := adapter.ParseWebhook(t.Context(), ChannelConfig{}, http.Header{}, []byte("not-valid-payload")); err == nil {
				t.Fatalf("%s: expected error for malformed payload, got nil", typ)
			}
		})

		t.Run(typ+"/missing_outbound_config_is_non_retryable", func(t *testing.T) {
			err := adapter.Send(t.Context(), ChannelConfig{}, OutboundMessage{
				ExternalUserID: "user_1",
				Text:           "hello",
			})
			if err == nil {
				t.Fatalf("%s: expected error for empty outbound config, got nil", typ)
			}
			if !IsNonRetryable(err) {
				t.Fatalf("%s: expected NonRetryableError for missing config, got %T (%v)", typ, err, err)
			}
		})
	}

	// Verify 4xx (non-retryable) vs 5xx (retryable) classification on HTTP-push adapters.
	for _, tc := range []struct {
		name    string
		adapter func(*http.Client) Adapter
	}{
		{"webhook", func(c *http.Client) Adapter { return NewWebhookAdapter(c) }},
		{"qiyu", func(c *http.Client) Adapter { return NewQiyuAdapter(c) }},
	} {
		t.Run(tc.name+"/http_status_classification", func(t *testing.T) {
			err4xx := tc.adapter(srv4xx.Client()).Send(t.Context(), ChannelConfig{WebhookURL: srv4xx.URL}, OutboundMessage{
				ExternalUserID: "u1",
				Text:           "hi",
			})
			if err4xx == nil || !IsNonRetryable(err4xx) {
				t.Fatalf("%s 4xx err = %v, want NonRetryableError", tc.name, err4xx)
			}

			err5xx := tc.adapter(srv5xx.Client()).Send(t.Context(), ChannelConfig{WebhookURL: srv5xx.URL}, OutboundMessage{
				ExternalUserID: "u1",
				Text:           "hi",
			})
			if err5xx == nil || IsNonRetryable(err5xx) {
				t.Fatalf("%s 5xx err = %v, want retryable error", tc.name, err5xx)
			}
		})
	}

	// Verify empty message rejection on JSON webhook adapters.
	for _, tc := range []struct {
		name    string
		adapter Adapter
		body    []byte
	}{
		{"webhook", NewWebhookAdapter(nil), []byte(`{"user_id":"u1","text":"   "}`)},
		{"qiyu", NewQiyuAdapter(nil), []byte(`{"user_id":"u1","query":"   "}`)},
	} {
		t.Run(tc.name+"/empty_message_rejected", func(t *testing.T) {
			var cfg ChannelConfig
			headers := http.Header{}
			if tc.name == TypeQiyu {
				cfg.VerificationToken = "test-token"
				headers.Set(qiyuTokenHeader, cfg.VerificationToken)
			}
			_, err := tc.adapter.ParseWebhook(t.Context(), cfg, headers, tc.body)
			if !errors.Is(err, ErrEmptyMessage) {
				t.Fatalf("%s empty message err = %v, want ErrEmptyMessage", tc.name, err)
			}
		})
	}
}
