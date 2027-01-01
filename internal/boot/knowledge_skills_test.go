package boot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
)

func TestBM25KnowledgeBaseAntiHallucinationAndSOPSkills(t *testing.T) {
	ctx := t.Context()

	var mu sync.Mutex
	var capturedPrompts []string

	captureLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var full strings.Builder
		for _, m := range req.Messages {
			fmt.Fprintf(&full, "[%s] %v\n", m.Role, m.Content)
		}
		mu.Lock()
		capturedPrompts = append(capturedPrompts, full.String())
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		c1, _ := json.Marshal(map[string]any{
			"id": "k1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": "已根据官方政策为您解答。"}, "finish_reason": nil}},
		})
		c2, _ := json.Marshal(map[string]any{
			"id": "k1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", c1, c2)
	}))
	t.Cleanup(captureLLM.Close)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = captureLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-key"
	cfg.LLMPrimaryModel = "rag-model"
	cfg.LLMFallbackModel = ""
	cfg.LLMEmbedModel = ""
	cfg.LLMRerankModel = ""

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	adminTok := loginOperator(t, ts.URL, auth.DefaultAdminEmail, auth.DefaultAdminPassword)
	testVisitorExtID := "test-rag-buyer-" + uuid.NewString()[:8]
	aliceTok := issueVisitorToken(t, ts.URL, testVisitorExtID)
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM visitors WHERE external_id = $1`, testVisitorExtID)
	})

	// 1. Verify 4 seeded policies exist and BM25 search finds 运费险.
	searchReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/desk/knowledge/search?q="+url.QueryEscape("运费险怎么赔付"), nil)
	searchReq.Header.Set("Authorization", "Bearer "+adminTok.AccessToken)
	searchRes, err := http.DefaultClient.Do(searchReq)
	if err != nil || searchRes.StatusCode != http.StatusOK {
		t.Fatalf("knowledge search: err=%v status=%v", err, searchRes)
	}
	var searchBody struct {
		Hits []struct {
			Title string  `json:"title"`
			Slug  string  `json:"slug"`
			Score float64 `json:"score"`
		} `json:"hits"`
	}
	_ = json.NewDecoder(searchRes.Body).Decode(&searchBody)
	searchRes.Body.Close()
	if len(searchBody.Hits) == 0 || searchBody.Hits[0].Slug != "shipping-insurance-policy" {
		t.Fatalf("expected shipping-insurance-policy top hit, got %+v", searchBody.Hits)
	}

	// 2. Admin upserts custom doc, then deletes it (CRUD + audit).
	docPayload, _ := json.Marshal(map[string]string{
		"title":   "保价服务规则",
		"slug":    "price-protection-test",
		"content": "签收7天内降价支持一键申请保价退差价。",
	})
	upReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/desk/knowledge", bytes.NewReader(docPayload))
	upReq.Header.Set("Authorization", "Bearer "+adminTok.AccessToken)
	upRes, err := http.DefaultClient.Do(upReq)
	if err != nil || upRes.StatusCode != http.StatusCreated {
		t.Fatalf("upsert doc: err=%v status=%v", err, upRes)
	}
	var createdDoc struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(upRes.Body).Decode(&createdDoc)
	upRes.Body.Close()

	delReq, _ := http.NewRequestWithContext(ctx, http.MethodDelete, ts.URL+"/api/v1/desk/knowledge/"+createdDoc.ID, nil)
	delReq.Header.Set("Authorization", "Bearer "+adminTok.AccessToken)
	delRes, err := http.DefaultClient.Do(delReq)
	if err != nil || delRes.StatusCode != http.StatusOK {
		t.Fatalf("delete doc: err=%v status=%v", err, delRes)
	}
	delRes.Body.Close()

	// 3. Policy query in /chat emits CITATIONS event and injects official policy + 3 SOP skills into LLM prompt.
	conv1 := createVisitorConv(t, ts.URL, aliceTok.Token)
	evtsHit := sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv1, "请问退货运费险怎么赔？")
	foundCitations := false
	for _, ev := range evtsHit {
		if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "CITATIONS" {
			foundCitations = true
		}
	}
	if !foundCitations {
		t.Fatalf("expected CITATIONS event for policy query, got %+v", evtsHit)
	}

	// 4. Out-of-scope query triggers anti-hallucination guardrail in prompt (and no CITATIONS).
	conv2 := createVisitorConv(t, ts.URL, aliceTok.Token)
	evtsMiss := sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv2, "火星殖民地太空快递怎么寄")
	for _, ev := range evtsMiss {
		if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "CITATIONS" {
			t.Fatalf("did not expect CITATIONS for out-of-scope query, got %+v", ev)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedPrompts) < 2 {
		t.Fatalf("expected >= 2 captured prompts, got %d", len(capturedPrompts))
	}
	// Prompt 1 must contain official policy AND discovered embedded SOP skills.
	if !strings.Contains(capturedPrompts[0], "运费险") {
		t.Fatalf("expected grounded shipping insurance policy in prompt 1")
	}
	for _, skillName := range []string{"product-recommendation", "return-refund", "shipping-issue", "invoice"} {
		if !strings.Contains(capturedPrompts[0], skillName) {
			t.Fatalf("expected embedded SOP skill %q to be injected in prompt 1", skillName)
		}
	}
	// Prompt 2 must contain anti-hallucination guardrail.
	if !strings.Contains(capturedPrompts[1], "暂无对应政策") {
		t.Fatalf("expected anti-hallucination guardrail in prompt 2, got:\n%s", capturedPrompts[1])
	}
}
