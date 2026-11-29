package boot_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
)

func TestStructuredCardsAndURLKnowledgeImport(t *testing.T) {
	var turnCount atomic.Int32
	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			step := turnCount.Add(1)
			var sse string
			if step == 1 {
				// Step 1: call both query_shipping and present_after_sales_options on ORD-20001
				sse = "data: " + mustJSON(map[string]any{
					"id": "chatcmpl-cards-1",
					"choices": []map[string]any{{
						"index": 0,
						"delta": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{
								{
									"index": 0,
									"id":    "call_ship_1",
									"type":  "function",
									"function": map[string]any{
										"name":      "query_shipping",
										"arguments": `{"order_id":"ORD-20001"}`,
									},
								},
								{
									"index": 1,
									"id":    "call_opts_1",
									"type":  "function",
									"function": map[string]any{
										"name":      "present_after_sales_options",
										"arguments": `{"order_id":"ORD-20001"}`,
									},
								},
							},
						},
					}},
				}) + "\n\ndata: " + mustJSON(map[string]any{
					"id": "chatcmpl-cards-1",
					"choices": []map[string]any{{
						"index":         0,
						"delta":         map[string]any{},
						"finish_reason": "tool_calls",
					}},
				}) + "\n\ndata: [DONE]\n\n"
			} else {
				sse = "data: " + mustJSON(map[string]any{
					"id": "chatcmpl-cards-2",
					"choices": []map[string]any{{
						"index": 0,
						"delta": map[string]any{
							"role":    "assistant",
							"content": "已为您查到订单 ORD-20001 的物流轨迹和可选售后方案，您可以直接点击下方卡片按钮办理。",
						},
					}},
				}) + "\n\ndata: " + mustJSON(map[string]any{
					"id": "chatcmpl-cards-2",
					"choices": []map[string]any{{
						"index":         0,
						"delta":         map[string]any{},
						"finish_reason": "stop",
					}},
				}) + "\n\ndata: [DONE]\n\n"
			}
			h := make(http.Header)
			h.Set("Content-Type", "text/event-stream")
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(sse))}, nil
		}),
	}

	app := bootPhase2App(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginPhase2Admin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}

	// --- 1. Structured UI Cards (logistics_timeline + after_sales_options) ---
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-bob",
		"display_name": "卡片测试买家",
	}, nil)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visitor token failed: %d %s", visRec.Code, visRec.Body.String())
	}
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, visHdr)
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	msgRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages", map[string]any{
		"content": "帮我查一下订单 ORD-20001 的物流进度和售后方案",
	}, visHdr)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("send visitor message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}
	streamOut := msgRec.Body.String()
	if !strings.Contains(streamOut, "logistics_timeline") || !strings.Contains(streamOut, "after_sales_options") {
		t.Fatalf("expected both logistics_timeline and after_sales_options RICH_CARD events, got: %s", streamOut)
	}

	msgsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/conversations/"+conv.ID+"/messages", nil, visHdr)
	if !strings.Contains(msgsRec.Body.String(), `"type":"logistics_timeline"`) || !strings.Contains(msgsRec.Body.String(), `"type":"after_sales_options"`) {
		t.Fatalf("expected persisted logistics_timeline and after_sales_options cards in conversation messages, got: %s", msgsRec.Body.String())
	}

	// --- 2. Website URL Ingestion + SSRF Guard ---
	ssrfRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/knowledge/import-url", map[string]any{
		"url": "http://169.254.169.254/latest/meta-data/",
	}, authHdr)
	if ssrfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 SSRF block for cloud metadata URL, got %d %s", ssrfRec.Code, ssrfRec.Body.String())
	}

	// Serve a mock public help page and inject its HTTP client via the test seam.
	helpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>延保服务说明</title></head><body>
			<nav>顶部导航</nav>
			<h1>数码产品官方延保政策</h1>
			<p>购买旗舰智能手表可享 2 年只换不修延保服务，人为进液除外。</p>
			<script>console.log("ignore")</script>
		</body></html>`))
	}))
	defer helpSrv.Close()

	app.KnowledgeService.SetURLHTTPClient(helpSrv.Client())
	t.Cleanup(func() { app.KnowledgeService.SetURLHTTPClient(nil) })

	importRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/knowledge/import-url", map[string]any{
		"url":      helpSrv.URL + "/warranty",
		"category": "质保政策",
	}, authHdr)
	if importRec.Code != http.StatusCreated {
		t.Fatalf("import url failed: %d %s", importRec.Code, importRec.Body.String())
	}
	var imported struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		FileType string `json:"file_type"`
		Content  string `json:"content"`
	}
	_ = json.Unmarshal(importRec.Body.Bytes(), &imported)
	if imported.Title != "延保服务说明" || imported.FileType != "web_url" {
		t.Fatalf("unexpected imported doc metadata: %+v", imported)
	}
	if !strings.Contains(imported.Content, "2 年只换不修延保服务") || strings.Contains(imported.Content, "console.log") {
		t.Fatalf("unexpected imported markdown content: %s", imported.Content)
	}
	t.Cleanup(func() {
		if imported.ID != "" {
			_ = doJSON(t, app.Handler, http.MethodDelete, "/api/v1/desk/knowledge/"+imported.ID, nil, authHdr)
		}
	})
}
