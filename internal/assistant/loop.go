package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/anthropicmodel"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

const (
	maxToolIterations     = 5
	maxStepRetryAttempts  = 1
	maxRetryAfterCap      = 2 * time.Second
	defaultRetryBaseDelay = 250 * time.Millisecond
)

// ErrEmptyModelResponse indicates the model finished normally with neither text nor tool calls.
var ErrEmptyModelResponse = errors.New("assistant: model returned empty response")

type toolCallMeta struct {
	stepIdx   int
	name      string
	target    string
	startedAt time.Time
}

func (e *Engine) executeWithModel(
	ctx context.Context,
	input RunInput,
	llm model.LLM,
	threadID, runID, msgID string,
	drainCustom func() bool,
	yield func(AGUIEvent, error) bool,
) (fullText, reasoningText string, toolSteps []map[string]any, promptTokens, completionTokens, toolCalls int, err error) {
	if llm == nil {
		return "", "", nil, 0, 0, 0, errors.New("assistant: model is nil")
	}

	instructions := defaultSystemInstructions
	if strings.TrimSpace(input.Instructions) != "" {
		instructions = defaultSystemInstructions + "\n\n[Workspace / Experiment Instructions]\n" + strings.TrimSpace(input.Instructions)
	}
	instructions += "\n" + formatCurrentDateContext(time.Now())
	if input.BuyerExternalID != "" {
		instructions += fmt.Sprintf("\nCurrent verified Visitor external_id: %s", input.BuyerExternalID)
	}

	historyContents, histErr := LoadConversationHistory(ctx, e.convSvc, input.WorkspaceID, input.ConversationID)
	if histErr != nil {
		return "", "", nil, 0, 0, 0, histErr
	}

	allCtxProvs := make([]ContextProvider, 0, len(e.ctxProvs)+len(input.ContextProviders))
	allCtxProvs = append(allCtxProvs, e.ctxProvs...)
	allCtxProvs = append(allCtxProvs, input.ContextProviders...)

	contextBlocks := make([]string, 0, len(allCtxProvs))
	for _, cp := range allCtxProvs {
		if cp == nil {
			continue
		}
		block, cpErr := cp(ctx, input.UserMessage)
		if cpErr != nil {
			return "", "", nil, 0, 0, 0, fmt.Errorf("context provider: %w", cpErr)
		}
		if trimmed := strings.TrimSpace(block); trimmed != "" {
			contextBlocks = append(contextBlocks, trimmed)
		}
	}
	if drainCustom != nil && !drainCustom() {
		return "", "", nil, 0, 0, 0, nil
	}

	// Track per-tool execution outcomes safely across concurrent ADK parallel tool goroutines.
	var (
		outcomeMu    sync.Mutex
		toolOutcomes = make(map[string]struct {
			res        any
			terminated bool
			err        error
		})
		terminated bool
	)

	allMWs := make([]ToolMiddleware, 0, len(e.toolMWs)+len(input.ToolMiddlewares))
	allMWs = append(allMWs, e.toolMWs...)
	allMWs = append(allMWs, input.ToolMiddlewares...)

	activeTools := e.resolveTurnTools(input)
	adkTools := make([]tool.Tool, 0, len(activeTools))
	for _, t := range activeTools {
		adapted, aErr := ToADKTool(t, allMWs, func(callID string, res any, term bool, tErr error) {
			outcomeMu.Lock()
			toolOutcomes[callID] = struct {
				res        any
				terminated bool
				err        error
			}{res: res, terminated: term, err: tErr}
			if term {
				terminated = true
			}
			outcomeMu.Unlock()
		})
		if aErr != nil {
			return "", "", nil, 0, 0, 0, aErr
		}
		adkTools = append(adkTools, adapted)
	}

	hasFallback := e.router != nil && e.router.FallbackModel() != nil && llm.Name() != e.router.FallbackModel().Name()
	baseDelay := e.retryBaseDelay
	if baseDelay <= 0 {
		baseDelay = defaultRetryBaseDelay
	}
	wrappedModel := &retryingADKModel{
		inner:       llm,
		baseDelay:   baseDelay,
		hasFallback: hasFallback,
		runID:       runID,
	}

	supportAgent, agErr := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Name:         "vera_support_agent",
		Description:  "Vera e-commerce customer support agent",
		Model:        wrappedModel,
		SystemPrompt: instructions,
		Tools:        adkTools,
		AllowedTools: input.AllowedTools,
	})
	if agErr != nil {
		return "", "", nil, 0, 0, 0, agErr
	}

	guardrailPlugin, gpErr := adkruntime.NewGuardrailPlugin(adkruntime.GuardrailConfig{
		Name:               "vera_turn_guardrail",
		MaxToolOutputChars: maxToolOutputRunes,
		Redact:             redact.Redact,
	})
	if gpErr != nil {
		return "", "", nil, 0, 0, 0, gpErr
	}

	isGemini := e.router != nil && e.router.ProviderKind() == adkruntime.ProviderGemini
	ctxPlugin, cpPluginErr := newContextInjectionPlugin(len(historyContents), contextBlocks, isGemini)
	if cpPluginErr != nil {
		return "", "", nil, 0, 0, 0, cpPluginErr
	}

	sessSvc := session.InMemoryService()
	userID := cmp.Or(strings.TrimSpace(input.BuyerExternalID), "visitor")
	sessResp, sErr := sessSvc.Create(ctx, &session.CreateRequest{
		AppName:   adkruntime.DefaultAppName,
		UserID:    userID,
		SessionID: runID,
	})
	if sErr != nil {
		return "", "", nil, 0, 0, 0, fmt.Errorf("assistant: create turn session: %w", sErr)
	}

	// Pre-seed projected PostgreSQL conversation history into the turn session.
	for i, content := range historyContents {
		if content == nil {
			continue
		}
		ev := session.NewEvent(ctx, fmt.Sprintf("hist-%d", i))
		ev.Content = content
		if content.Role == genai.RoleModel {
			ev.Author = supportAgent.Name()
		} else {
			ev.Author = "user"
		}
		if aErr := sessSvc.AppendEvent(ctx, sessResp.Session, ev); aErr != nil {
			return "", "", nil, 0, 0, 0, fmt.Errorf("assistant: seed history event: %w", aErr)
		}
	}

	adkRunner, rErr := runner.New(runner.Config{
		AppName:        adkruntime.DefaultAppName,
		Agent:          supportAgent,
		SessionService: sessSvc,
		PluginConfig: runner.PluginConfig{
			Plugins: []*plugin.Plugin{guardrailPlugin, ctxPlugin},
		},
	})
	if rErr != nil {
		return "", "", nil, 0, 0, 0, fmt.Errorf("assistant: create ADK runner: %w", rErr)
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	var (
		sb                 strings.Builder
		rsb                strings.Builder
		startedText        bool
		streamedTextInStep bool
		aborted            bool
		loopHalted         bool
		sentinel           = newTextLoopSentinel()
		activeCalls        = make(map[string]*toolCallMeta)
	)

	emitTextPart := func(p *genai.Part) bool {
		if p == nil || p.Text == "" {
			return true
		}
		if p.Thought {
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
				cancelRun()
				return false
			}
			return true
		}
		if strings.Contains(p.Text, "<｜DSML｜") || strings.Contains(p.Text, "</｜DSML｜") {
			return true
		}
		if sentinel.Observe(p.Text) {
			slog.WarnContext(ctx, "assistant text repetition loop detected, halting stream",
				"run_id", runID, "model", llm.Name())
			loopHalted = true
			cancelRun()
			return false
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
				cancelRun()
				return false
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
			cancelRun()
			return false
		}
		return true
	}

	var runErr error
	for ev, evErr := range adkRunner.Run(
		runCtx,
		userID,
		sessResp.Session.ID(),
		genai.NewContentFromText(input.UserMessage, genai.RoleUser),
		agent.RunConfig{
			StreamingMode: agent.StreamingModeSSE,
			MaxLLMCalls:   maxToolIterations,
		},
	) {
		if drainCustom != nil && !drainCustom() {
			aborted = true
			cancelRun()
			break
		}
		if evErr != nil {
			if loopHalted {
				break
			}
			if errors.Is(evErr, agent.ErrLLMCallsLimitExceeded) {
				// Graceful stop after max tool iterations, matching prior loop bound.
				break
			}
			runErr = evErr
			break
		}
		if ev == nil {
			continue
		}
		if ev.UsageMetadata != nil && !ev.Partial {
			promptTokens += int(ev.UsageMetadata.PromptTokenCount)
			completionTokens += int(ev.UsageMetadata.CandidatesTokenCount)
		}
		if ev.Content == nil {
			continue
		}

		if ev.Partial {
			for _, p := range ev.Content.Parts {
				if p == nil || p.Text == "" {
					continue
				}
				if !p.Thought {
					streamedTextInStep = true
				}
				if !emitTextPart(p) {
					break
				}
			}
			if aborted || loopHalted {
				break
			}
			continue
		}

		// Non-partial event: either final model step (text and/or function calls) or merged function responses.
		hasFuncCalls := false
		hasFuncResponses := false
		for _, p := range ev.Content.Parts {
			if p == nil {
				continue
			}
			if p.FunctionCall != nil {
				hasFuncCalls = true
			}
			if p.FunctionResponse != nil {
				hasFuncResponses = true
			}
		}

		if !hasFuncResponses && !streamedTextInStep {
			for _, p := range ev.Content.Parts {
				if p == nil || p.Text == "" {
					continue
				}
				if !emitTextPart(p) {
					break
				}
			}
			if aborted || loopHalted {
				break
			}
		}
		if !hasFuncResponses {
			streamedTextInStep = false
		}

		if hasFuncCalls {
			for _, p := range ev.Content.Parts {
				if p == nil || p.FunctionCall == nil {
					continue
				}
				fc := p.FunctionCall
				toolCalls++
				rawArgsBytes, _ := json.Marshal(fc.Args)
				target := extractToolTarget(string(rawArgsBytes))
				stepIdx := appendRunningToolStep(&toolSteps, fc.ID, fc.Name, target)
				activeCalls[fc.ID] = &toolCallMeta{
					stepIdx:   stepIdx,
					name:      fc.Name,
					target:    target,
					startedAt: time.Now(),
				}
				if !yieldToolStart(fc.ID, fc.Name, target, threadID, runID, yield) {
					aborted = true
					cancelRun()
					break
				}
			}
			if aborted {
				break
			}
		}

		if hasFuncResponses {
			for _, p := range ev.Content.Parts {
				if p == nil || p.FunctionResponse == nil {
					continue
				}
				fr := p.FunctionResponse
				meta := activeCalls[fr.ID]
				if meta == nil {
					stepIdx := appendRunningToolStep(&toolSteps, fr.ID, fr.Name, "")
					meta = &toolCallMeta{
						stepIdx:   stepIdx,
						name:      fr.Name,
						startedAt: time.Now(),
					}
				}
				outcomeMu.Lock()
				recorded, hasRec := toolOutcomes[fr.ID]
				outcomeMu.Unlock()

				var resVal any = fr.Response
				var toolErr error
				if hasRec {
					resVal = recorded.res
					toolErr = recorded.err
				}
				endVal := finalizeToolStep(toolSteps[meta.stepIdx], meta.name, meta.target, meta.startedAt, resVal, toolErr)
				if !yieldToolEnd(fr.ID, endVal, threadID, runID, yield) {
					aborted = true
					cancelRun()
					break
				}
			}
			if aborted {
				break
			}
		}
	}

	if drainCustom != nil {
		_ = drainCustom()
	}

	if aborted {
		return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, nil
	}
	if runErr != nil {
		return sb.String(), rsb.String(), compactToolSteps(toolSteps), promptTokens, completionTokens, toolCalls, runErr
	}

	outcomeMu.Lock()
	wasTerminated := terminated
	outcomeMu.Unlock()

	if !wasTerminated && !loopHalted && strings.TrimSpace(sb.String()) == "" && toolCalls == 0 {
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

// newContextInjectionPlugin splices evaluated Vera ContextProvider blocks (RAG policies, skills catalog,
// visitor memory, visitor activities) into each ADK LLMRequest right before the current user turn.
func newContextInjectionPlugin(historyLen int, contextBlocks []string, appendToSystemInstruction bool) (*plugin.Plugin, error) {
	return plugin.New(plugin.Config{
		Name: "vera_context_injection",
		BeforeModelCallback: func(_ agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
			if req == nil || len(contextBlocks) == 0 {
				return nil, nil
			}
			if appendToSystemInstruction {
				if req.Config == nil {
					req.Config = &genai.GenerateContentConfig{}
				}
				if req.Config.SystemInstruction == nil {
					req.Config.SystemInstruction = &genai.Content{Role: genai.RoleUser}
				}
				for _, block := range contextBlocks {
					req.Config.SystemInstruction.Parts = append(req.Config.SystemInstruction.Parts, genai.NewPartFromText(block))
				}
				return nil, nil
			}

			insertAt := min(max(historyLen, 0), len(req.Contents))
			ctxContents := make([]*genai.Content, 0, len(contextBlocks))
			for _, block := range contextBlocks {
				ctxContents = append(ctxContents, &genai.Content{
					Role:  "system",
					Parts: []*genai.Part{genai.NewPartFromText(block)},
				})
			}
			req.Contents = slices.Insert(req.Contents, insertAt, ctxContents...)
			return nil, nil
		},
	})
}

// retryingADKModel wraps an ADK model.LLM with single-attempt transient retry for HTTP 429 / timeouts
// before any output is streamed, while letting 5xx fail fast for ResilientRouter/Engine fallback.
type retryingADKModel struct {
	inner       model.LLM
	baseDelay   time.Duration
	hasFallback bool
	runID       string
}

func (m *retryingADKModel) Name() string {
	return m.inner.Name()
}

func (m *retryingADKModel) Capabilities() model.Capabilities {
	return m.inner.Capabilities()
}

func (m *retryingADKModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for attempt := 0; ; attempt++ {
			emittedAny := false
			var stepErr error
			for resp, err := range m.inner.GenerateContent(ctx, req, stream) {
				if err != nil {
					stepErr = err
					break
				}
				emittedAny = true
				if !yield(resp, nil) {
					return
				}
			}
			if stepErr == nil {
				return
			}
			if attempt < maxStepRetryAttempts && !emittedAny {
				if delay, ok := classifyTransientModelError(ctx, stepErr, m.baseDelay, m.hasFallback); ok {
					slog.WarnContext(ctx, "assistant model call failed transiently, retrying",
						"run_id", m.runID, "attempt", attempt+1, "model", m.inner.Name(), "delay_ms", delay.Milliseconds(), "error", stepErr)
					if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
						yield(nil, sleepErr)
						return
					}
					continue
				}
			}
			yield(nil, stepErr)
			return
		}
	}
}

