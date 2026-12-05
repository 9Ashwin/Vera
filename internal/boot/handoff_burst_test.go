package boot_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
)

func TestDeterministicHandoffLiveTakeoverInternalNoteAndBurstCoalescing(t *testing.T) {
	ctx := t.Context()

	var llmCalls atomic.Int32
	slowLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			resp, _ := json.Marshal(map[string]any{
				"id": "c-bg", "object": "chat.completion", "created": 1700000000, "model": req.Model,
				"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": `{"ops":[]}`}, "finish_reason": "stop"}},
			})
			_, _ = w.Write(resp)
			return
		}
		n := llmCalls.Add(1)
		// Hold turn 1 briefly so concurrent burst messages hit the Redis lock.
		if n == 1 {
			time.Sleep(180 * time.Millisecond)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		chunk1, _ := json.Marshal(map[string]any{
			"id": "c1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": fmt.Sprintf("ai-turn-%d", n)}, "finish_reason": nil}},
		})
		chunk2, _ := json.Marshal(map[string]any{
			"id": "c1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", chunk1, chunk2)
	}))
	t.Cleanup(slowLLM.Close)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = slowLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-key"
	cfg.LLMPrimaryModel = "burst-model"
	cfg.LLMFallbackModel = ""

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	aliceTok := issueVisitorToken(t, ts.URL, "buyer-alice")
	opTok := loginOperator(t, ts.URL, auth.DefaultOperatorEmail, auth.DefaultAdminPassword)

	// --- Scenario 1: Explicit human request bypasses LLM on first ask ---
	conv1 := createVisitorConv(t, ts.URL, aliceTok.Token)
	events := sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv1, "我要转人工客服")
	if llmCalls.Load() != 0 {
		t.Fatalf("explicit human request must bypass LLM, got %d calls", llmCalls.Load())
	}
	foundHandoff := false
	for _, e := range events {
		if e.Type == "CUSTOM" && e.Name == "HANDOFF_CREATED" {
			foundHandoff = true
		}
	}
	if !foundHandoff {
		t.Fatalf("expected HANDOFF_CREATED event, got %+v", events)
	}

	// Open Visitor live SSE stream to receive Operator public replies (and verify internal notes are NOT sent).
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/visitor/conversations/"+conv1+"/events?token="+aliceTok.Token, nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil || sseResp.StatusCode != http.StatusOK {
		t.Fatalf("open visitor SSE: err=%v status=%v", err, sseResp)
	}
	t.Cleanup(func() { sseResp.Body.Close() })

	liveEvents := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				liveEvents <- data
			}
		}
	}()
	// Wait for CONNECTED frame.
	select {
	case <-liveEvents:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for visitor SSE CONNECTED")
	}

	// Operator claims conversation.
	postDeskJSON(t, ts.URL+"/api/v1/desk/conversations/"+conv1+"/claim", opTok.AccessToken, nil, http.StatusOK)

	// Operator sends PRIVATE internal note -> must NOT appear in Visitor messages or Visitor SSE!
	postDeskJSON(t, ts.URL+"/api/v1/desk/conversations/"+conv1+"/reply", opTok.AccessToken, map[string]string{
		"content":    "内部备注：VIP客户优先处理",
		"visibility": "internal",
	}, http.StatusCreated)

	// Operator sends PUBLIC reply -> must appear on Visitor SSE immediately!
	postDeskJSON(t, ts.URL+"/api/v1/desk/conversations/"+conv1+"/reply", opTok.AccessToken, map[string]string{
		"content":    "您好，人工坐席已接入，请问怎么帮您？",
		"visibility": "public",
	}, http.StatusCreated)

	gotPublic := false
	deadline := time.After(2 * time.Second)
	for !gotPublic {
		select {
		case raw := <-liveEvents:
			if strings.Contains(raw, "内部备注") {
				t.Fatalf("private internal note leaked to visitor SSE: %s", raw)
			}
			if strings.Contains(raw, "人工坐席已接入") {
				gotPublic = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for operator public reply on visitor SSE")
		}
	}

	// Visitor sends message while in human_handling -> routed to operator, LLM still 0 calls.
	routedEvents := sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv1, "我补充一下单号")
	if llmCalls.Load() != 0 {
		t.Fatalf("human_handling message must not invoke LLM, got %d", llmCalls.Load())
	}
	foundRouted := false
	for _, e := range routedEvents {
		if e.Type == "CUSTOM" && e.Name == "ROUTED_TO_OPERATOR" {
			foundRouted = true
		}
	}
	if !foundRouted {
		t.Fatalf("expected ROUTED_TO_OPERATOR event, got %+v", routedEvents)
	}

	// Verify Visitor message list filters out internal note.
	mReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/visitor/conversations/"+conv1+"/messages", nil)
	mReq.Header.Set("X-Visitor-Token", aliceTok.Token)
	mRes, _ := http.DefaultClient.Do(mReq)
	var mBody struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(mRes.Body).Decode(&mBody)
	mRes.Body.Close()
	for _, m := range mBody.Messages {
		if strings.Contains(m.Content, "内部备注") {
			t.Fatalf("internal note leaked into visitor message list")
		}
	}

	// Operator returns conversation to AI, then resolves, and Visitor submits CSAT.
	postDeskJSON(t, ts.URL+"/api/v1/desk/conversations/"+conv1+"/return-to-ai", opTok.AccessToken, nil, http.StatusOK)
	postDeskJSON(t, ts.URL+"/api/v1/desk/conversations/"+conv1+"/resolve", opTok.AccessToken, map[string]string{"note": "done"}, http.StatusOK)

	csatReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/visitor/conversations/"+conv1+"/csat", strings.NewReader(`{"score":5,"comment":"很满意"}`))
	csatReq.Header.Set("X-Visitor-Token", aliceTok.Token)
	csatRes, err := http.DefaultClient.Do(csatReq)
	if err != nil || csatRes.StatusCode != http.StatusOK {
		t.Fatalf("submit CSAT failed: err=%v status=%v", err, csatRes)
	}
	csatRes.Body.Close()

	// --- Scenario 2: Rapid burst preemption/coalescing (3 rapid visitor messages -> <= 2 LLM turns, never 3 concurrent runs) ---
	conv2 := createVisitorConv(t, ts.URL, aliceTok.Token)
	var (
		wg          sync.WaitGroup
		resMu       sync.Mutex
		superseded  int
		completed   int
		queuedCount int
	)
	recordBurstResult := func(evts []assistant.AGUIEvent) {
		var isCanceled, isQueued, hasText bool
		for _, e := range evts {
			if e.Type == "CUSTOM" && e.Name == "RUN_CANCELED" {
				isCanceled = true
			}
			if e.Type == "CUSTOM" && e.Name == "MESSAGE_QUEUED" {
				isQueued = true
			}
			if e.Type == "TEXT_MESSAGE_CONTENT" && strings.TrimSpace(e.Delta) != "" {
				hasText = true
			}
		}
		resMu.Lock()
		defer resMu.Unlock()
		switch {
		case isQueued:
			queuedCount++
		case isCanceled:
			superseded++
		case hasText:
			completed++
		}
	}

	wg.Go(func() {
		recordBurstResult(sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv2, "第一条：在吗"))
	})
	time.Sleep(40 * time.Millisecond) // Let turn 1 enter active processing before burst follow-ups arrive.
	wg.Go(func() {
		recordBurstResult(sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv2, "第二条：订单 ORD-10086"))
	})
	wg.Go(func() {
		recordBurstResult(sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv2, "第三条：什么时候到"))
	})
	wg.Wait()

	if superseded+queuedCount == 0 {
		t.Fatalf("expected at least 1 burst message to be preempted or queued, got completed=%d superseded=%d queued=%d", completed, superseded, queuedCount)
	}
	if completed == 0 {
		t.Fatalf("expected at least 1 coherent assistant reply for burst messages, got completed=%d superseded=%d queued=%d", completed, superseded, queuedCount)
	}
	if got := llmCalls.Load(); got < 1 || got > 2 {
		t.Fatalf("expected 3 rapid burst messages to coalesce/preempt into 1..2 LLM calls (never 3 concurrent), got %d", got)
	}
}

func postDeskJSON(t *testing.T, url, accessToken string, payload any, wantStatus int) {
	t.Helper()
	var body []byte
	if payload != nil {
		body, _ = json.Marshal(payload)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != wantStatus {
		t.Fatalf("POST %s: want %d, got err=%v status=%v", url, wantStatus, err, res)
	}
	res.Body.Close()
}
