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

func TestPreemptCancelOnFollowUpAndFeishuBurstDebounce(t *testing.T) {
	inFlightCh := make(chan struct{}, 2)
	var (
		mu             sync.Mutex
		blockFirstCall = true
		capturedBodies []string
	)

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			mu.Lock()
			capturedBodies = append(capturedBodies, string(raw))
			shouldBlock := blockFirstCall && len(capturedBodies) == 1
			mu.Unlock()

			if shouldBlock {
				select {
				case inFlightCh <- struct{}{}:
				default:
				}
				<-req.Context().Done()
				return nil, req.Context().Err()
			}

			sse := "data: " + mustJSON(map[string]any{
				"id": "chatcmpl-preempt",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": "已收到您的补充说明并一并为您核实。"},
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

	// --- Part 1: Web/H5 Preempt-Cancel & Re-run on Follow-Up Message ---
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-preempt-e2e",
		"display_name": "连发抢占测试访客",
	}, nil)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visitor token failed: %d %s", visRec.Code, visRec.Body.String())
	}
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"X-Visitor-Token": visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{}, visHdr)
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create conversation failed: %d %s", convRec.Code, convRec.Body.String())
	}
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	turn1Done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages",
			strings.NewReader(mustJSON(map[string]any{"content": "FIRST-MSG-10086 请问退货运费险怎么算？"})))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Visitor-Token", visTok.Token)
		rec := httptest.NewRecorder()
		app.Handler.ServeHTTP(rec, req)
		turn1Done <- rec
	}()

	select {
	case <-inFlightCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for turn 1 LLM request to start")
	}

	// Follow-up message arrives while turn 1 is still streaming -> must preempt turn 1 and answer both.
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages",
		strings.NewReader(mustJSON(map[string]any{"content": "SECOND-MSG-10087 补充一下我是七天无理由换黑色"})))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Visitor-Token", visTok.Token)
	rec2 := httptest.NewRecorder()
	app.Handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("turn 2 failed: %d %s", rec2.Code, rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), "已收到您的补充说明并一并为您核实") {
		t.Fatalf("expected turn 2 unified assistant reply, got: %s", rec2.Body.String())
	}

	select {
	case rec1 := <-turn1Done:
		body1 := rec1.Body.String()
		if !strings.Contains(body1, "RUN_CANCELED") || !strings.Contains(body1, "superseded_by_new_message") {
			t.Fatalf("expected turn 1 to terminate with superseded RUN_CANCELED, got: %s", body1)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("preempted turn 1 did not terminate promptly")
	}

	mu.Lock()
	if len(capturedBodies) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 LLM calls (1 preempted + 1 unified), got %d", len(capturedBodies))
	}
	turn2Body := capturedBodies[1]
	capturedBodies = nil
	blockFirstCall = false
	mu.Unlock()

	if !strings.Contains(turn2Body, "FIRST-MSG-10086") || !strings.Contains(turn2Body, "SECOND-MSG-10087") {
		t.Fatalf("expected turn 2 LLM payload to include both burst visitor messages, got: %s", turn2Body)
	}

	// --- Part 2: Feishu Channel Webhook Burst Debounce & Coalescing ---
	chRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/channels", map[string]any{
		"kind":   "feishu",
		"name":   "飞书防抖测试机器人",
		"config": map[string]any{"debounce_ms": 250},
	}, deskHdr)
	if chRec.Code != http.StatusCreated {
		t.Fatalf("create feishu channel failed: %d %s", chRec.Code, chRec.Body.String())
	}
	var chResp struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	_ = json.Unmarshal(chRec.Body.Bytes(), &chResp)
	if chResp.Channel.ID == "" {
		t.Fatalf("missing channel id in response: %s", chRec.Body.String())
	}

	feishuDone1 := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		feishuDone1 <- doJSON(t, app.Handler, http.MethodPost, "/api/v1/channels/"+chResp.Channel.ID+"/webhook", map[string]any{
			"external_id": "feishu-user-burst-1",
			"message":     "FEISHU-PART-1 你好在吗",
		}, nil)
	}()

	time.Sleep(60 * time.Millisecond)

	feishuRec2 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/channels/"+chResp.Channel.ID+"/webhook", map[string]any{
		"external_id": "feishu-user-burst-1",
		"message":     "FEISHU-PART-2 帮我看下发票怎么开",
	}, nil)
	if feishuRec2.Code != http.StatusOK {
		t.Fatalf("feishu webhook 2 failed: %d %s", feishuRec2.Code, feishuRec2.Body.String())
	}
	var fResp2 struct {
		Superseded bool   `json:"superseded"`
		Reply      string `json:"reply"`
	}
	_ = json.Unmarshal(feishuRec2.Body.Bytes(), &fResp2)
	if fResp2.Superseded || !strings.Contains(fResp2.Reply, "已收到您的补充说明") {
		t.Fatalf("expected feishu webhook 2 to produce unified reply, got %+v", fResp2)
	}

	select {
	case feishuRec1 := <-feishuDone1:
		var fResp1 struct {
			Superseded bool   `json:"superseded"`
			Reply      string `json:"reply"`
		}
		_ = json.Unmarshal(feishuRec1.Body.Bytes(), &fResp1)
		if !fResp1.Superseded || fResp1.Reply != "" {
			t.Fatalf("expected feishu webhook 1 to be superseded with empty reply, got %+v", fResp1)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("superseded feishu webhook 1 did not return promptly")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedBodies) != 1 {
		t.Fatalf("expected exactly 1 LLM call for 2 debounced Feishu messages, got %d", len(capturedBodies))
	}
	if !strings.Contains(capturedBodies[0], "FEISHU-PART-1") || !strings.Contains(capturedBodies[0], "FEISHU-PART-2") {
		t.Fatalf("expected coalesced Feishu LLM call to contain both burst messages, got: %s", capturedBodies[0])
	}
}