func classifyTransientModelError(ctx context.Context, err error, baseDelay time.Duration, hasFallback bool) (time.Duration, bool) {
	if err == nil || errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return 0, false
	}
	if statusCode, ok := extractHTTPStatusCode(err); ok {
		switch {
		case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusBadRequest:
			return 0, false
		case statusCode == http.StatusTooManyRequests:
			return min(baseDelay, maxRetryAfterCap), true
		case statusCode >= 500 && statusCode <= 599:
			// When a fallback model is configured, fail over immediately on 5xx instead of waiting on a degraded primary.
			if hasFallback {
				return 0, false
			}
			return min(baseDelay, maxRetryAfterCap), true
		default:
			return 0, false
		}
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return min(baseDelay, maxRetryAfterCap), true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests") {
		return min(baseDelay, maxRetryAfterCap), true
	}
	if !hasFallback && (strings.Contains(msg, "503") || strings.Contains(msg, "502") || strings.Contains(msg, "500") || strings.Contains(msg, "overloaded")) {
		return min(baseDelay, maxRetryAfterCap), true
	}
	return 0, false
}

func isFailoverEligible(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrEmptyModelResponse) {
		return true
	}
	if statusCode, ok := extractHTTPStatusCode(err); ok {
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusBadRequest {
			return false
		}
	}
	return adkruntime.IsTransientModelError(ctx, err)
}

