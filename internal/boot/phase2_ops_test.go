package boot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/google/uuid"
)

func bootPhase2App(t *testing.T, opts boot.Options) *boot.App {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	app, err := boot.New(t.Context(), cfg, opts)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	return app
}

func loginPhase2Admin(t *testing.T, handler http.Handler) string {
	t.Helper()
	rec := doJSON(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    auth.DefaultAdminEmail,
		"password": auth.DefaultAdminPassword,
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d %s", rec.Code, rec.Body.String())
	}
	var tp auth.TokenPair
	_ = json.Unmarshal(rec.Body.Bytes(), &tp)
	return tp.AccessToken
}

func issuePhase2Visitor(t *testing.T, handler http.Handler, externalID, displayName string) string {
	t.Helper()
	rec := doJSON(t, handler, http.MethodPost, "/api/v1/visitor/token", map[string]string{
		"external_id":  externalID,
		"display_name": displayName,
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue visitor token failed: %d %s", rec.Code, rec.Body.String())
	}
	var vt auth.VisitorTokenResult
	_ = json.Unmarshal(rec.Body.Bytes(), &vt)
	return vt.Token
}

func TestPhase2_TicketLifecycleIdempotencyAndConcurrentClaim(t *testing.T) {
	app := bootPhase2App(t, boot.Options{})
	adminToken := loginPhase2Admin(t, app.Handler)
	visToken := issuePhase2Visitor(t, app.Handler, "buyer-alice", "Alice")

	// Create a conversation to link the ticket.
	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create conversation: %d %s", convRec.Code, convRec.Body.String())
	}
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	uniqueKey := "phase2-test-" + uuid.NewString()
	createPayload := map[string]any{
		"conversation_id": conv.ID,
		"unique_key":      uniqueKey,
		"title":           "高金额退款财务复核",
		"description":     "订单 ORD-10087 需财务核对原路退回状态",
		"category":        "refund",
		"priority":        "normal",
	}

	// 1. First create succeeds (201).
	rec1 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/tickets", createPayload, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if rec1.Code != http.StatusCreated {
		t.Fatalf("create ticket expected 201, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var created struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Priority string `json:"priority"`
	}
	_ = json.Unmarshal(rec1.Body.Bytes(), &created)
	if created.Status != "open" {
		t.Fatalf("expected initial status=open, got %s", created.Status)
	}

	// 2. Duplicate unique_key returns 409 Conflict.
	recDup := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/tickets", createPayload, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if recDup.Code != http.StatusConflict {
		t.Fatalf("duplicate unique_key expected 409, got %d: %s", recDup.Code, recDup.Body.String())
	}

	// 3. Concurrent Redis-locked claim: 8 goroutines race, exactly 1 must succeed.
	const workers = 8
	var okCount, conflictCount atomic.Int32
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/tickets/"+created.ID+"/claim", nil, map[string]string{
				"Authorization": "Bearer " + adminToken,
			})
			switch r.Code {
			case http.StatusOK:
				okCount.Add(1)
			case http.StatusConflict:
				conflictCount.Add(1)
			default:
				t.Errorf("unexpected status during concurrent claim: %d %s", r.Code, r.Body.String())
			}
		}()
	}
	wg.Wait()
	if okCount.Load() != 1 || conflictCount.Load() != workers-1 {
		t.Fatalf("expected 1 claim winner and %d conflicts, got ok=%d conflict=%d", workers-1, okCount.Load(), conflictCount.Load())
	}

	// 4. Reply, Urge (escalates normal -> urgent), On Hold, and Resolve.
	replyRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/tickets/"+created.ID+"/reply", map[string]any{
		"body": "已联系财务核实打款流水，预计 2 小时内反馈。",
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if replyRec.Code != http.StatusCreated {
		t.Fatalf("reply ticket failed: %d %s", replyRec.Code, replyRec.Body.String())
	}

	urgeRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/tickets/"+created.ID+"/urge", map[string]any{
		"note": "访客再次催办",
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if urgeRec.Code != http.StatusOK {
		t.Fatalf("urge ticket failed: %d %s", urgeRec.Code, urgeRec.Body.String())
	}
	var urged struct {
		UrgeCount int32  `json:"urge_count"`
		Priority  string `json:"priority"`
	}
	_ = json.Unmarshal(urgeRec.Body.Bytes(), &urged)
	if urged.UrgeCount != 1 || urged.Priority != "urgent" {
		t.Fatalf("expected urge_count=1 priority=urgent, got %+v", urged)
	}

	resolveRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/tickets/"+created.ID+"/status", map[string]any{
		"status": "resolved",
		"note":   "财务已确认退款到账",
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if resolveRec.Code != http.StatusOK {
		t.Fatalf("resolve ticket failed: %d %s", resolveRec.Code, resolveRec.Body.String())
	}

	// 5. Verify chronological timeline events.
	detailRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/tickets/"+created.ID, nil, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if detailRec.Code != http.StatusOK {
		t.Fatalf("get ticket detail failed: %d %s", detailRec.Code, detailRec.Body.String())
	}
	var detail struct {
		Ticket struct {
			Status string `json:"status"`
		} `json:"ticket"`
		Events []struct {
			EventType string `json:"event_type"`
		} `json:"events"`
	}
	_ = json.Unmarshal(detailRec.Body.Bytes(), &detail)
	if detail.Ticket.Status != "resolved" || len(detail.Events) < 5 {
		t.Fatalf("expected resolved ticket with >=5 events, got status=%s events=%d", detail.Ticket.Status, len(detail.Events))
	}
}

