package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/felinics/twilight/sdk"
)

const maxToolIterations = 5

func (e *Engine) executeWithModel(
	ctx context.Context,
	input RunInput,
	modelName, threadID, runID, msgID string,
	yield func(AGUIEvent, error) bool,
) (fullText, reasoningText string, toolSteps []map[string]any, promptTokens, completionTokens, toolCalls int, err error) {
	instructions := defaultSystemInstructions
	if strings.TrimSpace(input.Instructions) != "" {
		instructions = defaultSystemInstructions + "\n\n[Workspace / Experiment Instructions]\n" + strings.TrimSpace(input.Instructions)
	}
	instructions += "\n" + formatCurrentDateContext(time.Now())
	if input.BuyerExternalID != "" {
		instructions += fmt.Sprintf("\nCurrent verified Visitor external_id: %s", input.BuyerExternalID)
	}

	toolByName, toolDefs := e.resolveTurnTools(input)

	allMWs := make([]ToolMiddleware, 0, len(e.toolMWs)+len(input.ToolMiddlewares)+1)
	allMWs = append(allMWs, perTurnReadToolDedupMiddleware())
	allMWs = append(allMWs, e.toolMWs...)
	allMWs = append(allMWs, input.ToolMiddlewares...)

	historyMsgs, histErr := LoadConversationHistory(ctx, e.convSvc, input.WorkspaceID, input.ConversationID)
	if histErr != nil {
		return "", "", nil, 0, 0, 0, histErr
	}

	allCtxProvs := make([]ContextProvider, 0, len(e.ctxProvs)+len(input.ContextProviders))
	allCtxProvs = append(allCtxProvs, e.ctxProvs...)
	allCtxProvs = append(allCtxProvs, input.ContextProviders...)

	messages := make([]sdk.Message, 0, len(historyMsgs)+len(allCtxProvs)+2)
	messages = append(messages, historyMsgs...)
	for _, cp := range allCtxProvs {
		if cp == nil {
			continue
		}
		block, cpErr := cp(ctx, input.UserMessage)
		if cpErr != nil {
			return "", "", nil, 0, 0, 0, fmt.Errorf("context provider: %w", cpErr)
		}
		if strings.TrimSpace(block) != "" {
			messages = append(messages, sdk.SystemMessage(block))
		}
	}
	messages = append(messages, sdk.UserMessage(input.UserMessage))

	model := e.router.ChatModel(modelName)
	var sb strings.Builder
	var rsb strings.Builder
	startedText := false

	for step := range maxToolIterations {
		stepCtx, stepCancel := context.WithCancel(ctx)
		genCtx, genSpan := telemetry.StartChildObservation(stepCtx, fmt.Sprintf("llm-step-%d", step+1), "generation", input.UserMessage, modelName)
		reqCtx := sdk.WithClientRequestID(genCtx, fmt.Sprintf("%s-step-%d", runID, step+1))
		stream, streamErr := model.Stream(reqCtx, sdk.Request{
			System:   instructions,
			Messages: messages,
			Tools:    toolDefs,
		})
		if streamErr != nil {
			stepCancel()
			telemetry.FinishChildObservation(genSpan, "", streamErr)
			return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, streamErr
		}

		var stepErr error
		aborted := false
		for part := range stream.Parts {
			if aborted {
				continue
			}
			switch p := part.(type) {
			case *sdk.ReasoningDeltaPart:
				if p.Text == "" {
					continue
				}
				rsb.WriteString(p.Text)
				if !yield(AGUIEvent{
					Type:      "CUSTOM",
					ThreadID:  threadID,
					RunID:     runID,
					Name:      "REASONING_DELTA",
					Delta:     p.Text,
					Timestamp: time.Now().UnixMilli(),
				}, nil) {
					aborted = true
					stepCancel()
				}
			case *sdk.TextDeltaPart:
				if p.Text == "" || strings.Contains(p.Text, "<｜DSML｜") || strings.Contains(p.Text, "</｜DSML｜") {
					continue
				}
				if !startedText {
					startedText = true
					if !yield(AGUIEvent{
						Type:      "TEXT_MESSAGE_START",
						ThreadID:  threadID,
						RunID:     runID,
						MessageID: msgID,
						Role:      "assistant",
						Timestamp: time.Now().UnixMilli(),
					}, nil) {
						aborted = true
						stepCancel()
						continue
					}
				}
				sb.WriteString(p.Text)
				if !yield(AGUIEvent{
					Type:      "TEXT_MESSAGE_CONTENT",
					ThreadID:  threadID,
					RunID:     runID,
					MessageID: msgID,
					Delta:     p.Text,
					Timestamp: time.Now().UnixMilli(),
				}, nil) {
					aborted = true
					stepCancel()
				}
			case *sdk.ErrorPart:
				if p.Error != nil {
					stepErr = p.Error
				}
			}
		}

		res, resErr := stream.Result()
		stepCancel()
		if aborted {
			telemetry.FinishChildObservation(genSpan, sb.String(), nil)
			return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
		}
		if stepErr == nil && resErr != nil {
			stepErr = resErr
		}
		if stepErr != nil {
			telemetry.FinishChildObservation(genSpan, sb.String(), stepErr)
			return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, stepErr
		}
		if res != nil {
			promptTokens += res.Usage.InputTokens
			completionTokens += res.Usage.OutputTokens
			telemetry.FinishChildObservation(genSpan, res.Text, nil)
		} else {
			telemetry.FinishChildObservation(genSpan, "", nil)
		}

		if res == nil || len(res.ToolCalls) == 0 {
			break
		}

		// Replay assistant step verbatim (including reasoning blocks and opaque ProviderMetadata)
		// before appending tool results.
		messages = append(messages, buildAssistantStepMessage(res))

		toolResults := make([]sdk.ToolResultPart, 0, len(res.ToolCalls))
		terminated := false

		for _, tc := range res.ToolCalls {
			toolCalls++
			callStart := time.Now()
			rawArgsText := tc.Input.String()
			target := extractToolTarget(rawArgsText)
			stepRecord := map[string]any{
				"call_id": tc.ToolCallID,
				"name":    tc.ToolName,
				"status":  "running",
			}
			if target != "" {
				stepRecord["target"] = target
			}
			if tc.ToolName == "load_skill" {
				stepRecord["internal"] = true
			}
			stepIdx := len(toolSteps)
			toolSteps = append(toolSteps, stepRecord)

			var startVal map[string]any
			if target != "" {
				startVal = map[string]any{"target": target}
			}
			if !yield(AGUIEvent{
				Type:         "TOOL_CALL_START",
				ThreadID:     threadID,
				RunID:        runID,
				ToolCallID:   tc.ToolCallID,
				ToolCallName: tc.ToolName,
				Value:        startVal,
				Timestamp:    time.Now().UnixMilli(),
			}, nil) {
				return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
			}

			toolCtx, toolSpan := telemetry.StartChildObservation(ctx, "tool:"+tc.ToolName, "tool", rawArgsText, "")
			resVal, callTerminated, toolErr := executeToolWithMiddlewares(toolCtx, tc, toolByName, allMWs)
			telemetry.FinishChildObservation(toolSpan, fmt.Sprint(resVal), toolErr)

			toolSteps[stepIdx]["status"] = "done"
			toolSteps[stepIdx]["duration_ms"] = time.Since(callStart).Milliseconds()
			summary, isDedup := summarizeToolResult(tc.ToolName, target, resVal, toolErr)
			if isDedup {
				toolSteps[stepIdx]["dedup"] = true
			}
			var endVal map[string]any
			if summary != "" {
				toolSteps[stepIdx]["summary"] = summary
				endVal = map[string]any{"summary": summary}
			}

			if !yield(AGUIEvent{
				Type:       "TOOL_CALL_END",
				ThreadID:   threadID,
				RunID:      runID,
				ToolCallID: tc.ToolCallID,
				Value:      endVal,
				Timestamp:  time.Now().UnixMilli(),
			}, nil) {
				return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
			}

			out, isErr := encodeToolOutput(resVal, toolErr)
			toolResults = append(toolResults, sdk.ToolResultPart{
				ToolCallID: tc.ToolCallID,
				ToolName:   tc.ToolName,
				Result:     out,
				IsError:    isErr,
			})
			if callTerminated {
				terminated = true
				break
			}
		}

		if terminated {
			break
		}
		messages = append(messages, sdk.ToolMessage(toolResults...))
	}

	if startedText {
		_ = yield(AGUIEvent{
			Type:      "TEXT_MESSAGE_END",
			ThreadID:  threadID,
			RunID:     runID,
			MessageID: msgID,
			Timestamp: time.Now().UnixMilli(),
		}, nil)
	}

	return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
}

