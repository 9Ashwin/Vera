package boot_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/google/uuid"
)

func TestActiveRunCancellationAndACDQueueDrain(t *testing.T) {
	inFlightCh := make(chan struct{}, 2)
	var llmMu sync.Mutex
	blockLLM := true

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			llmMu.Lock()
			shouldBlock := blockLLM
			llmMu.Unlock()
			if shouldBlock {
				select {
				case inFlightCh <- struct{}{}:
				default:
				}
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			sse := "data: " + mustJSON(map[string]any{
				"id": "chatcmpl-fast",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": "ok"},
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

	// Create visitor
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-cancel-acd-test",
		"display_name": "取消与派单测试买家",
	}, nil)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visitor token failed: %d %s", visRec.Code, visRec.Body.String())
	}
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	// --- Part 1: In-flight AI Run Cancellation ---
	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, visHdr)
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create conversation failed: %d %s", convRec.Code, convRec.Body.String())
	}
	var conv1 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv1)

	streamDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		body := strings.NewReader(`{"content":"请详细解释一下退货运费险和七天无理由退货规则"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/visitor/conversations/"+conv1.ID+"/messages", body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+visTok.Token)
		rec := httptest.NewRecorder()
		app.Handler.ServeHTTP(rec, req)
		streamDone <- rec
	}()

	select {
	case <-inFlightCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for LLM stream to start")
	}

	cancelRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv1.ID+"/cancel", map[string]any{
		"reason": "visitor_stopped",
	}, visHdr)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel active run failed: %d %s", cancelRec.Code, cancelRec.Body.String())
	}
	var cancelResp struct {
		Canceled bool   `json:"canceled"`
		RunID    string `json:"run_id"`
		Reason   string `json:"reason"`
	}
	_ = json.Unmarshal(cancelRec.Body.Bytes(), &cancelResp)
	if !cancelResp.Canceled || cancelResp.RunID == "" || cancelResp.Reason != "visitor_stopped" {
		t.Fatalf("expected canceled=true with run_id, got %+v", cancelResp)
	}

	select {
	case streamRec := <-streamDone:
		bodyStr := streamRec.Body.String()
		if !strings.Contains(bodyStr, "RUN_CANCELED") {
			t.Fatalf("expected RUN_CANCELED SSE event on canceled stream, got: %s", bodyStr)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("canceled AI stream did not terminate promptly")
	}

	// --- Part 2: Event-Driven ACD Auto-Assignment & Slot-Freed Queue Drain ---
	// Run inside a freshly created isolated workspace so pre-existing waiting chats in the default workspace never affect FIFO order.
	llmMu.Lock()
	blockLLM = false
	llmMu.Unlock()

	wsSlug := "acd-test-" + uuid.NewString()[:8]
	wsCreateRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/workspaces", map[string]any{
		"name": "ACD Routing Test Store",
		"slug": wsSlug,
	}, authHdr)
	if wsCreateRec.Code != http.StatusCreated && wsCreateRec.Code != http.StatusOK {
		t.Fatalf("create isolated workspace failed: %d %s", wsCreateRec.Code, wsCreateRec.Body.String())
	}
	var createdWS struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	_ = json.Unmarshal(wsCreateRec.Body.Bytes(), &createdWS)
	acdWSID := uuid.MustParse(createdWS.ID)
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), "DELETE FROM workspaces WHERE id = $1", acdWSID)
	})

	switchRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/workspaces/"+createdWS.ID+"/switch", nil, authHdr)
	if switchRec.Code != http.StatusOK {
		t.Fatalf("switch workspace failed: %d %s", switchRec.Code, switchRec.Body.String())
	}
	var switched struct {
		AccessToken string `json:"access_token"`
		Operator    struct {
			SubjectID string `json:"subject_id"`
		} `json:"operator"`
	}
	_ = json.Unmarshal(switchRec.Body.Bytes(), &switched)
	acdAuthHdr := map[string]string{"Authorization": "Bearer " + switched.AccessToken}
	adminID := uuid.MustParse(switched.Operator.SubjectID)

	// Ensure admin profile is online and has capacity = 1 for after_sales + general.
	profRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/profile", map[string]any{
		"name":   "Admin ACD",
		"status": "online",
	}, acdAuthHdr)
	if profRec.Code != http.StatusOK {
		t.Fatalf("set operator online failed: %d %s", profRec.Code, profRec.Body.String())
	}
	t.Cleanup(func() {
		_ = doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/profile/capacity", map[string]any{
			"max_concurrent_chats": 5,
			"skill_groups":         []string{"general"},
		}, acdAuthHdr)
	})

	capRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/profile/capacity", map[string]any{
		"max_concurrent_chats": 1,
		"skill_groups":         []string{"after_sales", "general"},
	}, acdAuthHdr)
	if capRec.Code != http.StatusOK {
		t.Fatalf("update operator capacity failed: %d %s", capRec.Code, capRec.Body.String())
	}

	// Enable workspace ACD auto-assignment in the isolated workspace.
	setRec := doJSON(t, app.Handler, http.MethodPut, "/api/v1/desk/settings", map[string]any{
		"brand_name":            "ACD Test Store",
		"primary_color":         "#18181B",
		"welcome_message":       "Hello",
		"quick_prompts":         []string{},
		"refund_auto_limit_cny": 500,
		"widget_enabled":        true,
		"widget_position":       "bottom-right",
		"working_hours_enabled": false,
		"auto_assign_enabled":   true,
	}, acdAuthHdr)
	if setRec.Code != http.StatusOK {
		t.Fatalf("enable auto_assign_enabled failed: %d %s", setRec.Code, setRec.Body.String())
	}

	// Create visitor in the isolated workspace.
	acdVisRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":    "buyer-acd-iso",
		"display_name":   "派单测试买家",
		"workspace_slug": createdWS.Slug,
	}, nil)
	if acdVisRec.Code != http.StatusOK {
		t.Fatalf("acd visitor token failed: %d %s", acdVisRec.Code, acdVisRec.Body.String())
	}
	var acdVisTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(acdVisRec.Body.Bytes(), &acdVisTok)
	acdVisHdr := map[string]string{"Authorization": "Bearer " + acdVisTok.Token}

	c1Rec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, acdVisHdr)
	var acdConv1 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(c1Rec.Body.Bytes(), &acdConv1)
	acdConv1UUID := uuid.MustParse(acdConv1.ID)

	// Escalate acdConv1 -> should auto-assign immediately into admin's 1 available slot!
	h1 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+acdConv1.ID+"/request-human", map[string]any{
		"reason": "破损理赔人工处理 1",
	}, acdVisHdr)
	if h1.Code != http.StatusOK {
		t.Fatalf("handoff acdConv1 failed: %d %s", h1.Code, h1.Body.String())
	}
	c1Row, err := app.ConversationService.Get(context.Background(), acdWSID, acdConv1UUID)
	if err != nil {
		t.Fatalf("get acdConv1: %v", err)
	}
	if !c1Row.AssignedOperatorID.Valid || uuid.UUID(c1Row.AssignedOperatorID.Bytes) != adminID {
		t.Fatalf("expected acdConv1 auto-assigned to admin %s, got %+v", adminID, c1Row.AssignedOperatorID)
	}

	// Create and escalate acdConv2 -> admin is now at capacity (1/1), so acdConv2 must stay waiting in queue.
	c2Rec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, acdVisHdr)
	var acdConv2 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(c2Rec.Body.Bytes(), &acdConv2)
	acdConv2UUID := uuid.MustParse(acdConv2.ID)
	t.Cleanup(func() {
		_ = doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+acdConv2.ID+"/resolve", map[string]any{"note": "cleanup"}, acdAuthHdr)
	})

	h2 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+acdConv2.ID+"/request-human", map[string]any{
		"reason": "破损理赔人工处理 2",
	}, acdVisHdr)
	if h2.Code != http.StatusOK {
		t.Fatalf("handoff acdConv2 failed: %d %s", h2.Code, h2.Body.String())
	}
	c2Before, err := app.ConversationService.Get(context.Background(), acdWSID, acdConv2UUID)
	if err != nil {
		t.Fatalf("get acdConv2 before resolve: %v", err)
	}
	if c2Before.AssignedOperatorID.Valid {
		t.Fatalf("expected acdConv2 to wait in queue while admin is at capacity, got assigned %v", c2Before.AssignedOperatorID)
	}

	// Resolve acdConv1 -> frees admin's slot -> event-driven hook must automatically assign acdConv2!
	resRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+acdConv1.ID+"/resolve", map[string]any{"note": "done"}, acdAuthHdr)
	if resRec.Code != http.StatusOK {
		t.Fatalf("resolve acdConv1 failed: %d %s", resRec.Code, resRec.Body.String())
	}

	deadline := time.Now().Add(3 * time.Second)
	assigned := false
	for time.Now().Before(deadline) {
		c2After, gErr := app.ConversationService.Get(context.Background(), acdWSID, acdConv2UUID)
		if gErr == nil && c2After.AssignedOperatorID.Valid && uuid.UUID(c2After.AssignedOperatorID.Bytes) == adminID {
			assigned = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !assigned {
		t.Fatalf("expected acdConv2 to be automatically assigned to admin after acdConv1 freed a slot")
	}
}
