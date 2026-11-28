package boot_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/google/uuid"
)

func TestOpsPro_AutoQA_KnowledgeMining_QueueAndAPIToolGroup(t *testing.T) {
	app := bootPhase2App(t, boot.Options{})
	adminToken := loginPhase2Admin(t, app.Handler)
	deskAuth := map[string]string{"Authorization": "Bearer " + adminToken}

	// 1. Issue visitor token & create conversation
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "opspro-buyer-" + uuid.NewString()[:8],
		"display_name": "测试买家",
	}, nil)
	if visRec.Code != http.StatusOK {
		t.Fatalf("visitor token failed: %d %s", visRec.Code, visRec.Body.String())
	}
	var visResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visResp)
	visAuth := map[string]string{"X-Visitor-Token": visResp.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"channel_kind": "web"}, visAuth)
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)
	convUUID, _ := uuid.Parse(conv.ID)

	// Append visitor question & an assistant reply with an unfulfilled refund promise to verify Auto-QA catches it.
	wsID := app.AuthService.DefaultWorkspaceID()
	_, _ = app.ConversationService.AppendMessage(t.Context(), wsID, convUUID, "visitor", "vis", "我的定制礼盒外包装破损了怎么申请赔偿？", nil)
	_, _ = app.ConversationService.AppendMessage(t.Context(), wsID, convUUID, "assistant", "assistant", "已为您提交退款，请稍等。", nil)

	// 2. Request human handoff -> verify skill group auto-routed to after_sales & queue position >= 1
	hoffRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/request-human", map[string]any{
		"reason": "破损理赔需要人工定损",
	}, visAuth)
	if hoffRec.Code != http.StatusOK && hoffRec.Code != http.StatusCreated {
		t.Fatalf("handoff failed: %d %s", hoffRec.Code, hoffRec.Body.String())
	}

	qRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/conversations/"+conv.ID+"/queue-status", nil, visAuth)
	if qRec.Code != http.StatusOK {
		t.Fatalf("queue status failed: %d %s", qRec.Code, qRec.Body.String())
	}
	var qStatus struct {
		SkillGroupSlug string `json:"skill_group_slug"`
		QueuePosition  int    `json:"queue_position"`
	}
	_ = json.Unmarshal(qRec.Body.Bytes(), &qStatus)
	if qStatus.SkillGroupSlug != "after_sales" || qStatus.QueuePosition < 1 {
		t.Fatalf("expected after_sales & queue_position>=1, got %+v", qStatus)
	}

	// 3. Offline leave-message creates an idempotent ticket
	lmRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/leave-message", map[string]any{
		"note": "不方便在线等，请回电处理破损理赔",
	}, visAuth)
	if lmRec.Code != http.StatusCreated {
		t.Fatalf("leave-message failed: %d %s", lmRec.Code, lmRec.Body.String())
	}

	// 4. Online Auto-QA detects unfulfilled_refund_promise and flags report
	qaRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/qa/conversations/"+conv.ID+"/inspect", nil, deskAuth)
	if qaRec.Code != http.StatusOK {
		t.Fatalf("inspect qa failed: %d %s", qaRec.Code, qaRec.Body.String())
	}
	var qaRep struct {
		PromiseFulfilled bool     `json:"promise_fulfilled"`
		ReviewerStatus   string   `json:"reviewer_status"`
		RiskFlags        []string `json:"risk_flags"`
	}
	_ = json.Unmarshal(qaRec.Body.Bytes(), &qaRep)
	if qaRep.PromiseFulfilled || qaRep.ReviewerStatus != "flagged" {
		t.Fatalf("expected flagged unfulfilled promise QA report, got %+v", qaRep)
	}

	// 5. Knowledge mining captures the pre-handoff gap question and adopts it into KB
	mRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/knowledge/mining", nil, deskAuth)
	if mRec.Code != http.StatusOK || !strings.Contains(mRec.Body.String(), "定制礼盒外包装破损") {
		t.Fatalf("expected mined question in queue, got %d: %s", mRec.Code, mRec.Body.String())
	}

	// 6. No-code HTTP API Tool Group with HMAC-SHA256 live debugger
	var gotSig string
	mockBiz := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Vera-Signature")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"stock":42,"warehouse":"杭州仓"}`))
	}))
	defer mockBiz.Close()

	tgRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/api-tool-groups", map[string]any{
		"name":        "WMS 仓储查询",
		"base_url":    mockBiz.URL,
		"auth_kind":   "hmac_sha256",
		"auth_secret": "demo-hmac-secret",
		"tools": []map[string]any{
			{"name": "query_stock", "method": "POST", "path": "/stock", "description": "查实时库存", "read_only": true},
		},
	}, deskAuth)
	if tgRec.Code != http.StatusOK {
		t.Fatalf("create api tool group failed: %d %s", tgRec.Code, tgRec.Body.String())
	}
	var tg struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tgRec.Body.Bytes(), &tg)
	t.Cleanup(func() {
		_ = doJSON(t, app.Handler, http.MethodDelete, "/api/v1/desk/api-tool-groups/"+tg.ID, nil, deskAuth)
	})

	testRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/api-tool-groups/"+tg.ID+"/test", map[string]any{
		"method": "POST",
		"path":   "/stock",
		"params": map[string]any{"sku": "SKU-001"},
	}, deskAuth)
	if testRec.Code != http.StatusOK || !strings.Contains(testRec.Body.String(), "杭州仓") || gotSig == "" {
		t.Fatalf("api tool test failed: code=%d sig=%q body=%s", testRec.Code, gotSig, testRec.Body.String())
	}
}
