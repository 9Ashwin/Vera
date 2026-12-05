package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/google/jsonschema-go/jsonschema"
	"google.golang.org/adk/v2/tool"
)

const (
	maxToolOutputRunes = 4000
	maxToolErrorRunes  = 600
)

// Tool represents a typed callable tool exposed to ADK-Go v2 agents.
type Tool struct {
	NameValue        string
	DescriptionValue string
	JSONSchema       json.RawMessage
	ReadOnly         bool
	RequiresApproval bool
	Execute          func(ctx context.Context, args json.RawMessage) (any, error)
}

// Name returns the tool's identifier.
func (t Tool) Name() string {
	return t.NameValue
}

// Description returns the tool's natural-language description.
func (t Tool) Description() string {
	return t.DescriptionValue
}

// MustNewTool constructs a strongly-typed Tool whose JSON Schema is derived from T.
func MustNewTool[T any, R any](name, description string, fn func(context.Context, T) (R, error)) Tool {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		panic("assistant: tool name is required")
	}
	if adkruntime.IsForbiddenToolName(trimmedName) {
		panic(fmt.Sprintf("assistant: forbidden tool name %q", trimmedName))
	}
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("assistant: invalid tool schema for %q: %v", trimmedName, err))
	}
	rawSchema, err := json.Marshal(schema)
	if err != nil {
		panic(fmt.Sprintf("assistant: marshal tool schema for %q: %v", trimmedName, err))
	}
	return Tool{
		NameValue:        trimmedName,
		DescriptionValue: description,
		JSONSchema:       rawSchema,
		ReadOnly:         isReadOnlyTool(trimmedName),
		RequiresApproval: trimmedName == "create_refund" || trimmedName == "create_return" || trimmedName == "request_invoice" || trimmedName == "red_flush_invoice",
		Execute: func(ctx context.Context, args json.RawMessage) (any, error) {
			var in T
			raw := args
			if len(raw) == 0 {
				raw = json.RawMessage(`{}`)
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, fmt.Errorf("invalid arguments for tool %s: %w", trimmedName, err)
			}
			return fn(ctx, in)
		},
	}
}

// ContextProvider dynamically injects a context block (e.g. RAG policies, visitor memory)
// before the model starts a turn. Returning an empty string omits the block.
type ContextProvider func(ctx context.Context, userQuery string) (string, error)

func isReadOnlyTool(name string) bool {
	return name == "list_buyer_orders" || name == "query_product_catalog" || name == "query_order" || name == "query_shipping" || name == "query_invoice" || name == "search_visitor_memory" ||
		name == "search_knowledge" || name == "read_document" ||
		name == "load_skill" || name == "list_skills" || name == "load_skill_resource"
}

// encodeToolOutput normalizes, redacts, and truncates tool outputs into ADK map[string]any payloads.
func encodeToolOutput(res any, toolErr error) (map[string]any, bool) {
	if toolErr != nil {
		msg := truncateToolText(redact.Redact(toolErr.Error()), maxToolErrorRunes)
		return map[string]any{"error": msg}, true
	}
	if s, ok := res.(string); ok {
		return map[string]any{"result": truncateToolText(redact.Redact(s), maxToolOutputRunes)}, false
	}
	if m, ok := res.(map[string]any); ok {
		redacted := redact.RedactMap(m)
		raw, err := json.Marshal(redacted)
		if err == nil && len([]rune(string(raw))) > maxToolOutputRunes {
			return map[string]any{
				"truncated": true,
				"result":    truncateToolText(string(raw), maxToolOutputRunes),
			}, false
		}
		return redacted, false
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return map[string]any{"result": truncateToolText(redact.Redact(fmt.Sprint(res)), maxToolOutputRunes)}, false
	}
	redactedStr := redact.Redact(string(raw))
	if len([]rune(redactedStr)) > maxToolOutputRunes {
		return map[string]any{
			"truncated": true,
			"result":    truncateToolText(redactedStr, maxToolOutputRunes),
		}, false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(redactedStr), &obj); err == nil && obj != nil {
		return obj, false
	}
	return map[string]any{"result": redactedStr}, false
}

// truncateToolText caps oversized tool outputs and error strings while preserving both
// head and tail context so external HTTP APIs cannot overflow the model context window.
func truncateToolText(s string, maxRunes int) string {
	return adkruntime.TruncateToolOutput(s, maxRunes)
}

// ToADKTool adapts a Vera Tool into a native ADK tool.Tool.
func ToADKTool(t Tool) (tool.Tool, error) {
	return adkruntime.NewToolAdapter(adkruntime.ToolSpec{
		Name:             t.Name(),
		Description:      t.Description(),
		JSONSchema:       t.JSONSchema,
		ReadOnly:         t.ReadOnly || isReadOnlyTool(t.Name()),
		RequiresApproval: t.RequiresApproval,
		ExecuteMap: func(ctx context.Context, args json.RawMessage) (map[string]any, error) {
			res, err := t.Execute(ctx, args)
			encoded, _ := encodeToolOutput(res, err)
			return encoded, nil
		},
	})
}
