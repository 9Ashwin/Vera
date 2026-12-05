package adkruntime_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/adkruntime"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestDisableThinkingPayloadsAndOpenCodeHeaders(t *testing.T) {
	t.Parallel()

	captureRequest := func(t *testing.T, modelName string, disable bool) map[string]any {
		t.Helper()
		var captured map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &captured)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"chatcmpl-test","object":"chat.completion","created":1,"model":"` + modelName + `","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
		}))
		defer srv.Close()

		llm, err := adkruntime.NewProviderModel(t.Context(), adkruntime.ModelConfig{
			Provider:        adkruntime.ProviderOpenAICompletions,
			ModelName:       modelName,
			APIKey:          "sk-test",
			BaseURL:         srv.URL,
			DisableThinking: disable,
		})
		if err != nil {
			t.Fatalf("NewProviderModel(%s): %v", modelName, err)
		}

		req := &model.LLMRequest{
			Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
		}
		for _, gErr := range llm.GenerateContent(t.Context(), req, false) {
			if gErr != nil {
				t.Fatalf("GenerateContent(%s): %v", modelName, gErr)
			}
		}
		return captured
	}

	t.Run("deepseek and glm send thinking disabled", func(t *testing.T) {
		for _, m := range []string{"deepseek-v4.1-flash", "glm-5.3-flash"} {
			body := captureRequest(t, m, true)
			thinking, ok := body["thinking"].(map[string]any)
			if !ok || thinking["type"] != "disabled" {
				t.Fatalf("model %s expected thinking={type:disabled}, got %+v", m, body["thinking"])
			}
		}
	})

	t.Run("qwen sends enable_thinking false", func(t *testing.T) {
		body := captureRequest(t, "qwen3.8-flash", true)
		val, ok := body["enable_thinking"].(bool)
		if !ok || val {
			t.Fatalf("qwen3.8-flash expected enable_thinking=false, got %+v", body["enable_thinking"])
		}
	})

	t.Run("hy4 sends reasoning_effort none", func(t *testing.T) {
		body := captureRequest(t, "hy4-flash", true)
		if body["reasoning_effort"] != "none" {
			t.Fatalf("hy4-flash expected reasoning_effort=none, got %+v", body["reasoning_effort"])
		}
	})

	t.Run("disable false omits thinking flags", func(t *testing.T) {
		body := captureRequest(t, "deepseek-v4.1-flash", false)
		for _, key := range []string{"thinking", "enable_thinking", "reasoning_effort"} {
			if _, exists := body[key]; exists {
				t.Fatalf("expected %s to be omitted when DisableThinking=false, got %+v", key, body[key])
			}
		}
	})

	t.Run("opencode.ai base url injects x-opencode-session and custom user-agent", func(t *testing.T) {
		var gotHeaders http.Header
		hc := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				gotHeaders = req.Header.Clone()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewBufferString(`{"id":"chatcmpl-oc","object":"chat.completion","created":1,"model":"glm-5.3-flash","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)),
				}, nil
			}),
		}

		llm, err := adkruntime.NewProviderModel(t.Context(), adkruntime.ModelConfig{
			Provider:        adkruntime.ProviderOpenAICompletions,
			ModelName:       "glm-5.3-flash",
			APIKey:          "sk-test",
			BaseURL:         "https://opencode.ai/zen/go/v1",
			HTTPClient:      hc,
			DisableThinking: true,
		})
		if err != nil {
			t.Fatalf("NewProviderModel(opencode): %v", err)
		}

		req := &model.LLMRequest{
			Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
		}
		for _, gErr := range llm.GenerateContent(t.Context(), req, false) {
			if gErr != nil {
				t.Fatalf("GenerateContent(opencode): %v", gErr)
			}
		}

		if ua := gotHeaders.Get("User-Agent"); ua != "vera-go/2.0 (openai-go)" {
			t.Fatalf("User-Agent = %q, want %q", ua, "vera-go/2.0 (openai-go)")
		}
		if sess := gotHeaders.Get("x-opencode-session"); !strings.HasPrefix(sess, "vera-") || len(sess) < 8 {
			t.Fatalf("x-opencode-session = %q, want vera-<id>", sess)
		}
	})
}
