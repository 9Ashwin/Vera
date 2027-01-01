package assistant

import (
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
)

// newAfterToolRecorder returns a GuardrailConfig.OnAfterTool hook that records
// verified order IDs and merges/re-filters pre-sales constraints. Plugin
// AfterTool callbacks short-circuit llmagent AfterToolCallbacks, so both state
// recorders must run inside the guardrail callback after result sanitization.
func newAfterToolRecorder(userMessage string) func(agent.Context, tool.Tool, map[string]any, map[string]any) map[string]any {
	return func(cbCtx agent.Context, t tool.Tool, args, result map[string]any) map[string]any {
		if cbCtx == nil || t == nil || result == nil {
			return nil
		}
		st := cbCtx.State()
		if st == nil {
			return nil
		}
		if extracted := extractVerifiedOrderIDs(t.Name(), result); len(extracted) > 0 {
			var existing []string
			if raw, gErr := st.Get("verified_order_ids"); gErr == nil {
				existing = decodeOrderIDState(raw)
			}
			merged := mergeRecentOrderIDs(existing, extracted, 10)
			_ = st.Set("verified_order_ids", merged)
		}
		if t.Name() == "query_product_catalog" {
			if errText, ok := result["error"].(string); ok && strings.TrimSpace(errText) != "" {
				// A rejected tool call (for example an invalid budget mode) must not
				// pollute the confirmed Purchase SPEC state.
				return nil
			}
			if recommend, _ := args["recommend"].(bool); recommend {
				state := loadRecommendationConstraints(st)
				state.applyArgs(mergeCatalogToolArgs(args, result["normalized_args"]), userMessage)
				saveRecommendationConstraints(st, state)
				return state.filterResult(result)
			}
		}
		return nil
	}
}

// mergeCatalogToolArgs overlays deterministic catalog intent inferred from the
// visitor's message (for example a missed keyword or quantity) onto the model's
// explicit tool arguments before they are persisted into Purchase SPEC state.
func mergeCatalogToolArgs(args map[string]any, normalized any) map[string]any {
	overrides, ok := normalized.(map[string]any)
	if !ok || len(overrides) == 0 {
		return args
	}
	merged := make(map[string]any, len(args)+len(overrides))
	for k, v := range args {
		merged[k] = v
	}
	for k, v := range overrides {
		merged[k] = v
	}
	return merged
}
