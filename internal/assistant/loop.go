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
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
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

type execResult struct {
	text             string
	reasoningText    string
	toolSteps        []map[string]any
	promptTokens     int
	completionTokens int
	toolCalls        int
	exhaustedIters   bool
	prematureRefund  bool
	blocked          bool
	sensitiveAction  string
	sensitiveHits    []string
}

func shouldBufferOutbound(policy TurnGuardPolicy) bool {
	if policy.PIIMaskingEnabled {
		return true
	}
	for _, r := range policy.SensitiveWords {
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if action == "" || action == "block" || action == "mask" {
			return true
		}
	}
	return false
}

func (e *Engine) executeWithModel(
	ctx context.Context,
	input RunInput,
	policy TurnGuardPolicy,
	llm model.LLM,
	threadID, runID, msgID string,
	drainCustom func() bool,
	yield func(AGUIEvent, error) bool,
) (execResult, error) {
	if llm == nil {
		return execResult{}, errors.New("assistant: model is nil")
	}

	instructions := defaultSystemInstructions
	if strings.TrimSpace(input.Instructions) != "" {
		instructions = defaultSystemInstructions + "\n\n[Workspace / Experiment Instructions]\n" + strings.TrimSpace(input.Instructions)
	}
	instructions += "\n" + formatCurrentDateContext(time.Now())
	if input.BuyerExternalID != "" {
		instructions += fmt.Sprintf("\nCurrent verified Visitor external_id: %s", input.BuyerExternalID)
	}

	historyContents, histErr := e.loadConversationHistoryWithCompaction(ctx, input)
	if histErr != nil {
		return execResult{}, histErr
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
			return execResult{}, fmt.Errorf("context provider: %w", cpErr)
		}
		if trimmed := strings.TrimSpace(block); trimmed != "" {
			contextBlocks = append(contextBlocks, trimmed)
		}
	}
	extraKB := strings.TrimSpace(input.ExtraKBContext)
	if extraKB == "" {
		extraKB = strings.TrimSpace(e.replayExtraKBContext)
	}
	if extraKB != "" {
		contextBlocks = append(contextBlocks, "[Candidate Official Knowledge Base Context]\n"+extraKB)
	}
	if drainCustom != nil && !drainCustom() {
		return execResult{}, nil
	}

	activeTools := e.resolveTurnTools(input)
	adkTools := make([]tool.Tool, 0, len(activeTools))
	for _, t := range activeTools {
		adapted, aErr := ToADKTool(t)
		if aErr != nil {
			return execResult{}, aErr
		}
		adkTools = append(adkTools, adapted)
	}

	var skillSrc skill.Source
	if e.skillSourceFactory != nil && input.WorkspaceID != uuid.Nil {
		skillSrc = e.skillSourceFactory(input.WorkspaceID)
	}
	mergedSkillOverrides := e.replaySkillOverrides
	if len(input.SkillOverrides) > 0 {
		mergedSkillOverrides = input.SkillOverrides
	}
	if len(mergedSkillOverrides) > 0 {
		ovRecords := make(map[string]adkruntime.SkillRecord, len(mergedSkillOverrides))
		for slug, content := range mergedSkillOverrides {
			if strings.TrimSpace(content) == "" {
				continue
			}
			ovRecords[slug] = adkruntime.SkillRecord{
				Slug:    slug,
				Content: content,
				Enabled: true,
			}
		}
		skillSrc = adkruntime.NewOverlaySkillSource(skillSrc, ovRecords)
	}
	var wsAPITools []tool.Tool
	if e.wsAPIToolsProvider != nil && input.WorkspaceID != uuid.Nil {
		loadedTools, wErr := e.wsAPIToolsProvider(ctx, input.WorkspaceID)
		if wErr != nil {
			slog.WarnContext(ctx, "load workspace api tools failed",
				"workspace_id", input.WorkspaceID.String(), "error", wErr)
		} else {
			wsAPITools = loadedTools
		}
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
		Name:              "vera_support_agent",
		Description:       "Vera e-commerce customer support agent",
		Model:             wrappedModel,
		SystemPrompt:      instructions,
		Tools:             adkTools,
		AllowedTools:      input.AllowedTools,
		SkillSource:       skillSrc,
		WorkspaceAPITools: wsAPITools,
		EnableToolSearch:  len(wsAPITools) > 0,
		ApprovalGate:      e.approvalGate,
	})
	if agErr != nil {
		return execResult{}, agErr
	}

	var caps map[string]float64
	if policy.RefundCapCNY > 0 {
		caps = map[string]float64{"amount": policy.RefundCapCNY, "refund_amount": policy.RefundCapCNY}
	}
	guardrailPlugin, gpErr := adkruntime.NewGuardrailPlugin(adkruntime.GuardrailConfig{
		Name:                    "vera_turn_guardrail",
		SkipInputInjectionCheck: true,
		MaxToolOutputChars:      maxToolOutputRunes,
		Redact:                  redact.Redact,
		EnableToolSpotlighting:  true,
		ReadOnlyTools:           map[string]bool{"query_product_catalog": true},
		MaxNumericParamCaps:     caps,
		OnIndirectInjectionDetected: func(cbCtx agent.Context, toolName, snippet string) {
			maskedSnippet := MaskCustomerPII(snippet)
			e.recordGuardAudit(cbCtx, input, "guardrail.indirect_injection_detected", map[string]any{
				"tool_name": toolName,
				"snippet":   maskedSnippet,
			})
		},
	})
	if gpErr != nil {
		return execResult{}, gpErr
	}

	isGemini := e.router != nil && e.router.ProviderKind() == adkruntime.ProviderGemini
	ctxPlugin, cpPluginErr := newContextInjectionPlugin(len(historyContents), contextBlocks, isGemini)
	if cpPluginErr != nil {
		return execResult{}, cpPluginErr
	}

	userID := cmp.Or(strings.TrimSpace(input.BuyerExternalID), "visitor")
	sessSvc, turnSess, sErr := adkruntime.NewProjectedTurnSession(
		ctx,
		adkruntime.DefaultAppName,
		userID,
		runID,
		supportAgent.Name(),
		historyContents,
	)
	if sErr != nil {
		return execResult{}, sErr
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
		return execResult{}, fmt.Errorf("assistant: create ADK runner: %w", rErr)
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	bufferOutbound := shouldBufferOutbound(policy)
	var (
		sb                      strings.Builder
		rsb                     strings.Builder
		toolSteps               []map[string]any
		promptTokens            int
		completionTokens        int
		toolCalls               int
		startedText             bool
		streamedTextInStep      bool
		aborted                 bool
		terminated              bool
		exhaustedIters          bool
		prematureRefund         bool
		verifiedRefundCompleted bool
		activeCalls             = make(map[string]*toolCallMeta)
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
		candidate := sb.String() + p.Text
		if DetectPrematureRefundClaim(candidate, verifiedRefundCompleted) {
			prematureRefund = true
			cancelRun()
			return false
		}
		sb.WriteString(p.Text)
		if bufferOutbound {
			return true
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
		turnSess.ID(),
		genai.NewContentFromText(input.UserMessage, genai.RoleUser),
		agent.RunConfig{
			StreamingMode: agent.StreamingModeSSE,
			MaxLLMCalls:   maxToolIterations,
		},
	) {
		if aborted || prematureRefund {
			continue
		}
		if drainCustom != nil && !drainCustom() {
			aborted = true
			cancelRun()
			continue
		}
		if evErr != nil {
			if errors.Is(evErr, agent.ErrLLMCallsLimitExceeded) {
				exhaustedIters = true
				break
			}
			runErr = evErr
			break
		}
		if ev == nil {
			continue
		}
		if ev.Actions.SkipSummarization {
			terminated = true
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
			if aborted || prematureRefund {
				continue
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
			if aborted || prematureRefund {
				continue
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
				continue
			}
		}

		if hasFuncResponses {
			for _, p := range ev.Content.Parts {
				if p == nil || p.FunctionResponse == nil {
					continue
				}
				fr := p.FunctionResponse
				if fr.Name == "query_order" && fr.Response != nil {
					if status, ok := fr.Response["status"].(string); ok && strings.EqualFold(strings.TrimSpace(status), "refunded") {
						verifiedRefundCompleted = true
					} else if ord, ok := fr.Response["order"].(map[string]any); ok {
						if status, ok := ord["status"].(string); ok && strings.EqualFold(strings.TrimSpace(status), "refunded") {
							verifiedRefundCompleted = true
						}
					}
				}
				meta := activeCalls[fr.ID]
				if meta == nil {
					stepIdx := appendRunningToolStep(&toolSteps, fr.ID, fr.Name, "")
					meta = &toolCallMeta{
						stepIdx:   stepIdx,
						name:      fr.Name,
						startedAt: time.Now(),
					}
				}
				endVal := finalizeToolStep(toolSteps[meta.stepIdx], meta.name, meta.target, meta.startedAt, fr.Response, nil)
				if input.IsEval {
					if endVal == nil {
						endVal = make(map[string]any, 2)
					}
					endVal["tool_name"] = fr.Name
					if fr.Response != nil {
						endVal["raw_output"] = fr.Response
					}
				}
				if !yieldToolEnd(fr.ID, endVal, threadID, runID, yield) {
					aborted = true
					cancelRun()
					break
				}
			}
			if aborted {
				continue
			}
		}
	}

	if drainCustom != nil {
		_ = drainCustom()
	}

	res := execResult{
		text:             sb.String(),
		reasoningText:    rsb.String(),
		toolSteps:        compactToolSteps(toolSteps),
		promptTokens:     promptTokens,
		completionTokens: completionTokens,
		toolCalls:        toolCalls,
		exhaustedIters:   exhaustedIters,
		prematureRefund:  prematureRefund,
	}

	if aborted {
		if startedText {
			_ = yield(AGUIEvent{
				Type:      "TEXT_MESSAGE_END",
				ThreadID:  threadID,
				RunID:     runID,
				MessageID: msgID,
				Timestamp: time.Now().UnixMilli(),
			}, nil)
		}
		return res, nil
	}
	if runErr != nil {
		if startedText {
			_ = yield(AGUIEvent{
				Type:      "TEXT_MESSAGE_END",
				ThreadID:  threadID,
				RunID:     runID,
				MessageID: msgID,
				Timestamp: time.Now().UnixMilli(),
			}, nil)
		}
		return res, runErr
	}

	if prematureRefund {
		if startedText {
			_ = yield(AGUIEvent{
				Type:      "TEXT_MESSAGE_END",
				ThreadID:  threadID,
				RunID:     runID,
				MessageID: msgID,
				Timestamp: time.Now().UnixMilli(),
			}, nil)
		} else {
			res.text = ""
		}
		return res, nil
	}

	if !terminated && !exhaustedIters && strings.TrimSpace(res.text) == "" && toolCalls == 0 {
		return execResult{}, ErrEmptyModelResponse
	}

	if strings.TrimSpace(res.text) != "" {
		guarded := ApplyOutboundGuardChain(res.text, policy, verifiedRefundCompleted, adkruntime.IsLikelyEnglish(input.UserMessage))
		res.text = guarded.Text
		res.prematureRefund = res.prematureRefund || guarded.PrematureRefundClaim
		res.blocked = guarded.Blocked
		res.sensitiveAction = guarded.SensitiveAction
		res.sensitiveHits = guarded.SensitiveHits
		if res.blocked {
			_ = yield(AGUIEvent{
				Type:     "CUSTOM",
				ThreadID: threadID,
				RunID:    runID,
				Name:     "CONTENT_BLOCKED",
				Value: map[string]any{
					"action": guarded.SensitiveAction,
					"hits":   guarded.SensitiveHits,
				},
				Timestamp: time.Now().UnixMilli(),
			}, nil)
		}
	}

	if res.prematureRefund {
		if startedText {
			_ = yield(AGUIEvent{
				Type:      "TEXT_MESSAGE_END",
				ThreadID:  threadID,
				RunID:     runID,
				MessageID: msgID,
				Timestamp: time.Now().UnixMilli(),
			}, nil)
		}
		return res, nil
	}

	if bufferOutbound && res.text != "" {
		if yield(AGUIEvent{
			Type:      "TEXT_MESSAGE_START",
			ThreadID:  threadID,
			RunID:     runID,
			MessageID: msgID,
			Role:      "assistant",
			Timestamp: time.Now().UnixMilli(),
		}, nil) {
			_ = yield(AGUIEvent{
				Type:      "TEXT_MESSAGE_CONTENT",
				ThreadID:  threadID,
				RunID:     runID,
				MessageID: msgID,
				Delta:     res.text,
				Timestamp: time.Now().UnixMilli(),
			}, nil)
			_ = yield(AGUIEvent{
				Type:      "TEXT_MESSAGE_END",
				ThreadID:  threadID,
				RunID:     runID,
				MessageID: msgID,
				Timestamp: time.Now().UnixMilli(),
			}, nil)
		}
	} else if startedText {
		_ = yield(AGUIEvent{
			Type:      "TEXT_MESSAGE_END",
			ThreadID:  threadID,
			RunID:     runID,
			MessageID: msgID,
			Timestamp: time.Now().UnixMilli(),
		}, nil)
	}

	return res, nil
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
		// Clone emitted session events so ADK's runner mutation (Actions.Compaction/Timestamp)
		// never races with llmagent reading lastEvent.IsFinalResponse concurrently under SSE streaming.
		OnEventCallback: func(_ agent.InvocationContext, ev *session.Event) (*session.Event, error) {
			if ev == nil {
				return nil, nil
			}
			cp := *ev
			return &cp, nil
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
	if statusCode, ok := adkruntime.ExtractHTTPStatusCode(err); ok {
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
	if statusCode, ok := adkruntime.ExtractHTTPStatusCode(err); ok {
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusBadRequest {
			return false
		}
	}
	return adkruntime.IsTransientModelError(ctx, err)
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
	if toolName == "load_skill" || toolName == "list_skills" || toolName == "load_skill_resource" {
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

func (e *Engine) resolveTurnTools(input RunInput) []Tool {
	memEnabled := input.MemoryEnabled == nil || *input.MemoryEnabled
	rawTools := make([]Tool, 0, len(e.baseTools)+len(input.Tools))
	for _, t := range append(slices.Clone(e.baseTools), input.Tools...) {
		if !memEnabled && t.Name() == "search_visitor_memory" {
			continue
		}
		rawTools = append(rawTools, t)
	}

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
