package adkruntime_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/adkruntime"
)

func newMockOpenAIServer(t *testing.T, handler func(modelName string, callNum int32) (int, string)) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		status, reply := handler(req.Model, n)
		if status != http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"error":{"message":%q,"type":"server_error"}}`, reply)
			return
		}

		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			c1, _ := json.Marshal(map[string]any{
				"id":      "chatcmpl-stream-1",
				"object":  "chat.completion.chunk",
				"created": 1700000000,
				"model":   req.Model,
				"choices": []map[string]any{
					{"index": 0, "delta": map[string]any{"role": "assistant", "content": reply}, "finish_reason": nil},
				},
			})
			c2, _ := json.Marshal(map[string]any{
				"id":      "chatcmpl-stream-1",
				"object":  "chat.completion.chunk",
				"created": 1700000000,
				"model":   req.Model,
				"choices": []map[string]any{
					{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"},
				},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", c1, c2)
			if flusher != nil {
				flusher.Flush()
			}
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl-1",
			"object":  "chat.completion",
			"created": 1700000000,
			"model":   req.Model,
			"choices": []map[string]any{
				{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": reply},
					"finish_reason": "stop",
				},
			},
			"usage": map[string]any{
				"prompt_tokens":     10,
				"completion_tokens": 5,
				"total_tokens":      15,
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func collectLLMText(t *testing.T, llm model.LLM, prompt string, stream bool) (string, error) {
	t.Helper()
	req := &model.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText(prompt, genai.RoleUser)},
	}
	var sb strings.Builder
	for resp, err := range llm.GenerateContent(t.Context(), req, stream) {
		if err != nil {
			return "", err
		}
		if resp != nil && resp.Content != nil {
			for _, p := range resp.Content.Parts {
				if p != nil && p.Text != "" {
					if !stream || resp.Partial {
						sb.WriteString(p.Text)
					} else if sb.Len() == 0 {
						sb.WriteString(p.Text)
					}
				}
			}
		}
	}
	return sb.String(), nil
}

func TestResilientRouter_Immediate503FailoverCircuitBreakerAndRecovery(t *testing.T) {
	ctx := t.Context()
	var failPrimary atomic.Bool
	failPrimary.Store(true)
	var primaryHits atomic.Int32

	srv, _ := newMockOpenAIServer(t, func(modelName string, _ int32) (int, string) {
		if modelName == "primary-model" {
			primaryHits.Add(1)
			if failPrimary.Load() {
				return http.StatusServiceUnavailable, "upstream overloaded"
			}
		}
		return http.StatusOK, "reply-from-" + modelName
	})

	primary, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:   adkruntime.ProviderOpenAICompletions,
		ModelName:  "primary-model",
		APIKey:     "test-key",
		BaseURL:    srv.URL + "/v1",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewProviderModel primary: %v", err)
	}
	fast, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:   adkruntime.ProviderOpenAICompletions,
		ModelName:  "fast-model",
		APIKey:     "test-key",
		BaseURL:    srv.URL + "/v1",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewProviderModel fast: %v", err)
	}
	fallback, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:   adkruntime.ProviderOpenAICompletions,
		ModelName:  "fallback-model",
		APIKey:     "test-key",
		BaseURL:    srv.URL + "/v1",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewProviderModel fallback: %v", err)
	}

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary:          primary,
		Fast:             fast,
		Fallback:         fallback,
		FailureThreshold: 2,
		Cooldown:         30 * time.Second,
		Now:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewResilientRouter: %v", err)
	}

	// Fast tier routes cleanly to fast-model.
	fastText, err := collectLLMText(t, router.FastModel(), "classify", false)
	if err != nil || fastText != "reply-from-fast-model" {
		t.Fatalf("FastModel reply = %q, err = %v", fastText, err)
	}

	// Failure #1: Primary returns 503 -> MUST immediately failover to fallback-model (only 1 hit on primary, zero SDK retries).
	text1, err := collectLLMText(t, router, "hello 1", true)
	if err != nil {
		t.Fatalf("call 1 error = %v", err)
	}
	if text1 != "reply-from-fallback-model" {
		t.Fatalf("call 1 reply = %q, want reply-from-fallback-model", text1)
	}
	if got := primaryHits.Load(); got != 1 {
		t.Fatalf("primaryHits after call 1 = %d, want 1 (WithMaxRetries(0))", got)
	}
	if st := router.SnapshotStatus(); st.Primary.State != adkruntime.CircuitClosed || st.Primary.ConsecutiveFailures != 1 {
		t.Fatalf("unexpected status after 1st failure: %+v", st.Primary)
	}

	// Failure #2: Primary returns 503 -> immediate failover AND breaker opens!
	text2, err := collectLLMText(t, router, "hello 2", false)
	if err != nil || text2 != "reply-from-fallback-model" {
		t.Fatalf("call 2 reply = %q, err = %v", text2, err)
	}
	if st := router.SnapshotStatus(); st.Primary.State != adkruntime.CircuitOpen || st.ActiveModel != "fallback-model" {
		t.Fatalf("expected primary circuit open and active fallback-model, got %+v", st)
	}

	// Call #3 while breaker is OPEN: must skip primary completely (primaryHits stays 2).
	text3, err := collectLLMText(t, router, "hello 3", false)
	if err != nil || text3 != "reply-from-fallback-model" {
		t.Fatalf("call 3 reply = %q, err = %v", text3, err)
	}
	if got := primaryHits.Load(); got != 2 {
		t.Fatalf("primaryHits during open breaker = %d, want 2", got)
	}

	// Advance clock past cooldown -> half-open probe succeeds -> breaker closes!
	now = now.Add(31 * time.Second)
	if st := router.SnapshotStatus(); st.Primary.State != adkruntime.CircuitHalfOpen {
		t.Fatalf("expected half_open after cooldown, got %+v", st.Primary)
	}
	failPrimary.Store(false)
	text4, err := collectLLMText(t, router, "hello 4", true)
	if err != nil || text4 != "reply-from-primary-model" {
		t.Fatalf("call 4 recovery reply = %q, err = %v", text4, err)
	}
	if st := router.SnapshotStatus(); st.Primary.State != adkruntime.CircuitClosed || st.ActiveModel != "primary-model" {
		t.Fatalf("expected closed primary after recovery, got %+v", st)
	}
}

func TestNewProviderModel_Constructors(t *testing.T) {
	ctx := t.Context()

	antModel, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:  adkruntime.ProviderAnthropic,
		ModelName: "claude-sonnet-4-20250514",
		APIKey:    "sk-ant-test",
		BaseURL:   "https://api.anthropic.com",
	})
	if err != nil || antModel.Name() == "" {
		t.Fatalf("Anthropic NewProviderModel: model=%v err=%v", antModel, err)
	}

	gemModel, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:  adkruntime.ProviderGemini,
		ModelName: "gemini-2.5-flash",
		APIKey:    "test-gemini-key",
	})
	if err != nil || gemModel.Name() != "gemini-2.5-flash" {
		t.Fatalf("Gemini NewProviderModel: model=%v err=%v", gemModel, err)
	}

	respModel, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:  adkruntime.ProviderOpenAIResponses,
		ModelName: "gpt-4o-mini",
		APIKey:    "sk-openai-test",
	})
	if err != nil || respModel.Name() != "gpt-4o-mini" {
		t.Fatalf("OpenAI Responses NewProviderModel: model=%v err=%v", respModel, err)
	}
}

func TestResilientRouter_EmptyResponseAndRouteOutcome(t *testing.T) {
	ctx := t.Context()
	srv, _ := newMockOpenAIServer(t, func(modelName string, _ int32) (int, string) {
		if modelName == "primary-empty" {
			return http.StatusOK, ""
		}
		return http.StatusOK, "fallback-ok-" + modelName
	})

	primary, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:   adkruntime.ProviderOpenAICompletions,
		ModelName:  "primary-empty",
		APIKey:     "test-key",
		BaseURL:    srv.URL + "/v1",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewProviderModel primary: %v", err)
	}
	fallback, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
		Provider:   adkruntime.ProviderOpenAICompletions,
		ModelName:  "fallback-model",
		APIKey:     "test-key",
		BaseURL:    srv.URL + "/v1",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewProviderModel fallback: %v", err)
	}

	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
		Primary:        primary,
		Fallback:       fallback,
		RetryBaseDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewResilientRouter: %v", err)
	}

	var outcome adkruntime.RouteOutcome
	reqCtx := adkruntime.WithRouteOutcome(t.Context(), &outcome)
	req := &model.LLMRequest{
		Contents: []*genai.Content{genai.NewContentFromText("hello", genai.RoleUser)},
	}
	var text strings.Builder
	for resp, gErr := range router.GenerateContent(reqCtx, req, false) {
		if gErr != nil {
			t.Fatalf("expected failover on empty primary response, got err=%v", gErr)
		}
		if resp != nil && resp.Content != nil {
			for _, p := range resp.Content.Parts {
				if p != nil {
					text.WriteString(p.Text)
				}
			}
		}
	}
	if text.String() != "fallback-ok-fallback-model" {
		t.Fatalf("reply = %q, want fallback-ok-fallback-model", text.String())
	}
	if slot, name := outcome.Snapshot(); slot != "fallback" || name != "fallback-model" {
		t.Fatalf("RouteOutcome = (%q, %q), want (fallback, fallback-model)", slot, name)
	}
	st := router.SnapshotStatus()
	if st.Primary.ConsecutiveFailures != 1 || st.Fallback == nil || st.Fallback.LastSuccessAt.IsZero() {
		t.Fatalf("expected primary failure=1 and fallback success timestamp, got %+v", st)
	}
}