func TestPhase2_CRMOrdersProactiveCopilotFallbackAndFeedback(t *testing.T) {
	// Inject a failing LLM HTTP client to verify deterministic fallback chain + copilot graceful fallback.
	failingClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"error":"upstream overloaded"}`)),
			}, nil
		}),
	}
	app := bootPhase2App(t, boot.Options{LLMHTTPClient: failingClient})
	adminToken := loginPhase2Admin(t, app.Handler)
	visToken := issuePhase2Visitor(t, app.Handler, "buyer-bob", "Bob")

	// 1. Visitor Orders & Proactive Prompts.
	ordersRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/orders?tab=in_transit", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if ordersRec.Code != http.StatusOK || !strings.Contains(ordersRec.Body.String(), "ORD-20001") {
		t.Fatalf("expected buyer-bob in_transit order ORD-20001, got %d: %s", ordersRec.Code, ordersRec.Body.String())
	}

	promptsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/proactive-prompts", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if promptsRec.Code != http.StatusOK || !strings.Contains(promptsRec.Body.String(), "ORD-20001") {
		t.Fatalf("expected proactive prompts mentioning ORD-20001, got %d: %s", promptsRec.Code, promptsRec.Body.String())
	}

	// 2. Create conversation & test LLM outage -> deterministic PART keyword fallback rule.
	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	sseRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages", map[string]any{
		"content": "我的快递到哪了",
	}, map[string]string{"X-Visitor-Token": visToken})
	if sseRec.Code != http.StatusOK {
		t.Fatalf("send visitor message failed: %d %s", sseRec.Code, sseRec.Body.String())
	}
	sseBody := sseRec.Body.String()
	if !strings.Contains(sseBody, `"FALLBACK_APPLIED"`) || strings.Contains(sseBody, `"RUN_ERROR"`) {
		t.Fatalf("expected FALLBACK_APPLIED without RUN_ERROR, got:\n%s", sseBody)
	}

	// 3. Verify 10x length anti-false-positive guard -> falls through to automatic HANDOFF_CREATED.
	longMsg := "我想反馈一个非常非常复杂的售后体验问题，之前买了好多东西一直都很满意，但是这次快递包装有点压痕而且我家里人签收的时候没来得及当面验货，希望你们能帮我妥善处理一下"
	sseLong := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages", map[string]any{
		"content": longMsg,
	}, map[string]string{"X-Visitor-Token": visToken})
	if !strings.Contains(sseLong.Body.String(), `"HANDOFF_CREATED"`) {
		t.Fatalf("expected 10x length guard to skip short keyword rule and trigger HANDOFF_CREATED, got:\n%s", sseLong.Body.String())
	}

	// 4. Operator CRM endpoint.
	crmRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+conv.ID+"/crm", nil, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if crmRec.Code != http.StatusOK || !strings.Contains(crmRec.Body.String(), "ORD-20001") {
		t.Fatalf("expected CRM payload with ORD-20001, got %d: %s", crmRec.Code, crmRec.Body.String())
	}

	// 5. Operator Copilot Assist is strictly read-only (does not append visitor-visible messages).
	msgsBefore, _ := app.ConversationService.ListMessages(context.Background(), app.AuthService.DefaultWorkspaceID(), uuid.MustParse(conv.ID))
	assistRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/assist", nil, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if assistRec.Code != http.StatusOK {
		t.Fatalf("copilot assist failed: %d %s", assistRec.Code, assistRec.Body.String())
	}
	var assist struct {
		SuggestedReply     string   `json:"suggested_reply"`
		RecommendedActions []string `json:"recommended_actions"`
	}
	_ = json.Unmarshal(assistRec.Body.Bytes(), &assist)
	if strings.TrimSpace(assist.SuggestedReply) == "" || len(assist.RecommendedActions) == 0 {
		t.Fatalf("expected non-empty copilot suggestion, got %+v", assist)
	}
	msgsAfter, _ := app.ConversationService.ListMessages(context.Background(), app.AuthService.DefaultWorkspaceID(), uuid.MustParse(conv.ID))
	if len(msgsAfter) != len(msgsBefore) {
		t.Fatalf("copilot assist must not mutate messages: before=%d after=%d", len(msgsBefore), len(msgsAfter))
	}

	// 6. Per-message feedback (thumbs down) + Operator review queue + Metrics enrichment.
	var assistantMsgID string
	for _, m := range msgsAfter {
		if m.Role == "assistant" {
			assistantMsgID = uuid.UUID(m.ID.Bytes).String()
			break
		}
	}
	if assistantMsgID == "" {
		t.Fatalf("expected an assistant message to rate")
	}

	fbRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages/"+assistantMsgID+"/feedback", map[string]any{
		"rating": "down",
		"reason": "希望直接显示物流节点",
	}, map[string]string{"X-Visitor-Token": visToken})
	if fbRec.Code != http.StatusOK {
		t.Fatalf("submit message feedback failed: %d %s", fbRec.Code, fbRec.Body.String())
	}
	var fb struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fbRec.Body.Bytes(), &fb)

	queueRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/feedback?rating=down&status=open", nil, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if queueRec.Code != http.StatusOK || !strings.Contains(queueRec.Body.String(), "希望直接显示物流节点") {
		t.Fatalf("expected open negative feedback in queue, got %d: %s", queueRec.Code, queueRec.Body.String())
	}

	patchRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/feedback/"+fb.ID, map[string]any{
		"status": "resolved",
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("resolve feedback failed: %d %s", patchRec.Code, patchRec.Body.String())
	}

	metricsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/metrics", nil, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if metricsRec.Code != http.StatusOK || !strings.Contains(metricsRec.Body.String(), `"fallback_hits"`) || !strings.Contains(metricsRec.Body.String(), `"tickets"`) {
		t.Fatalf("expected enriched metrics payload, got %d: %s", metricsRec.Code, metricsRec.Body.String())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		buf = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