func extractHTTPStatusCode(err error) (int, bool) {
	if oaiErr, ok := errors.AsType[*openai.Error](err); ok && oaiErr != nil {
		return oaiErr.StatusCode, true
	}
	if antErr, ok := errors.AsType[*anthropicmodel.APIError](err); ok && antErr != nil {
		return antErr.StatusCode, true
	}
	if gErr, ok := errors.AsType[genai.APIError](err); ok && gErr.Code > 0 {
		return gErr.Code, true
	}
	if gErrPtr, ok := errors.AsType[*genai.APIError](err); ok && gErrPtr != nil && gErrPtr.Code > 0 {
		return gErrPtr.Code, true
	}
	return 0, false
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

func appendRunningToolStep(toolSteps *[]map[string]any, callID, toolName, target string) int {
	stepRecord := map[string]any{
		"call_id": callID,
		"name":    toolName,
		"status":  "running",
	}
	if target != "" {
		stepRecord["target"] = target
	}
	if toolName == "load_skill" {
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

func yieldToolStart(callID, toolName, target, threadID, runID string, yield func(AGUIEvent, error) bool) bool {
	var startVal map[string]any
	if target != "" {
		startVal = map[string]any{"target": target}
	}
	return yield(AGUIEvent{
		Type:         "TOOL_CALL_START",
		ThreadID:     threadID,
		RunID:        runID,
		ToolCallID:   callID,
		ToolCallName: toolName,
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

func (e *Engine) resolveTurnTools(input RunInput) []Tool {
	rawTools := make([]Tool, 0, len(e.baseTools)+len(input.Tools))
	rawTools = append(rawTools, e.baseTools...)
	rawTools = append(rawTools, input.Tools...)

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