func (e *Engine) resolveTurnTools(input RunInput) (map[string]Tool, []sdk.ToolDefinition) {
	rawTools := make([]Tool, 0, len(e.baseTools)+len(input.Tools))
	rawTools = append(rawTools, e.baseTools...)
	rawTools = append(rawTools, input.Tools...)

	active := rawTools
	if len(input.AllowedTools) > 0 {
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
		active = filtered
	}

	byName := make(map[string]Tool, len(active))
	defs := make([]sdk.ToolDefinition, 0, len(active))
	for _, t := range active {
		byName[t.Name()] = t
		defs = append(defs, t.Definition)
	}
	return byName, defs
}

func buildAssistantStepMessage(res *sdk.ModelResult) sdk.Message {
	parts := make([]sdk.MessagePart, 0, len(res.ReasoningParts)+1+len(res.ToolCalls))
	for _, rp := range res.ReasoningParts {
		parts = append(parts, rp)
	}
	if res.Text != "" {
		parts = append(parts, sdk.TextPart{
			Text:             res.Text,
			ProviderMetadata: res.TextProviderMetadata,
		})
	}
	for _, tc := range res.ToolCalls {
		parts = append(parts, sdk.ToolCallPart{
			ToolCallID:       tc.ToolCallID,
			ToolName:         tc.ToolName,
			Input:            replayArguments(tc.Input),
			ProviderMetadata: tc.ProviderMetadata,
		})
	}
	return sdk.Message{
		Role:    sdk.MessageRoleAssistant,
		Content: parts,
	}
}

