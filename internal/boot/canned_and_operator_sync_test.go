package boot_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
)

func TestCannedResponsesAndOperatorReplyADKSync(t *testing.T) {
	var mu sync.Mutex
	var capturedBodies []string
	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			capturedBodies = append(capturedBodies, string(b))
			mu.Unlock()
			sse := "data: " + mustJSON(map[string]any{
				"id": "chatcmpl-iso",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": "您好，已结合人工坐席处理进度为您核实。"},
				}},
			}) + "\n\ndata: " + mustJSON(map[string]any{
				"id": "chatcmpl-iso",
				"choices": []map[string]any{{
					"index":         0,
					"delta":         map[string]any{},
					"finish_reason": "stop",
				}},
			}) + "\n\ndata: [DONE]\n\n"
			h := make(http.Header)
			h.Set("Content-Type", "text/event-stream")
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(sse))}, nil
		}),
	}

	app := bootTestApp(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginTestAdmin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}

	// 1. Verify default Canned Responses were seeded and CRUD works.
	listRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/canned-responses", nil, authHdr)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list canned responses failed: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		CannedResponses []struct {
			ID        string `json:"id"`
			ShortCode string `json:"short_code"`
		} `json:"canned_responses"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode canned responses: %v", err)
	}
	if len(listResp.CannedResponses) < 5 {
		t.Fatalf("expected >=5 seeded canned responses, got %d", len(listResp.CannedResponses))
	}

	upsertRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/canned-responses", map[string]any{
		"short_code": "/vip-gift",
		"title":      "VIP 赠品说明",
		"content":    "您好，VIP 订单退货时赠品需一并寄回。",
		"category":   "return",
	}, authHdr)
	if upsertRec.Code != http.StatusOK {
		t.Fatalf("upsert canned response failed: %d %s", upsertRec.Code, upsertRec.Body.String())
	}
	var saved struct {
		ID        string `json:"id"`
		ShortCode string `json:"short_code"`
	}
	_ = json.Unmarshal(upsertRec.Body.Bytes(), &saved)
	if saved.ShortCode != "vip-gift" || saved.ID == "" {
		t.Fatalf("expected normalized short_code=vip-gift, got %+v", saved)
	}
	t.Cleanup(func() {
		_ = doJSON(t, app.Handler, http.MethodDelete, "/api/v1/desk/canned-responses/"+saved.ID, nil, authHdr)
	})

	// 2. Verify legacy governed memory endpoint is removed and public operator replies sync into ADK session.
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-opsync-test",
		"display_name": "坐席同步测试买家",
	}, nil)
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"title": "Operator ADK Sync"}, visHdr)
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	if removed := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+conv.ID+"/memories", nil, authHdr); removed.Code != http.StatusNotFound {
		t.Fatalf("expected legacy /memories endpoint removed (404), got %d", removed.Code)
	}

	// Claim conversation, post a public operator reply, then return to AI and send visitor message.
	_ = doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/claim", nil, authHdr)
	replyRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/reply", map[string]any{
		"content": "OPERATOR_SYNC_EXPEDITED_SF999",
	}, authHdr)
	if replyRec.Code != http.StatusCreated && replyRec.Code != http.StatusOK {
		t.Fatalf("operator reply failed: %d %s", replyRec.Code, replyRec.Body.String())
	}
	_ = doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/return-to-ai", nil, authHdr)

	msgRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages", map[string]any{
		"content": "顺丰单号刚坐席说的是多少？",
	}, visHdr)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("visitor message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedBodies) == 0 {
		t.Fatalf("expected mock LLM to be called")
	}
	lastBody := capturedBodies[len(capturedBodies)-1]
	if !strings.Contains(lastBody, "OPERATOR_SYNC_EXPEDITED_SF999") || !strings.Contains(lastBody, "[人工坐席回复]") {
		t.Fatalf("expected public operator reply synced into ADK session prompt, got: %s", lastBody)
	}
}
