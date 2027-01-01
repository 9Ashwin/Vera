package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/redact"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/session/compaction"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

const maxToolIterations = 5

// ErrEmptyModelResponse indicates the model finished normally with neither text nor tool calls.
var ErrEmptyModelResponse = adkruntime.ErrEmptyModelResponse

type toolCallMeta struct {
	stepIdx   int
	name      string
	target    string
	startedAt time.Time
}

type execResult struct {
	promptSHA256         string
	recommendationSHA256 string
	text                 string
	reasoningText        string
	toolSteps            []map[string]any
	promptTokens         int
	completionTokens     int
	toolCalls            int
	exhaustedIters       bool
	prematureRefund      bool
	blocked              bool
	injectionBlocked     bool
	sensitiveAction      string
	sensitiveHits        []string
	fencedSess           *adkruntime.FencedTurnSessionService
	adkUserID            string
	adkSessionID         string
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

	instructions := supportInstructions(input.Instructions)
	digest := promptDigest(instructions)
	instructions += "\n" + formatCurrentDateContext(time.Now())

	prep, prepErr := e.prepareExecutionInputs(ctx, input)
	if prepErr != nil {
		return execResult{}, prepErr
	}
	if prep.cleanup != nil {
		defer prep.cleanup()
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

	var selection *shortlist
	baseInstructions := instructions
	fallbackExtID := strings.TrimSpace(input.BuyerExternalID)
	instructionProvider := func(roCtx agent.ReadonlyContext) (string, error) {
		var b strings.Builder
		b.WriteString(baseInstructions)
		if selection != nil {
			b.WriteString("\n\n" + recommendationFormat)
		}
		var st session.ReadonlyState
		if roCtx != nil {
			st = roCtx.ReadonlyState()
		}

		extID := fallbackExtID
		var verifiedOrders []string
		var turnCtxBlock string
		if st != nil {
			if raw, gErr := st.Get("buyer_external_id"); gErr == nil {
				if s := strings.TrimSpace(fmt.Sprint(raw)); s != "" && s != "<nil>" {
					extID = s
				}
			}
			if raw, gErr := st.Get("verified_order_ids"); gErr == nil {
				verifiedOrders = decodeOrderIDState(raw)
			}
			if raw, gErr := st.Get("temp:turn_context"); gErr == nil {
				if s := strings.TrimSpace(fmt.Sprint(raw)); s != "" && s != "<nil>" {
					turnCtxBlock = s
				}
			}
		}

		var facts []string
		if extID != "" {
			facts = append(facts, "Current verified Visitor external_id: "+extID)
		}
		if len(verifiedOrders) > 0 {
			facts = append(facts, "Verified order_ids in this session: "+strings.Join(verifiedOrders, ", "))
		}
		if len(facts) > 0 {
			b.WriteString("\n\n[Verified Session Facts]\n")
			b.WriteString(strings.Join(facts, "\n"))
		}
		if turnCtxBlock != "" {
			b.WriteString("\n\n")
			b.WriteString(turnCtxBlock)
		}
		return b.String(), nil
	}

	verifiedOrderRecorder := func(cbCtx agent.Context, t tool.Tool, _ map[string]any, result map[string]any, err error) (map[string]any, error) {
		if cbCtx == nil || t == nil || err != nil || len(result) == 0 {
			return nil, nil
		}
		extracted := extractVerifiedOrderIDs(t.Name(), result)
		if len(extracted) == 0 {
			return nil, nil
		}
		st := cbCtx.State()
		if st == nil {
			return nil, nil
		}
		var existing []string
		if raw, gErr := st.Get("verified_order_ids"); gErr == nil {
			existing = decodeOrderIDState(raw)
		}
		merged := mergeRecentOrderIDs(existing, extracted, 10)
		_ = st.Set("verified_order_ids", merged)
		return nil, nil
	}

	supportAgent, agErr := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Name:                adkruntime.SupportAgentName,
		Description:         "Vera e-commerce customer support agent",
		Model:               llm,
		InstructionProvider: instructionProvider,
		Tools:               adkTools,
		AllowedTools:        input.AllowedTools,
		SkillSource:         prep.skillSrc,
		WorkspaceAPITools:   prep.wsAPITools,
		EnableMemoryTool:    true,
		EnableToolSearch:    len(prep.wsAPITools) > 0,
		Toolsets:            prep.mcpToolsets,
		ApprovalGate:        e.approvalGate,
		AfterToolCallbacks:  []llmagent.AfterToolCallback{verifiedOrderRecorder},
	})
	if agErr != nil {
		return execResult{}, agErr
	}

	var (
		caps             map[string]float64
		injectionBlocked bool
	)
	if policy.RefundCapCNY > 0 {
		caps = map[string]float64{"amount": policy.RefundCapCNY, "refund_amount": policy.RefundCapCNY}
	}
	var fastLLM model.LLM
	if e.router != nil {
		fastLLM = e.router.FastModel()
	}
	guardrailPlugin, gpErr := adkruntime.NewGuardrailPlugin(adkruntime.GuardrailConfig{
		Name:                   "vera_turn_guardrail",
		FastModel:              fastLLM,
		MaxToolOutputChars:     maxToolOutputRunes,
		Redact:                 redact.Redact,
		EnableToolSpotlighting: true,
		MaxNumericParamCaps:    caps,
		OnInjectionBlocked: func(cbCtx agent.InvocationContext, id string, stage int) {
			injectionBlocked = true
			e.recordGuardAudit(cbCtx, input, "guardrail.prompt_injection_blocked", map[string]any{"stage": stage, "rule_id": id})
		},
		OnIndirectInjectionDetected: func(cbCtx agent.Context, toolName, id string) {
			e.recordGuardAudit(cbCtx, input, "guardrail.indirect_injection_detected", map[string]any{
				"tool_name": toolName,
				"rule_id":   id,
			})
		},
	})
	if gpErr != nil {
		return execResult{}, gpErr
	}

	adkUserID, adkSessionID := resolveADKSessionScope(input, threadID, runID)
	baseSessSvc := e.adkSessionSvc
	if baseSessSvc == nil {
		baseSessSvc = session.InMemoryService()
	}
	fencedSess := adkruntime.NewFencedTurnSessionService(
		baseSessSvc,
		adkruntime.DefaultAppName,
		adkUserID,
		adkSessionID,
		input.ConversationID,
	)

	memSvc := e.adkMemorySvc
	if memSvc == nil {
		memSvc = memory.InMemoryService()
	}

	compactionModel := cmp.Or(fastLLM, llm)
	summarizer, sumErr := compaction.NewLLMSummarizer(compaction.LLMSummarizerConfig{
		Model:   compactionModel,
		Timeout: 20 * time.Second,
	})
	if sumErr != nil {
		return execResult{}, fmt.Errorf("assistant: create ADK compaction summarizer: %w", sumErr)
	}

	adkRunner, rErr := runner.New(runner.Config{
		AppName:           adkruntime.DefaultAppName,
		Agent:             supportAgent,
		SessionService:    fencedSess,
		MemoryService:     memSvc,
		AutoCreateSession: true,
		Compaction: &compaction.Config{
			TokenThreshold:     6000,
			EventRetentionSize: 10,
			Summarizer:         summarizer,
		},
		PluginConfig: runner.PluginConfig{
			Plugins: []*plugin.Plugin{guardrailPlugin},
		},
	})
	if rErr != nil {
		return execResult{}, fmt.Errorf("assistant: create ADK runner: %w", rErr)
	}

	turnStateDelta := map[string]any{
		"temp:turn_context": strings.Join(prep.contextBlocks, "\n\n"),
	}
	if extID := strings.TrimSpace(input.BuyerExternalID); extID != "" {
		turnStateDelta["buyer_external_id"] = extID
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	bufferOutbound := shouldBufferOutbound(policy) || input.IsEval
	streamGuard := newStreamingOutboundGuard(policy, adkruntime.IsLikelyEnglish(input.UserMessage))
	reasoningMsgID := msgID + ":reasoning"
	var (
		sb                        strings.Builder
		rsb                       strings.Builder
		toolSteps                 []map[string]any
		promptTokens              int
		completionTokens          int
		toolCalls                 int
		startedText               bool
		startedReasoning          bool
		streamedTextInStep        bool
		aborted                   bool
		terminated                bool
		exhaustedIters            bool
		prematureRefund           bool
		verifiedRefundCompleted   bool
		textFilter, thoughtFilter adkruntime.OutputStream
		blockedRule               string
		selectionCall             string
		selectionStep             map[string]any
		activeCalls               = make(map[string]*toolCallMeta)
	)

	closeReasoning := func() {
		if !startedReasoning {
			return
		}
		if tail := thoughtFilter.Flush(); tail != "" && blockedRule == "" {
			_ = yield(NewReasoningMessageContentEvent(reasoningMsgID, tail), nil)
		}
		startedReasoning = false
		_ = yield(NewReasoningMessageEndEvent(reasoningMsgID), nil)
		_ = yield(NewReasoningEndEvent(reasoningMsgID), nil)
	}

	var sent strings.Builder
	emitDelta := func(delta string) bool {
		if delta == "" {
			return true
		}
		closeReasoning()
		if !startedText {
			startedText = true
			if !yield(NewTextMessageStartEvent(msgID), nil) {
				aborted = true
				cancelRun()
				return false
			}
		}
		if !yield(NewTextMessageContentEvent(msgID, delta), nil) {
			aborted = true
			cancelRun()
			return false
		}
		sent.WriteString(delta)
		return true
	}

	emitTextPart := func(p *genai.Part) bool {
		if p == nil || p.Text == "" {
			return true
		}
		filter := &textFilter
		if p.Thought {
			filter = &thoughtFilter
		}
		safe, id := filter.Push(p.Text)
		if id != "" {
			blockedRule = id
			cancelRun()
			return false
		}
		if p.Thought {
			rsb.WriteString(p.Text)
			if !startedReasoning {
				startedReasoning = true
				if !yield(NewReasoningStartEvent(reasoningMsgID), nil) || !yield(NewReasoningMessageStartEvent(reasoningMsgID), nil) {
					aborted = true
					cancelRun()
					return false
				}
			}
			if safe != "" && !yield(NewReasoningMessageContentEvent(reasoningMsgID, safe), nil) {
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
		return emitDelta(streamGuard.Write(safe))
	}

	var runErr error
	for ev, evErr := range adkRunner.Run(
		runCtx,
		adkUserID,
		adkSessionID,
		genai.NewContentFromText(input.UserMessage, genai.RoleUser),
		agent.RunConfig{
			StreamingMode: agent.StreamingModeSSE,
			MaxLLMCalls:   maxToolIterations,
		},
		runner.WithStateDelta(turnStateDelta),
	) {
		if aborted || prematureRefund || blockedRule != "" {
			continue
		}
		if drainCustom != nil && !drainCustom() {
			aborted = true
			cancelRun()
			continue
		}
		if evErr != nil {
			if errors.Is(evErr, compaction.ErrCompaction) {
				slog.WarnContext(runCtx, "ADK context compaction skipped",
					"run_id", runID, "session_id", adkSessionID, "error", evErr)
				continue
			}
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
			if aborted || prematureRefund || blockedRule != "" {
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
			if aborted || prematureRefund || blockedRule != "" {
				continue
			}
		}
		if !hasFuncResponses {
			streamedTextInStep = false
		}

		if hasFuncCalls {
			closeReasoning()
			streamGuard.Reset()
			textFilter = adkruntime.OutputStream{}
			if (bufferOutbound || !startedText) && sb.Len() > 0 {
				sb.Reset()
			}
			for _, p := range ev.Content.Parts {
				if p == nil || p.FunctionCall == nil {
					continue
				}
				fc := p.FunctionCall
				if recommend, _ := fc.Args["recommend"].(bool); fc.Name == "query_product_catalog" && recommend {
					selection, selectionCall = &shortlist{}, fc.ID
					bufferOutbound = true
					sb.Reset()
				}
				toolCalls++
				rawArgsBytes, _ := json.Marshal(fc.Args)
				rawArgs := strings.TrimSpace(string(rawArgsBytes))
				target := extractToolTarget(rawArgs)
				stepIdx := appendRunningToolStep(&toolSteps, fc.ID, fc.Name, target)
				activeCalls[fc.ID] = &toolCallMeta{
					stepIdx:   stepIdx,
					name:      fc.Name,
					target:    target,
					startedAt: time.Now(),
				}
				if !yieldToolStart(fc.ID, fc.Name, msgID, rawArgs, yield) {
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
				if selection != nil && fr.Name == "query_product_catalog" && fr.ID == selectionCall {
					selectionStep = toolSteps[meta.stepIdx]
					raw, err := json.Marshal(fr.Response)
					if err == nil {
						var snapshot shortlist
						if json.Unmarshal(raw, &snapshot) == nil {
							selection = &snapshot
						}
					}
				}
				summary, _ := finalizeToolStep(toolSteps[meta.stepIdx], meta.name, meta.target, meta.startedAt, fr.Response, nil)
				if !yieldToolEnd(fr.ID, msgID, summary, fr.Name, input.IsEval, fr.Response, yield) {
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
	closeReasoning()

	res := execResult{
		promptSHA256:     digest,
		text:             sb.String(),
		reasoningText:    rsb.String(),
		toolSteps:        compactToolSteps(toolSteps),
		promptTokens:     promptTokens,
		completionTokens: completionTokens,
		toolCalls:        toolCalls,
		exhaustedIters:   exhaustedIters,
		prematureRefund:  prematureRefund,
		injectionBlocked: injectionBlocked,
		fencedSess:       fencedSess,
		adkUserID:        adkUserID,
		adkSessionID:     adkSessionID,
	}

	if blockedRule != "" {
		guarded := protectedReply(blockedRule, adkruntime.IsLikelyEnglish(input.UserMessage))
		res.blocked, res.sensitiveAction, res.sensitiveHits = true, guarded.SensitiveAction, guarded.SensitiveHits
		res.text, res.reasoningText = guarded.Text, ""
		_ = yield(NewCustomEvent("CONTENT_BLOCKED", map[string]any{"action": guarded.SensitiveAction}), nil)
		if sent.Len() > 0 {
			_ = emitDelta("\n\n")
		}
		_ = emitDelta(res.text)
		res.text = sent.String()
		if startedText {
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		}
		return res, nil
	}
	if aborted {
		if startedText {
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		}
		return res, nil
	}
	if runErr != nil {
		if startedText {
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		}
		return res, runErr
	}

	if prematureRefund {
		if startedText {
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		} else {
			res.text = ""
		}
		return res, nil
	}

	if !terminated && !exhaustedIters && strings.TrimSpace(res.text) == "" && toolCalls == 0 {
		return execResult{}, ErrEmptyModelResponse
	}

	if selection != nil && !terminated && !injectionBlocked && !exhaustedIters {
		res.recommendationSHA256 = promptDigest(recommendationFormat)
		var status string
		res.text, status = selection.render(res.text, adkruntime.IsLikelyEnglish(input.UserMessage))
		if selectionStep != nil {
			selectionStep["recommendation_status"] = status
		}
	}
	if strings.TrimSpace(res.text) != "" {
		isEn := adkruntime.IsLikelyEnglish(input.UserMessage)
		res.text = stripLeadingEnglishToolFiller(res.text, isEn, toolCalls > 0)
		guarded := ApplyOutboundGuardChain(res.text, policy, verifiedRefundCompleted, isEn)
		res.text = guarded.Text
		res.prematureRefund = res.prematureRefund || guarded.PrematureRefundClaim
		res.blocked = guarded.Blocked
		res.sensitiveAction = guarded.SensitiveAction
		res.sensitiveHits = guarded.SensitiveHits
		if res.blocked {
			_ = yield(NewCustomEvent("CONTENT_BLOCKED", map[string]any{
				"action": guarded.SensitiveAction,
			}), nil)
		}
	}

	if res.prematureRefund {
		if startedText {
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		}
		return res, nil
	}

	if (bufferOutbound || res.blocked) && res.text != "" {
		if startedText || yield(NewTextMessageStartEvent(msgID), nil) {
			_ = yield(NewTextMessageContentEvent(msgID, res.text), nil)
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		}
	} else {
		if tail := textFilter.Flush(); tail != "" {
			_ = emitDelta(streamGuard.Write(tail))
		}
		if tail := streamGuard.Flush(); tail != "" && !res.blocked {
			_ = emitDelta(tail)
		}
		if startedText {
			_ = yield(NewTextMessageEndEvent(msgID), nil)
		}
	}

	return res, nil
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

func yieldToolEnd(callID, parentMsgID, summary, toolName string, isEval bool, rawOutput map[string]any, yield func(AGUIEvent, error) bool) bool {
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
