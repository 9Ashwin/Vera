package assistant

import (
	"fmt"
	"slices"
	"strings"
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
