package boot_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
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
