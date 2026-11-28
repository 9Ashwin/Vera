package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/felinics/twilight/sdk"
)

const (
	maxToolIterations     = 5
	maxStepRetryAttempts  = 1
	maxRetryAfterCap      = 2 * time.Second
	defaultRetryBaseDelay = 250 * time.Millisecond
)

// ErrEmptyModelResponse indicates the model finished normally with neither text nor tool calls.
var ErrEmptyModelResponse = errors.New("assistant: model returned empty response")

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
	terminated := false

	hasFallback := e.router.FallbackModel() != "" && modelName != e.router.FallbackModel()
	for step := range maxToolIterations {
		res, stepAborted, stepErr := e.streamModelStepWithRetry(
			ctx, model, modelName, runID, threadID, msgID, step, hasFallback,
			sdk.Request{System: instructions, Messages: messages, Tools: toolDefs},
			input.UserMessage, &sb, &rsb, &startedText, yield,
		)
		if stepAborted {
			return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
		}
		if stepErr != nil {
			return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, stepErr
		}
		if res != nil {
			promptTokens += res.Usage.InputTokens
			completionTokens += res.Usage.OutputTokens
		}

		if res == nil || len(res.ToolCalls) == 0 {
			break
		}

		// Replay assistant step verbatim (including reasoning blocks and opaque ProviderMetadata)
		// before appending tool results.
		messages = append(messages, buildAssistantStepMessage(res))

		var toolResults []sdk.ToolResultPart
		var abortedByYield bool
		if len(res.ToolCalls) > 1 && allReadOnlyToolCalls(res.ToolCalls) {
			toolResults, abortedByYield = executeReadOnlyToolBatch(ctx, res.ToolCalls, toolByName, allMWs, threadID, runID, &toolSteps, &toolCalls, yield)
		} else {
			toolResults, terminated, abortedByYield = executeSequentialToolBatch(ctx, res.ToolCalls, toolByName, allMWs, threadID, runID, &toolSteps, &toolCalls, yield)
		}
		if abortedByYield {
			return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
		}
		if terminated {
			break
		}
		messages = append(messages, sdk.ToolMessage(toolResults...))
	}

	if !terminated && strings.TrimSpace(sb.String()) == "" && toolCalls == 0 {
		return "", rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, ErrEmptyModelResponse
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

func (e *Engine) streamModelStepWithRetry(
	ctx context.Context,
	model *sdk.Model,
	modelName, runID, threadID, msgID string,
	step int,
	hasFallback bool,
	req sdk.Request,
	userInput string,
	sb, rsb *strings.Builder,
	startedText *bool,
	yield func(AGUIEvent, error) bool,
) (*sdk.ModelResult, bool, error) {
	baseDelay := e.retryBaseDelay
	if baseDelay <= 0 {
		baseDelay = defaultRetryBaseDelay
	}

	for attempt := 0; ; attempt++ {
		hadTextBefore := *startedText
		stepCtx, stepCancel := context.WithCancel(ctx)
		genCtx, genSpan := telemetry.StartChildObservation(stepCtx, fmt.Sprintf("llm-step-%d", step+1), "generation", userInput, modelName)
		reqID := fmt.Sprintf("%s-step-%d", runID, step+1)
		if attempt > 0 {
			reqID = fmt.Sprintf("%s-step-%d-r%d", runID, step+1, attempt)
		}
		reqCtx := sdk.WithClientRequestID(genCtx, reqID)

		stream, streamErr := model.Stream(reqCtx, req)
		if streamErr != nil {
			stepCancel()
			telemetry.FinishChildObservation(genSpan, "", streamErr)
			if attempt < maxStepRetryAttempts && !hadTextBefore {
				if delay, ok := classifyTransientModelError(streamErr, baseDelay, hasFallback); ok {
					slog.WarnContext(ctx, "assistant model call failed transiently, retrying",
						"run_id", runID, "step", step+1, "attempt", attempt+1, "model", modelName, "delay_ms", delay.Milliseconds(), "error", streamErr)
					if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
						return nil, false, sleepErr
					}
					continue
				}
			}
			return nil, false, streamErr
		}

		var stepErr error
		aborted := false
		loopHalted := false
		sentinel := newTextLoopSentinel()

		for part := range stream.Parts {
			if aborted || loopHalted {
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
				if sentinel.Observe(p.Text) {
					slog.WarnContext(ctx, "assistant text repetition loop detected, halting stream",
						"run_id", runID, "step", step+1, "model", modelName)
					loopHalted = true
					stepCancel()
					continue
				}
				if !*startedText {
					*startedText = true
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
			return nil, true, nil
		}
		if loopHalted {
			telemetry.FinishChildObservation(genSpan, sb.String(), nil)
			return &sdk.ModelResult{Text: sb.String(), FinishReason: sdk.FinishReasonStop}, false, nil
		}
		if stepErr == nil && resErr != nil {
			stepErr = resErr
		}
		if stepErr != nil {
			telemetry.FinishChildObservation(genSpan, sb.String(), stepErr)
			if attempt < maxStepRetryAttempts && !*startedText {
				if delay, ok := classifyTransientModelError(stepErr, baseDelay, hasFallback); ok {
					slog.WarnContext(ctx, "assistant stream failed transiently before text, retrying",
						"run_id", runID, "step", step+1, "attempt", attempt+1, "model", modelName, "delay_ms", delay.Milliseconds(), "error", stepErr)
					if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
						return nil, false, sleepErr
					}
					continue
				}
			}
			return nil, false, stepErr
		}
		if res != nil {
			telemetry.FinishChildObservation(genSpan, res.Text, nil)
		} else {
			telemetry.FinishChildObservation(genSpan, "", nil)
		}
		return res, false, nil
	}
}

func classifyTransientModelError(err error, baseDelay time.Duration, hasFallback bool) (time.Duration, bool) {
	if err == nil || errors.Is(err, context.Canceled) {
		return 0, false
	}
	if apiErr, ok := errors.AsType[*sdk.APIError](err); ok {
		kind := sdk.KindOf(err)
		switch kind {
		case sdk.KindAuthentication, sdk.KindPermissionDenied, sdk.KindQuotaExhausted:
			return 0, false
		case sdk.KindRateLimited:
			return pickRetryDelay(apiErr, baseDelay), true
		case sdk.KindServerError:
			// When a fallback model is configured, fail over immediately on 5xx instead of waiting on a degraded primary.
			if hasFallback {
				return 0, false
			}
			return pickRetryDelay(apiErr, baseDelay), true
		}
		if apiErr.StatusCode == 429 {
			return pickRetryDelay(apiErr, baseDelay), true
		}
		if apiErr.StatusCode >= 500 && !hasFallback {
			return pickRetryDelay(apiErr, baseDelay), true
		}
		return 0, false
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return baseDelay, true
	}
	return 0, false
}

func pickRetryDelay(apiErr *sdk.APIError, baseDelay time.Duration) time.Duration {
	if apiErr != nil {
		if d, ok := apiErr.RetryAfter(); ok && d > 0 {
			return min(d, maxRetryAfterCap)
		}
	}
	return baseDelay
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func allReadOnlyToolCalls(calls []sdk.ToolCall) bool {
	for _, tc := range calls {
		if !isReadOnlyTool(tc.ToolName) {
			return false
		}
	}
	return true
}

func executeSequentialToolBatch(
	ctx context.Context,
	calls []sdk.ToolCall,
	toolByName map[string]Tool,
	allMWs []ToolMiddleware,
	threadID, runID string,
	toolSteps *[]map[string]any,
	toolCalls *int,
	yield func(AGUIEvent, error) bool,
) ([]sdk.ToolResultPart, bool, bool) {
	toolResults := make([]sdk.ToolResultPart, 0, len(calls))
	for _, tc := range calls {
		*toolCalls++
		callStart := time.Now()
		rawArgsText := tc.Input.String()
		target := extractToolTarget(rawArgsText)
		stepIdx := appendRunningToolStep(toolSteps, tc, target)

		if !yieldToolStart(tc, target, threadID, runID, yield) {
			return nil, false, true
		}

		toolCtx, toolSpan := telemetry.StartChildObservation(ctx, "tool:"+tc.ToolName, "tool", rawArgsText, "")
		resVal, callTerminated, toolErr := executeToolWithMiddlewares(toolCtx, tc, toolByName, allMWs)
		telemetry.FinishChildObservation(toolSpan, fmt.Sprint(resVal), toolErr)

		endVal := finalizeToolStep((*toolSteps)[stepIdx], tc.ToolName, target, callStart, resVal, toolErr)
		if !yieldToolEnd(tc.ToolCallID, endVal, threadID, runID, yield) {
			return nil, false, true
		}

		out, isErr := encodeToolOutput(resVal, toolErr)
		toolResults = append(toolResults, sdk.ToolResultPart{
			ToolCallID: tc.ToolCallID,
			ToolName:   tc.ToolName,
			Result:     out,
			IsError:    isErr,
		})
		if callTerminated {
			return toolResults, true, false
		}
	}
	return toolResults, false, false
}

// executeReadOnlyToolBatch runs independent read-only tool calls concurrently while preserving
// deterministic SSE event ordering and original ToolCall result ordering.
func executeReadOnlyToolBatch(
	ctx context.Context,
	calls []sdk.ToolCall,
	toolByName map[string]Tool,
	allMWs []ToolMiddleware,
	threadID, runID string,
	toolSteps *[]map[string]any,
	toolCalls *int,
	yield func(AGUIEvent, error) bool,
) ([]sdk.ToolResultPart, bool) {
	type bufferedCustom struct {
		name  string
		value map[string]any
	}
	type batchOutcome struct {
		stepIdx   int
		target    string
		callStart time.Time
		resVal    any
		toolErr   error
		cards     []map[string]any
		customs   []bufferedCustom
	}

	outcomes := make([]batchOutcome, len(calls))
	for i, tc := range calls {
		*toolCalls++
		target := extractToolTarget(tc.Input.String())
		stepIdx := appendRunningToolStep(toolSteps, tc, target)
		outcomes[i] = batchOutcome{
			stepIdx:   stepIdx,
			target:    target,
			callStart: time.Now(),
		}
		if !yieldToolStart(tc, target, threadID, runID, yield) {
			return nil, true
		}
	}

	parentTC, hasParentTC := TurnContextFrom(ctx)
	var wg sync.WaitGroup
	for i, tc := range calls {
		wg.Go(func() {
			callCtx := ctx
			if hasParentTC {
				localTC := parentTC
				localTC.RecordCard = func(card map[string]any) {
					outcomes[i].cards = append(outcomes[i].cards, card)
				}
				localTC.EmitCustom = func(name string, value map[string]any) {
					outcomes[i].customs = append(outcomes[i].customs, bufferedCustom{name: name, value: value})
				}
				callCtx = WithTurnContext(ctx, localTC)
			}
			toolCtx, toolSpan := telemetry.StartChildObservation(callCtx, "tool:"+tc.ToolName, "tool", tc.Input.String(), "")
			resVal, _, toolErr := executeToolWithMiddlewares(toolCtx, tc, toolByName, allMWs)
			telemetry.FinishChildObservation(toolSpan, fmt.Sprint(resVal), toolErr)
			outcomes[i].resVal = resVal
			outcomes[i].toolErr = toolErr
		})
	}
	wg.Wait()

	toolResults := make([]sdk.ToolResultPart, 0, len(calls))
	for i, tc := range calls {
		out := outcomes[i]
		if hasParentTC {
			if parentTC.RecordCard != nil {
				for _, card := range out.cards {
					parentTC.RecordCard(card)
				}
			}
			if parentTC.EmitCustom != nil {
				for _, ev := range out.customs {
					parentTC.EmitCustom(ev.name, ev.value)
				}
			}
		}

		endVal := finalizeToolStep((*toolSteps)[out.stepIdx], tc.ToolName, out.target, out.callStart, out.resVal, out.toolErr)
		if !yieldToolEnd(tc.ToolCallID, endVal, threadID, runID, yield) {
			return nil, true
		}

		encoded, isErr := encodeToolOutput(out.resVal, out.toolErr)
		toolResults = append(toolResults, sdk.ToolResultPart{
			ToolCallID: tc.ToolCallID,
			ToolName:   tc.ToolName,
			Result:     encoded,
			IsError:    isErr,
		})
	}
	return toolResults, false
}

func appendRunningToolStep(toolSteps *[]map[string]any, tc sdk.ToolCall, target string) int {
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
	idx := len(*toolSteps)
	*toolSteps = append(*toolSteps, stepRecord)
	return idx
}

func finalizeToolStep(stepRecord map[string]any, toolName, target string, callStart time.Time, resVal any, toolErr error) map[string]any {
	stepRecord["status"] = "done"
	stepRecord["duration_ms"] = time.Since(callStart).Milliseconds()
	summary, isDedup := summarizeToolResult(toolName, target, resVal, toolErr)
	if isDedup {
		stepRecord["dedup"] = true
	}
	if summary != "" {
		stepRecord["summary"] = summary
		return map[string]any{"summary": summary}
	}
	return nil
}

func yieldToolStart(tc sdk.ToolCall, target, threadID, runID string, yield func(AGUIEvent, error) bool) bool {
	var startVal map[string]any
	if target != "" {
		startVal = map[string]any{"target": target}
	}
	return yield(AGUIEvent{
		Type:         "TOOL_CALL_START",
		ThreadID:     threadID,
		RunID:        runID,
		ToolCallID:   tc.ToolCallID,
		ToolCallName: tc.ToolName,
		Value:        startVal,
		Timestamp:    time.Now().UnixMilli(),
	}, nil)
}

func yieldToolEnd(callID string, endVal map[string]any, threadID, runID string, yield func(AGUIEvent, error) bool) bool {
	return yield(AGUIEvent{
		Type:       "TOOL_CALL_END",
		ThreadID:   threadID,
		RunID:      runID,
		ToolCallID: callID,
		Value:      endVal,
		Timestamp:  time.Now().UnixMilli(),
	}, nil)
}

// textLoopSentinel detects degenerate repetition loops in streamed assistant text
// (e.g. a small model endlessly repeating the same phrase until max_tokens).
type textLoopSentinel struct {
	buf []rune
}

func newTextLoopSentinel() *textLoopSentinel {
	return &textLoopSentinel{buf: make([]rune, 0, 512)}
}

func (s *textLoopSentinel) Observe(delta string) bool {
	s.buf = append(s.buf, []rune(delta)...)
	const maxWindow = 512
	if len(s.buf) > maxWindow {
		s.buf = s.buf[len(s.buf)-maxWindow:]
	}
	const minPeriod = 12
	const maxPeriod = 64
	const minRepeats = 6

	n := len(s.buf)
	if n < minPeriod*minRepeats {
		return false
	}
	for period := minPeriod; period <= maxPeriod && period*minRepeats <= n; period++ {
		unit := string(s.buf[n-period:])
		if strings.TrimSpace(unit) == "" {
			continue
		}
		matched := 1
		for k := 2; k <= minRepeats; k++ {
			seg := string(s.buf[n-k*period : n-(k-1)*period])
			if seg != unit {
				break
			}
			matched++
		}
		if matched >= minRepeats {
			return true
		}
	}
	return false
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