// replayArguments normalizes malformed non-JSON tool call arguments to an empty JSON object
// before replaying history so OpenAI-compatible backends do not reject subsequent turns with HTTP 400.
func replayArguments(input sdk.ToolArguments) sdk.ToolArguments {
	if input.Valid() {
		return input
	}
	return sdk.ToolArguments{JSON: json.RawMessage(`{}`)}
}

func executeToolWithMiddlewares(
	ctx context.Context,
	tc sdk.ToolCall,
	toolByName map[string]Tool,
	mws []ToolMiddleware,
) (any, bool, error) {
	t, ok := toolByName[tc.ToolName]
	if !ok {
		return nil, false, fmt.Errorf("unknown tool %q", tc.ToolName)
	}
	if !tc.Input.Valid() {
		return nil, false, fmt.Errorf("invalid JSON arguments for tool %q", tc.ToolName)
	}

	call := &ToolInvocationContext{
		CallID:    tc.ToolCallID,
		Tool:      t,
		Arguments: tc.Input.String(),
		RawArgs:   tc.Input,
	}

	handler := func(hctx context.Context, c *ToolInvocationContext) (any, error) {
		return c.Tool.Execute(hctx, c.RawArgs)
	}
	for i := len(mws) - 1; i >= 0; i-- {
		mw := mws[i]
		next := handler
		handler = func(hctx context.Context, c *ToolInvocationContext) (any, error) {
			return mw(next, hctx, c)
		}
	}

	res, err := handler(ctx, call)
	return res, call.Terminate, err
}

// streamAndCollect executes a single streaming model call and returns the assembled ModelResult
// without wrapping Twilight's stream assembler twice.
func streamAndCollect(ctx context.Context, model *sdk.Model, req sdk.Request) (*sdk.ModelResult, error) {
	stream, err := model.Stream(ctx, req)
	if err != nil {
		return nil, err
	}
	for range stream.Parts {
	}
	return stream.Result()
}
