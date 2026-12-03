package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/google/jsonschema-go/jsonschema"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolutils"
	"google.golang.org/genai"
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
		RequiresApproval: trimmedName == "create_refund" || trimmedName == "create_return",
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

// ToolInvocationContext carries per-call metadata through the ToolMiddleware chain.
// Setting Terminate=true halts the ADK agent loop immediately via SkipSummarization.
type ToolInvocationContext struct {
	CallID    string
	Tool      Tool
	Arguments string
	RawArgs   json.RawMessage
	Terminate bool
}

// ToolHandler executes a single tool invocation.
type ToolHandler func(ctx context.Context, call *ToolInvocationContext) (any, error)

// ToolMiddleware intercepts tool calls for deduplication, guardrails, approval pauses, or handoff termination.
type ToolMiddleware func(next ToolHandler, ctx context.Context, call *ToolInvocationContext) (any, error)

// ContextProvider dynamically injects a context block (e.g. RAG policies, SOP skills, visitor memory)
// before the model starts a turn. Returning an empty string omits the block.
type ContextProvider func(ctx context.Context, userQuery string) (string, error)

func isReadOnlyTool(name string) bool {
	return name == "query_order" || name == "query_shipping" || name == "load_skill"
}

// perTurnReadToolDedupMiddleware prevents models from looping on identical read-only tool calls in a single turn.
// The cache is guarded by a mutex so parallel read-only tool batches can safely execute concurrently.
func perTurnReadToolDedupMiddleware() ToolMiddleware {
	var mu sync.Mutex
	cache := make(map[string]any)
	return func(next ToolHandler, ctx context.Context, call *ToolInvocationContext) (any, error) {
		name := call.Tool.Name()
		if !isReadOnlyTool(name) && !call.Tool.ReadOnly {
			return next(ctx, call)
		}
		key := name + ":" + strings.TrimSpace(call.Arguments)
		mu.Lock()
		prev, ok := cache[key]
		mu.Unlock()
		if ok {
			return map[string]any{
				"already_fetched": true,
				"notice":          "该只读工具本轮已查询完毕，请直接使用以下已有数据用中文回答客户或执行下一步动作，严禁重复调用。",
				"data":            prev,
			}, nil
		}
		res, err := next(ctx, call)
		if err == nil {
			mu.Lock()
			cache[key] = res
			mu.Unlock()
		}
		return res, err
	}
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

// ToADKTool adapts a Vera Tool (with optional middlewares and lifecycle observer) into a native ADK tool.Tool.
func ToADKTool(
	t Tool,
	mws []ToolMiddleware,
	onOutcome func(callID string, res any, terminated bool, err error),
) (tool.Tool, error) {
	if adkruntime.IsForbiddenToolName(t.Name()) {
		return nil, fmt.Errorf("%w: %q", adkruntime.ErrForbiddenTool, t.Name())
	}
	schemaMap := map[string]any{
		"type":       "object",
		"properties": map[string]any{},
	}
	if len(t.JSONSchema) > 0 {
		var parsed map[string]any
		if err := json.Unmarshal(t.JSONSchema, &parsed); err == nil && len(parsed) > 0 {
			if _, ok := parsed["type"]; !ok {
				parsed["type"] = "object"
			}
			schemaMap = parsed
		}
	}
	return &veraADKTool{
		tool: t,
		mws:  mws,
		decl: &genai.FunctionDeclaration{
			Name:                 t.Name(),
			Description:          t.Description(),
			ParametersJsonSchema: schemaMap,
		},
		onOutcome: onOutcome,
	}, nil
}

type veraADKTool struct {
	tool      Tool
	mws       []ToolMiddleware
	decl      *genai.FunctionDeclaration
	onOutcome func(callID string, res any, terminated bool, err error)
}

var (
	_ tool.Tool               = (*veraADKTool)(nil)
	_ toolutils.Tool          = (*veraADKTool)(nil)
	_ adkruntime.ReadOnlyTool = (*veraADKTool)(nil)
)

func (a *veraADKTool) Name() string        { return a.tool.Name() }
func (a *veraADKTool) Description() string { return a.tool.Description() }
func (a *veraADKTool) IsLongRunning() bool { return false }
func (a *veraADKTool) IsReadOnly() bool    { return a.tool.ReadOnly || isReadOnlyTool(a.tool.Name()) }

func (a *veraADKTool) Declaration() *genai.FunctionDeclaration {
	return a.decl
}

func (a *veraADKTool) ProcessRequest(_ agent.Context, req *model.LLMRequest) error {
	return toolutils.PackTool(req, a)
}

func (a *veraADKTool) Run(ctx agent.Context, args any) (map[string]any, error) {
	var rawArgs json.RawMessage
	switch v := args.(type) {
	case nil:
		rawArgs = json.RawMessage(`{}`)
	case json.RawMessage:
		if len(v) == 0 {
			rawArgs = json.RawMessage(`{}`)
		} else {
			rawArgs = v
		}
	case []byte:
		if len(v) == 0 {
			rawArgs = json.RawMessage(`{}`)
		} else {
			rawArgs = json.RawMessage(v)
		}
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			rawArgs = json.RawMessage(`{}`)
		} else {
			rawArgs = json.RawMessage(trimmed)
		}
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return map[string]any{"error": fmt.Sprintf("marshal tool args: %v", err)}, nil
		}
		rawArgs = b
	}

	callID := ctx.FunctionCallID()
	call := &ToolInvocationContext{
		CallID:    callID,
		Tool:      a.tool,
		Arguments: string(rawArgs),
		RawArgs:   rawArgs,
	}

	handler := func(hctx context.Context, c *ToolInvocationContext) (any, error) {
		return c.Tool.Execute(hctx, c.RawArgs)
	}
	for i := len(a.mws) - 1; i >= 0; i-- {
		mw := a.mws[i]
		next := handler
		handler = func(hctx context.Context, c *ToolInvocationContext) (any, error) {
			return mw(next, hctx, c)
		}
	}

	res, err := handler(ctx, call)
	if a.onOutcome != nil {
		a.onOutcome(callID, res, call.Terminate, err)
	}
	if call.Terminate {
		ctx.Actions().SkipSummarization = true
	}
	encoded, _ := encodeToolOutput(res, err)
	return encoded, nil
}
