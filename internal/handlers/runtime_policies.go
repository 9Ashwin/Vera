package handlers

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/policy"
)

// ListPolicyPacks returns all validated built-in declarative transactional policy packs.
func (h *RuntimeDeskHandler) ListPolicyPacks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"packs": policy.BuiltInPacks(),
	})
}

// EvaluatePolicyPack executes a safe, zero-mutation dry-run evaluation of a declarative policy rule.
func (h *RuntimeDeskHandler) EvaluatePolicyPack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PackID   string           `json:"pack_id"`
		ToolName string           `json:"tool_name"`
		Locale   string           `json:"locale"`
		Input    policy.EvalInput `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	pack, ok := policy.LookupPack(strings.TrimSpace(req.PackID))
	if !ok {
		apperror.WriteHTTP(w, apperror.NotFound("policy_pack_not_found", "policy pack not found"))
		return
	}
	if strings.TrimSpace(req.ToolName) == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("missing_tool_name", "tool_name is required"))
		return
	}
	if strings.TrimSpace(req.Input.Locale) == "" {
		req.Input.Locale = req.Locale
	}
	if strings.TrimSpace(req.Input.Locale) == "" {
		req.Input.Locale = "en"
	}
	trace := policy.Evaluate(pack, strings.TrimSpace(req.ToolName), req.Input)
	writeJSON(w, http.StatusOK, trace)
}
