package attachments

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestBuildVisionRequest_OpenCodeHeadersAndDisableThinking(t *testing.T) {
	t.Parallel()

	rawPNG := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

	t.Run("qwen model sets enable_thinking false and opencode headers", func(t *testing.T) {
		req, err := buildVisionRequest(t.Context(), VisionConfig{
			BaseURL:         "https://opencode.ai/zen/go/v1",
			APIKey:          "test-key",
			Model:           "qwen3.8-flash",
			DisableThinking: true,
		}, "image/png", rawPNG)
		if err != nil {
			t.Fatalf("buildVisionRequest: %v", err)
		}
		if got := req.Header.Get("User-Agent"); got != "vera-go/2.0 (openai-go)" {
			t.Fatalf("User-Agent = %q, want vera-go/2.0 (openai-go)", got)
		}
		if got := req.Header.Get("x-opencode-session"); !strings.HasPrefix(got, "vera-") {
			t.Fatalf("x-opencode-session = %q, want vera-* prefix", got)
		}

		body, _ := io.ReadAll(req.Body)
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("unmarshal payload: %v", err)
		}
		if v, ok := payload["enable_thinking"].(bool); !ok || v {
			t.Fatalf("expected enable_thinking=false, got %+v", payload["enable_thinking"])
		}
	})

	t.Run("deepseek and glm set thinking disabled", func(t *testing.T) {
		for _, modelName := range []string{"deepseek-v4.1-flash", "glm-5.3-flash"} {
			req, err := buildVisionRequest(t.Context(), VisionConfig{
				BaseURL:         "https://example.com/v1",
				Model:           modelName,
				DisableThinking: true,
			}, "image/png", rawPNG)
			if err != nil {
				t.Fatalf("buildVisionRequest(%s): %v", modelName, err)
			}
			if got := req.Header.Get("x-opencode-session"); got != "" {
				t.Fatalf("non-opencode URL unexpectedly set x-opencode-session=%q", got)
			}
			body, _ := io.ReadAll(req.Body)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			thinking, _ := payload["thinking"].(map[string]any)
			if thinking["type"] != "disabled" {
				t.Fatalf("model %s expected thinking.type=disabled, got %+v", modelName, payload["thinking"])
			}
		}
	})

	t.Run("fallback model sets reasoning_effort none", func(t *testing.T) {
		req, err := buildVisionRequest(t.Context(), VisionConfig{
			BaseURL:         "https://example.com/v1",
			Model:           "gpt-4o-mini",
			DisableThinking: true,
		}, "image/png", rawPNG)
		if err != nil {
			t.Fatalf("buildVisionRequest: %v", err)
		}
		body, _ := io.ReadAll(req.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		if payload["reasoning_effort"] != "none" {
			t.Fatalf("expected reasoning_effort=none, got %+v", payload["reasoning_effort"])
		}
	})
}

func TestCallVisionModel_ParsesOpenAIResponse(t *testing.T) {
	t.Parallel()

	called := 0
	svc := &Service{
		httpClient: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				called++
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewBufferString(`{"choices":[{"message":{"content":"外包装角部轻微挤压，面单编号 SF12345。"}}]}`)),
				}, nil
			}),
		},
	}

	out := svc.analyzeImage(t.Context(), VisionConfig{
		BaseURL:         "https://opencode.ai/zen/go/v1",
		APIKey:          "k",
		Model:           "qwen3.8-flash",
		DisableThinking: true,
	}, "box.png", "image/png", []byte("\x89PNG\r\n\x1a\n"))

	if called != 1 {
		t.Fatalf("expected 1 vision HTTP call, got %d", called)
	}
	if !strings.Contains(out, "SF12345") {
		t.Fatalf("expected parsed vision text, got %q", out)
	}
}
