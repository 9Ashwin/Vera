package boot_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
)

// newFakeOpenAIServer returns a deterministic OpenAI Chat Completions SSE server.
// If failPrimaryOnce is true, the first call for model "primary-model" returns HTTP 503.
func newFakeOpenAIServer(t *testing.T, failPrimaryOnce bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		if failPrimaryOnce && req.Model == "primary-model" && n == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream overloaded","type":"server_error"}}`))
			return
		}

		reply := fmt.Sprintf("reply-from-%s (history_count=%d)", req.Model, len(req.Messages))
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		chunk1 := map[string]any{
			"id":      "chatcmpl-test-1",
			"object":  "chat.completion.chunk",
			"created": 1700000000,
			"model":   req.Model,
			"choices": []map[string]any{
				{"index": 0, "delta": map[string]any{"role": "assistant", "content": reply}, "finish_reason": nil},
			},
		}
		chunk2 := map[string]any{
			"id":      "chatcmpl-test-1",
			"object":  "chat.completion.chunk",
			"created": 1700000000,
			"model":   req.Model,
			"choices": []map[string]any{
				{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"},
			},
			"usage": map[string]any{
				"prompt_tokens":     15,
				"completion_tokens": 8,
				"total_tokens":      23,
			},
		}
		b1, _ := json.Marshal(chunk1)
		b2, _ := json.Marshal(chunk2)
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", b1, b2)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestConversationADKAssistantSSEAndModelFailover(t *testing.T) {
	ctx := t.Context()
	fakeLLM, _ := newFakeOpenAIServer(t, true)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = fakeLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-key"
	cfg.LLMPrimaryModel = "primary-model"
	cfg.LLMFastModel = "fast-model"
	cfg.LLMFallbackModel = "fallback-model"

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	// Issue visitor token for an isolated test visitor (never pollute the live demo buyer-alice).
	testVisitorExtID := "test-assistant-buyer-" + uuid.NewString()[:8]
	vRes, err := http.Post(ts.URL+"/api/v1/visitor/token", "application/json", strings.NewReader(fmt.Sprintf(`{"external_id":%q}`, testVisitorExtID)))
	if err != nil || vRes.StatusCode != http.StatusOK {
		t.Fatalf("visitor token: err=%v status=%v", err, vRes)
	}
	var tok auth.VisitorTokenResult
	_ = json.NewDecoder(vRes.Body).Decode(&tok)
	vRes.Body.Close()
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM visitors WHERE external_id = $1`, testVisitorExtID)
	})

	// Create conversation.
	cReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/visitor/conversations", nil)
	cReq.Header.Set("X-Visitor-Token", tok.Token)
	cRes, err := http.DefaultClient.Do(cReq)
	if err != nil || cRes.StatusCode != http.StatusCreated {
		t.Fatalf("create conversation: err=%v status=%v", err, cRes)
	}
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(cRes.Body).Decode(&conv)
	cRes.Body.Close()

	// Turn 1: primary returns 503 -> must automatically failover to fallback-model and stream AG-UI events.
	events1 := sendMessageAndReadSSE(t, ts.URL, tok.Token, conv.ID, "你好，帮我查下订单")
	assertEventType(t, events1, "RUN_STARTED")
	assertEventType(t, events1, "TEXT_MESSAGE_CONTENT")
	assertEventType(t, events1, "RUN_FINISHED")

	var text1 strings.Builder
	for _, ev := range events1 {
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			text1.WriteString(tc.Delta)
		}
	}
	if !strings.Contains(text1.String(), "fallback-model") {
		t.Fatalf("expected failover to fallback-model, got: %q", text1.String())
	}

	// Turn 2: primary succeeds and must see persisted PG history from Turn 1 (system + turn1 user + turn1 assistant + turn2 user >= 4).
	events2 := sendMessageAndReadSSE(t, ts.URL, tok.Token, conv.ID, "继续查物流")
	var text2 strings.Builder
	for _, ev := range events2 {
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			text2.WriteString(tc.Delta)
		}
	}
	if !strings.Contains(text2.String(), "primary-model") {
		t.Fatalf("expected turn 2 to use primary-model, got: %q", text2.String())
	}
	if !strings.Contains(text2.String(), "history_count=4") {
		t.Fatalf("expected PG session history to restore previous turn (history_count=4), got: %q", text2.String())
	}

	// Verify persisted messages endpoint returns all 4 messages (2 visitor + 2 assistant).
	mReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/visitor/conversations/"+conv.ID+"/messages", nil)
	mReq.Header.Set("X-Visitor-Token", tok.Token)
	mRes, err := http.DefaultClient.Do(mReq)
	if err != nil || mRes.StatusCode != http.StatusOK {
		t.Fatalf("list messages: err=%v status=%v", err, mRes)
	}
	var mPayload struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(mRes.Body).Decode(&mPayload)
	mRes.Body.Close()
	if len(mPayload.Messages) != 4 {
		t.Fatalf("expected 4 persisted messages, got %d", len(mPayload.Messages))
	}
}

func sendMessageAndReadSSE(t *testing.T, baseURL, visitorToken, convID, content string) []assistant.AGUIEvent {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"content": content})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/visitor/conversations/"+convID+"/messages", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Visitor-Token", visitorToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST message: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST message status = %d, want 200", resp.StatusCode)
	}

	var events []assistant.AGUIEvent
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		if evt, dErr := assistant.DecodeAGUIEvent([]byte(data)); dErr == nil {
			events = append(events, evt)
		}
	}
	return events
}

func assertEventType(t *testing.T, events []assistant.AGUIEvent, want string) {
	t.Helper()
	for _, e := range events {
		if string(e.Type()) == want {
			return
		}
	}
	t.Fatalf("expected SSE event %q in %+v", want, events)
}
