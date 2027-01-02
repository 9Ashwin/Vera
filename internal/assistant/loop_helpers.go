package assistant

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

func decodeOrderIDState(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func extractVerifiedOrderIDs(toolName string, result map[string]any) []string {
	if hasErr, _ := result["error"].(string); strings.TrimSpace(hasErr) != "" {
		return nil
	}
	var out []string
	switch toolName {
	case "query_order":
		if found, ok := result["found"].(bool); ok && !found {
			return nil
		}
		if oid, _ := result["order_id"].(string); strings.TrimSpace(oid) != "" {
			out = append(out, strings.TrimSpace(oid))
		} else if ord, ok := result["order"].(map[string]any); ok {
			if oid, _ := ord["order_id"].(string); strings.TrimSpace(oid) != "" {
				out = append(out, strings.TrimSpace(oid))
			}
		}
	case "query_shipping":
		if oid, _ := result["order_id"].(string); strings.TrimSpace(oid) != "" {
			out = append(out, strings.TrimSpace(oid))
		}
	case "list_buyer_orders":
		if rawOrders, ok := result["orders"].([]any); ok {
			for _, item := range rawOrders {
				if ord, ok := item.(map[string]any); ok {
					if oid, _ := ord["order_id"].(string); strings.TrimSpace(oid) != "" {
						out = append(out, strings.TrimSpace(oid))
					}
				}
			}
		}
	}
	return out
}

func mergeRecentOrderIDs(existing, added []string, maxKeep int) []string {
	merged := make([]string, 0, len(existing)+len(added))
	seen := make(map[string]bool, len(existing)+len(added))
	for _, id := range append(slices.Clone(existing), added...) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		merged = append(merged, id)
	}
	if maxKeep > 0 && len(merged) > maxKeep {
		merged = merged[len(merged)-maxKeep:]
	}
	return merged
}

func (e *Engine) resolveTurnTools(input RunInput) []Tool {
	rawTools := append(slices.Clone(e.baseTools), input.Tools...)
	if len(input.AllowedTools) == 0 {
		return rawTools
	}
	allowSet := make(map[string]bool, len(input.AllowedTools))
	for _, name := range input.AllowedTools {
		allowSet[strings.TrimSpace(name)] = true
	}
	filtered := make([]Tool, 0, len(rawTools))
	for _, t := range rawTools {
		if allowSet[t.Name()] {
			filtered = append(filtered, t)
		}
	}
	return filtered
}

func appendRunningToolStep(toolSteps *[]map[string]any, callID, toolName, target string) int {
	stepRecord := map[string]any{
		"call_id": callID,
		"name":    toolName,
		"status":  "running",
	}
	if target != "" {
		stepRecord["target"] = target
	}
	if toolName == "load_skill" || toolName == "list_skills" || toolName == "load_skill_resource" {
		stepRecord["internal"] = true
	}
	idx := len(*toolSteps)
	*toolSteps = append(*toolSteps, stepRecord)
	return idx
}

func finalizeToolStep(stepRecord map[string]any, toolName, target string, callStart time.Time, resVal any, toolErr error) (string, bool) {
	stepRecord["status"] = "done"
	stepRecord["duration_ms"] = time.Since(callStart).Milliseconds()
	summary, isDedup := summarizeToolResult(toolName, target, resVal, toolErr)
	if isDedup {
		stepRecord["dedup"] = true
	}
	if summary != "" {
		stepRecord["summary"] = summary
	}
	return summary, isDedup
}

func yieldToolStart(callID, toolName, parentMsgID, rawArgs string, yield func(AGUIEvent, error) bool) bool {
	if !yield(NewToolCallStartEvent(callID, toolName, parentMsgID), nil) {
		return false
	}
	if rawArgs != "" && rawArgs != "{}" && rawArgs != "null" {
		if !yield(NewToolCallArgsEvent(callID, rawArgs), nil) {
			return false
		}
	}
	return true
}

func yieldToolEnd(callID, _, summary, toolName string, isEval bool, rawOutput map[string]any, yield func(AGUIEvent, error) bool) bool {
	if !yield(NewToolCallEndEvent(callID), nil) {
		return false
	}
	if strings.TrimSpace(summary) != "" {
		if !yield(NewToolCallResultEvent(callID+":result", callID, summary), nil) {
			return false
		}
	}
	if isEval && rawOutput != nil {
		if !yield(NewCustomEvent("EVAL_TOOL_TRACE", map[string]any{
			"tool_call_id": callID,
			"tool_name":    toolName,
			"raw_output":   rawOutput,
		}), nil) {
			return false
		}
	}
	return true
}
