package boot_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/boot"
)

func TestContextClearBarrierAndVisitorInsightsEndToEnd(t *testing.T) {
	var (
		mu             sync.Mutex
		capturedBodies []string
	)

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			mu.Lock()
			capturedBodies = append(capturedBodies, string(raw))
			mu.Unlock()

			sse := "data: " + mustJSON(map[string]any{
				"id": "chatcmpl-barrier-insights",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": "好的，已为您核实并处理。"},
				}},
			}) + "\n\ndata: [DONE]\n\n"
			h := make(http.Header)
			h.Set("Content-Type", "text/event-stream")
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(sse))}, nil
		}),
	}

	app := bootPhase2App(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginPhase2Admin(t, app.Handler)
	deskHdr := map[string]string{"Authorization": "Bearer " + adminToken}

	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-barrier-insights-e2e",
		"display_name": "上下文边界与洞察测试访客",
	}, nil)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visitor token failed: %d %s", visRec.Code, visRec.Body.String())
	}
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"X-Visitor-Token": visTok.Token}

	// 1. Track pre-chat storefront activity via visitor endpoint
	actRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/activities", map[string]any{
		"event_type": "product_view",
		"title":      "旗舰降噪耳机 Pro-X",
		"page_url":   "/products/pro-x-headphones",
		"metadata":   map[string]any{"sku": "SKU-PROX-99"},
	}, visHdr)
	if actRec.Code != http.StatusCreated {
		t.Fatalf("track activity failed: %d %s", actRec.Code, actRec.Body.String())
	}

	// 2. Create conversation & send Turn 1 with a distinct pre-barrier secret topic
	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, visHdr)
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create conversation failed: %d %s", convRec.Code, convRec.Body.String())
	}
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	sendTurn := func(content string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages",
			strings.NewReader(mustJSON(map[string]any{"content": content})))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Visitor-Token", visTok.Token)
		rec := httptest.NewRecorder()
		app.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("send turn %q failed: %d %s", content, rec.Code, rec.Body.String())
		}
	}

	sendTurn("LEGACY-TOPIC-ALPHA-999 请问这个旧订单怎么处理？")

	mu.Lock()
	if len(capturedBodies) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 LLM request after turn 1, got %d", len(capturedBodies))
	}
	turn1Req := capturedBodies[0]
	mu.Unlock()

	if !strings.Contains(turn1Req, "visitor_recent_activity") || !strings.Contains(turn1Req, "旗舰降噪耳机 Pro-X") {
		t.Fatalf("expected visitor recent activity injected into LLM turn 1 request, got: %s", turn1Req)
	}

	// 3. Operator inserts non-destructive AI context clearance barrier
	clearRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/clear-context", nil, deskHdr)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear context failed: %d %s", clearRec.Code, clearRec.Body.String())
	}

	// 4. Visitor sends Turn 2 (frustrated shipping inquiry, stays in AI mode so LLM is invoked)
	sendTurn("NEW-TOPIC-BETA-777 快递滞留一直没到，请问怎么查询物流？")

	mu.Lock()
	if len(capturedBodies) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 LLM requests after turn 2, got %d", len(capturedBodies))
	}
	turn2Req := capturedBodies[1]
	mu.Unlock()

	if strings.Contains(turn2Req, "LEGACY-TOPIC-ALPHA-999") {
		t.Fatalf("pre-barrier topic leaked into LLM turn 2 request: %s", turn2Req)
	}
	if !strings.Contains(turn2Req, "NEW-TOPIC-BETA-777") {
		t.Fatalf("expected post-barrier message in LLM turn 2 request, got: %s", turn2Req)
	}

	// 5. Verify full history remains archived in Desk conversation view
	detailRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+conv.ID, nil, deskHdr)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("desk get conversation failed: %d %s", detailRec.Code, detailRec.Body.String())
	}
	detailBody := detailRec.Body.String()
	if !strings.Contains(detailBody, "LEGACY-TOPIC-ALPHA-999") {
		t.Fatalf("expected archived pre-barrier message to remain intact in Desk history")
	}
	if !strings.Contains(detailBody, "context_cleared") {
		t.Fatalf("expected context_cleared barrier message in Desk history")
	}

	// 6. Poll Desk insights endpoint briefly (insight upsert runs asynchronously on turn 2)
	var bundle struct {
		Insight *struct {
			EmotionScore         int    `json:"emotion_score"`
			SatisfactionEstimate int    `json:"satisfaction_estimate"`
			Intent               string `json:"intent"`
			Summary              string `json:"summary"`
		} `json:"insight"`
		Activities []struct {
			EventType string `json:"event_type"`
			Title     string `json:"title"`
			PageURL   string `json:"page_url"`
		} `json:"activities"`
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		insRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+conv.ID+"/insights", nil, deskHdr)
		if insRec.Code == http.StatusOK {
			_ = json.Unmarshal(insRec.Body.Bytes(), &bundle)
			if bundle.Insight != nil && bundle.Insight.Intent == "shipping" && bundle.Insight.EmotionScore == 2 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if bundle.Insight == nil || bundle.Insight.EmotionScore != 2 || bundle.Insight.Intent != "shipping" {
		t.Fatalf("expected shipping insight with emotion_score=2, got %+v", bundle.Insight)
	}
	if len(bundle.Activities) == 0 || bundle.Activities[0].Title != "旗舰降噪耳机 Pro-X" {
		t.Fatalf("expected tracked storefront activity in insights bundle, got %+v", bundle.Activities)
	}
}
