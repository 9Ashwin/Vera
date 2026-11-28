package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/felinics/twilight/sdk"
)

const (
	maxToolOutputRunes = 4000
	maxToolErrorRunes  = 600
)

// Tool represents a typed callable tool exposed to the LLM through Twilight's sdk.ToolDefinition.
type Tool struct {
	Definition sdk.ToolDefinition
	Execute    func(ctx context.Context, args sdk.ToolArguments) (any, error)
}

// Name returns the tool's identifier.
func (t Tool) Name() string {
	return t.Definition.Name
}

// MustNewTool constructs a strongly-typed Tool whose JSON Schema is derived from T.
func MustNewTool[T any, R any](name, description string, fn func(context.Context, T) (R, error)) Tool {
	def, err := sdk.NewToolDefinition[T](name, description)
	if err != nil {
		panic(fmt.Sprintf("assistant: invalid tool definition %q: %v", name, err))
	}
	return Tool{
		Definition: def,
		Execute: func(ctx context.Context, args sdk.ToolArguments) (any, error) {
			var in T
			if err := args.Unmarshal(&in); err != nil {
				return nil, fmt.Errorf("invalid arguments for tool %s: %w", name, err)
			}
			return fn(ctx, in)
		},
	}
}

// ToolInvocationContext carries per-call metadata through the ToolMiddleware chain.
// Setting Terminate=true halts the agent tool loop immediately without an extra LLM round-trip.
type ToolInvocationContext struct {
	CallID    string
	Tool      Tool
	Arguments string
	RawArgs   sdk.ToolArguments
	Terminate bool
}

// ToolHandler executes a single tool invocation.
type ToolHandler func(ctx context.Context, call *ToolInvocationContext) (any, error)

// ToolMiddleware intercepts tool calls for deduplication, guardrails, approval pauses, or handoff termination.
type ToolMiddleware func(next ToolHandler, ctx context.Context, call *ToolInvocationContext) (any, error)

// ContextProvider dynamically injects a system context block (e.g. RAG policies, SOP skills, visitor memory)
// before the model starts a turn. Returning an empty string omits the block.
type ContextProvider func(ctx context.Context, userQuery string) (string, error)

func isReadOnlyTool(name string) bool {
	return name == "query_order" || name == "query_shipping" || name == "load_skill"
}

// perTurnReadToolDedupMiddleware prevents models from looping on identical read-only tool calls in a single turn.
// The cache is guarded by a mutex so read-only tool batches can safely execute concurrently.
func perTurnReadToolDedupMiddleware() ToolMiddleware {
	var mu sync.Mutex
	cache := make(map[string]any)
	return func(next ToolHandler, ctx context.Context, call *ToolInvocationContext) (any, error) {
		name := call.Tool.Name()
		if !isReadOnlyTool(name) {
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

func encodeToolOutput(res any, toolErr error) (sdk.ToolOutput, bool) {
	if toolErr != nil {
		msg := truncateToolText(toolErr.Error(), maxToolErrorRunes)
		out, err := sdk.JSONOutput(map[string]any{"error": msg})
		if err != nil {
			return sdk.TextOutput(msg), true
		}
		return out, true
	}
	if s, ok := res.(string); ok {
		return sdk.TextOutput(truncateToolText(s, maxToolOutputRunes)), false
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return sdk.TextOutput(truncateToolText(fmt.Sprint(res), maxToolOutputRunes)), false
	}
	if len([]rune(string(raw))) > maxToolOutputRunes {
		return sdk.TextOutput(truncateToolText(string(raw), maxToolOutputRunes)), false
	}
	out, err := sdk.JSONOutput(res)
	if err != nil {
		return sdk.TextOutput(truncateToolText(string(raw), maxToolOutputRunes)), false
	}
	return out, false
}

// truncateToolText caps oversized tool outputs and error strings while preserving both
// head and tail context so external HTTP APIs cannot overflow the model context window.
func truncateToolText(s string, maxRunes int) string {
	r := []rune(s)
	if maxRunes <= 0 || len(r) <= maxRunes {
		return s
	}
	head := maxRunes * 3 / 4
	tail := maxRunes - head
	return fmt.Sprintf("%s\n...[truncated: original %d chars]...\n%s", string(r[:head]), len(r), string(r[len(r)-tail:]))
}
