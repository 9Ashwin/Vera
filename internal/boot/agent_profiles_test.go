package boot_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
)

func TestAgentProfiles_CRUD_ToolWhitelistAndHandoffTrigger(t *testing.T) {
	app := bootTestApp(t, boot.Options{})
	adminTok := loginTestAdmin(t, app.Handler)

	// 1. Verify /healthz exposes build version metadata
	hRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(hRec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if hRec.Code != http.StatusOK || !strings.Contains(hRec.Body.String(), `"version"`) {
		t.Fatalf("expected /healthz with version, got %d %s", hRec.Code, hRec.Body.String())
	}

	// 2. List seeded Agent Profiles & safe tool catalog
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/desk/agent-profiles", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list agent profiles failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "default-concierge") || !strings.Contains(rec.Body.String(), "query_order") {
		t.Fatalf("expected seeded profile & tool catalog, got %s", rec.Body.String())
	}

	// 3. Reject unsafe/unknown tools (no code/shell execution sandbox allowed!)
	badBody, _ := json.Marshal(map[string]any{
		"slug":          "unsafe-agent",
		"name":          "Unsafe Shell Agent",
		"allowed_tools": []string{"run_shell"},
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/desk/agent-profiles", bytes.NewReader(badBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting unsupported tool run_shell, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Create a custom VIP profile with custom handoff trigger, skill_slugs & read-only tools
	goodBody, _ := json.Marshal(map[string]any{
		"slug":                     "vip-concierge",
		"name":                     "VIP Specialist",
		"skill_group_slug":         "vip",
		"system_prompt":            "Handle VIP orders carefully.",
		"allowed_tools":            []string{"query_order", "query_shipping", "escalate_to_human"},
		"skill_slugs":              []string{"Return-Refund", "invoice"},
		"handoff_triggers":         []string{"vip-escalation-code-999"},
		"max_turns_before_handoff": 6,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/desk/agent-profiles", bytes.NewReader(goodBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upsert agent profile failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"return-refund"`) {
		t.Fatalf("expected normalized skill_slugs in profile response, got %s", rec.Body.String())
	}

	// 5. Upsert an editable Workspace SOP Skill
	skillBody, _ := json.Marshal(map[string]any{
		"slug":        "warranty-check",
		"name":        "1-Year Hardware Warranty SOP",
		"description": "Verify order date within 365 days before offering hardware replacement.",
		"content":     "Step 1: Call query_order. Step 2: Confirm purchase within 365 days.",
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/desk/workspace-skills", bytes.NewReader(skillBody))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upsert workspace skill failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/desk/workspace-skills", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "warranty-check") {
		t.Fatalf("expected warranty-check in workspace skills list, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPreSalesProfile_OmitsWriteToolsFromLLMRequest(t *testing.T) {
	var mu sync.Mutex
	var capturedToolNames []string

	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model string `json:"model"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		mu.Lock()
		capturedToolNames = nil
		for _, td := range req.Tools {
			capturedToolNames = append(capturedToolNames, td.Function.Name)
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{
			"id": "ps-1", "object": "chat.completion.chunk", "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": "I can help with pre-sales questions."}, "finish_reason": "stop"}},
		})
		_, _ = w.Write([]byte("data: " + string(chunk) + "\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(fakeLLM.Close)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	cfg.LLMBaseURL = fakeLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-key"
	cfg.LLMPrimaryModel = "test-model"
	cfg.LLMFallbackModel = ""
	cfg.LLMEmbedModel = ""
	cfg.LLMRerankModel = ""
	cfg.DisableIMChannels = true
	cfg.VisitorMsgRateLimitMin = 0
	cfg.VisitorMsgRateLimitDay = 0
	app, err := boot.New(t.Context(), cfg, boot.Options{PublicRateLimit: 1000})
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })

	adminTok := loginTestAdmin(t, app.Handler)

	// Issue visitor token & conversation, then route conversation to pre_sales skill group.
	vBody, _ := json.Marshal(map[string]string{"external_id": "buyer-alice"})
	vRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(vRec, httptest.NewRequest(http.MethodPost, "/api/v1/visitor/token", bytes.NewReader(vBody)))
	var vOut auth.VisitorTokenResult
	_ = json.Unmarshal(vRec.Body.Bytes(), &vOut)

	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/visitor/conversations", nil)
	cReq.Header.Set("X-Visitor-Token", vOut.Token)
	cRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(cRec, cReq)
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(cRec.Body.Bytes(), &conv)

	sgBody, _ := json.Marshal(map[string]string{"skill_group_slug": "pre_sales"})
	sgReq := httptest.NewRequest(http.MethodPatch, "/api/v1/desk/conversations/"+conv.ID+"/skill-group", bytes.NewReader(sgBody))
	sgReq.Header.Set("Authorization", "Bearer "+adminTok)
	sgReq.Header.Set("Content-Type", "application/json")
	sgRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(sgRec, sgReq)
	if sgRec.Code != http.StatusOK {
		t.Fatalf("assign pre_sales skill group failed: %d %s", sgRec.Code, sgRec.Body.String())
	}

	mBody, _ := json.Marshal(map[string]string{"content": "Can you refund ORD-10086 for me right now?"})
	mReq := httptest.NewRequest(http.MethodPost, "/api/v1/visitor/conversations/"+conv.ID+"/messages", bytes.NewReader(mBody))
	mReq.Header.Set("X-Visitor-Token", vOut.Token)
	mReq.Header.Set("Content-Type", "application/json")
	mRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("send message failed: %d %s", mRec.Code, mRec.Body.String())
	}

	mu.Lock()
	tools := append([]string(nil), capturedToolNames...)
	mu.Unlock()
	if len(tools) == 0 {
		t.Fatal("expected pre_sales read-only tools sent to LLM")
	}
	for _, forbidden := range []string{"create_refund", "create_return", "request_invoice", "red_flush_invoice"} {
		for _, got := range tools {
			if got == forbidden {
				t.Fatalf("pre_sales profile leaked write tool %q into LLM request tools=%v", forbidden, tools)
			}
		}
	}
}
