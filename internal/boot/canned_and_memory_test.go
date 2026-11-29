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

func TestCannedResponsesGovernedMemoryAndInternalNoteIsolation(t *testing.T) {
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
					"delta": map[string]any{"role": "assistant", "content": "您好，已收到您的消息并为您核实处理。"},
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

	app := bootPhase2App(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginPhase2Admin(t, app.Handler)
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

	// 2. Verify Governed Memory keyed conflict resolution + Internal Note isolation from LLM prompt.
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-iso-test",
		"display_name": "隔离测试买家",
	}, nil)
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"title": "Isolation Test"}, visHdr)
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	// Add governed keyed memory twice with same key "email" -> must overwrite in-place to 1 entry.
	m1 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/memories", map[string]any{
		"category": "invoice", "content": "邮箱：first@test.com", "memory_key": "email", "tier": "stable",
	}, authHdr)
	if m1.Code != http.StatusCreated {
		t.Fatalf("add memory 1 failed: %d %s", m1.Code, m1.Body.String())
	}
	m2 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/memories", map[string]any{
		"category": "invoice", "content": "邮箱：second@test.com", "memory_key": "email", "tier": "stable",
	}, authHdr)
	if m2.Code != http.StatusCreated {
		t.Fatalf("add memory 2 failed: %d %s", m2.Code, m2.Body.String())
	}
	memListRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+conv.ID+"/memories", nil, authHdr)
	if !strings.Contains(memListRec.Body.String(), "second@test.com") || strings.Contains(memListRec.Body.String(), "first@test.com") {
		t.Fatalf("expected keyed overwrite in PG visitor_memories, got: %s", memListRec.Body.String())
	}

	// Claim conversation, leave a private internal note, then return to AI and send visitor message.
	_ = doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/claim", nil, authHdr)
	noteRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/reply", map[string]any{
		"content":    "SECRET_STAFF_NOTE_DO_NOT_LEAK_TO_MODEL",
		"visibility": "internal",
	}, authHdr)
	if noteRec.Code != http.StatusCreated && noteRec.Code != http.StatusOK {
		t.Fatalf("internal note reply failed: %d %s", noteRec.Code, noteRec.Body.String())
	}
	_ = doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/return-to-ai", nil, authHdr)

	msgRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages", map[string]any{
		"content": "请问七天无理由退货政策是什么？",
	}, visHdr)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("visitor message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedBodies) == 0 {
		t.Fatalf("expected mock LLM to be called")
	}
	for _, body := range capturedBodies {
		if strings.Contains(body, "SECRET_STAFF_NOTE_DO_NOT_LEAK_TO_MODEL") {
			t.Fatalf("private operator internal note leaked into LLM request payload!")
		}
		if !strings.Contains(body, "second@test.com") {
			t.Fatalf("expected governed visitor memory injected into LLM prompt")
		}
	}
}
