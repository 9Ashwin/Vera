package settings

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestApplyModelProbeHeaders(t *testing.T) {
	t.Run("opencode.ai sets user-agent and session header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "https://opencode.ai/zen/go/v1/chat/completions", nil)
		applyModelProbeHeaders(req, " https://opencode.ai/zen/go/v1 ")

		if got := req.Header.Get("User-Agent"); got != "vera-go/2.0 (openai-go)" {
			t.Fatalf("User-Agent = %q, want %q", got, "vera-go/2.0 (openai-go)")
		}
		if got := req.Header.Get("x-opencode-session"); !strings.HasPrefix(got, "vera-") || len(got) < 8 {
			t.Fatalf("x-opencode-session = %q, want vera-* prefix", got)
		}
	})

	t.Run("non-opencode url omits x-opencode-session", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "https://api.openai.com/v1/chat/completions", nil)
		applyModelProbeHeaders(req, "https://api.openai.com/v1")

		if got := req.Header.Get("x-opencode-session"); got != "" {
			t.Fatalf("non-opencode x-opencode-session = %q, want empty", got)
		}
		if got := req.Header.Get("User-Agent"); got != "" {
			t.Fatalf("non-opencode User-Agent = %q, want empty", got)
		}
	})
}
