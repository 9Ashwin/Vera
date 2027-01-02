package assistant

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/9Ashwin/vera/internal/telemetry"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/adk/v2/model"
)

// RunStream executes one Assistant turn via ADK-Go v2 and yields AG-UI SSE events.
func (e *Engine) RunStream(ctx context.Context, input RunInput) iter.Seq2[AGUIEvent, error] {
	return func(yield func(AGUIEvent, error) bool) {
		start := time.Now()
		runID := uuid.NewString()
		threadID := input.ConversationID.String()
		msgID := uuid.NewString()

		slot := SlotPrimary
		modelName := ""
		var activeLLM model.LLM
		if e.router != nil {
			slot = ModelSlot(e.router.ActiveSlot())
			modelName = e.router.ActiveModelName()
			activeLLM = e.router
		}
		isChildObs := input.IsEval && trace.SpanFromContext(ctx).SpanContext().IsValid()
		var (
			spanCtx  context.Context
			rootSpan trace.Span
		)
		if isChildObs {
			spanCtx, rootSpan = telemetry.StartChildObservation(ctx, "eval-agent-turn", "agent", input.UserMessage, modelName)
		} else {
			traceName := "visitor-chat-turn"
			tags := []string{"feature:chat", "slot:" + string(slot)}
			if input.IsEval {
				traceName = "eval-case-run"
				tags = []string{"feature:eval", "slot:" + string(slot)}
			}
			spanCtx, rootSpan = telemetry.StartObservation(ctx, telemetry.TraceMeta{
				Name:      traceName,
				SessionID: threadID,
				UserID:    input.BuyerExternalID,
				Input:     input.UserMessage,
				Tags:      tags,
				ObsType:   "agent",
				ModelName: modelName,
			})
		}
		traceID := telemetry.TraceID(spanCtx)

		// Acquire PostgreSQL runtime fence before starting generation so preempted, tombstoned,
		// context-cleared, or deleted conversations can never persist stale assistant output.
		var (
			fenceTok runtimefence.Token
			hasFence bool
		)
		if e.fenceSvc != nil && input.WorkspaceID != uuid.Nil && input.ConversationID != uuid.Nil {
			tok, fErr := e.fenceSvc.Acquire(
				spanCtx,
				pgtype.UUID{Bytes: input.WorkspaceID, Valid: true},
				pgtype.UUID{Bytes: input.ConversationID, Valid: true},
				runID,
			)
			if fErr != nil {
				if errors.Is(fErr, runtimefence.ErrConversationDeleted) {
					telemetry.FinishAgentSpan(rootSpan, isChildObs, "", modelName, 0, 0, nil)
					_ = yield(NewRunFinishedEvent(threadID, runID, map[string]any{"aborted": "conversation_deleted"}), nil)
					return
				}
				slog.WarnContext(spanCtx, "acquire runtime fence failed",
					"conversation_id", threadID, "run_id", runID, "error", fErr)
			} else {
				fenceTok = tok
				hasFence = true
				spanCtx = runtimefence.WithContext(spanCtx, fenceTok)
			}
		}

		if !yield(NewRunStartedEvent(threadID, runID), nil) {
			telemetry.FinishAgentSpan(rootSpan, isChildObs, "", modelName, 0, 0, nil)
			return
		}

		policy := e.loadTurnPolicy(spanCtx, input.WorkspaceID)
		en := adkruntime.IsLikelyEnglish(input.UserMessage)

		if e.quotaChecker != nil && input.WorkspaceID != uuid.Nil {
			if exceeded, reason := e.quotaChecker(spanCtx, input.WorkspaceID, input.VisitorID, policy); exceeded {
				deflection := selectQuotaExceededReply(en)
				e.recordGuardAudit(spanCtx, input, "guardrail.quota_exceeded", map[string]any{
					"reason": reason,
				})
				_ = yield(NewCustomEvent("QUOTA_EXCEEDED", map[string]any{"reason": reason}), nil)
				emitTextMessage(yield, msgID, deflection)
				telemetry.FinishAgentSpan(rootSpan, isChildObs, deflection, "quota-guard", 0, 0, nil)
				_ = yield(NewRunFinishedEvent(threadID, runID, map[string]any{
					"model_slot":     "guardrail",
					"quota_exceeded": true,
					"latency_ms":     time.Since(start).Milliseconds(),
				}), nil)
				return
			}
		}

		effectiveMsg, recentUserQuery, recentUserQueries := e.loadConversationWindow(
			ctx, input.WorkspaceID, input.ConversationID, input.UserMessage,
			!input.IsEval && input.CoalescePendingVisitorMessages,
		)
		evalInput := input
		evalInput.UserMessage = effectiveMsg
		en = adkruntime.IsLikelyEnglish(evalInput.UserMessage)

		if len(policy.SensitiveWords) > 0 {
			inText, inAction, inHits, _ := FilterSensitiveWords(evalInput.UserMessage, policy.SensitiveWords)
			if len(inHits) > 0 || inAction == SensitiveActionBlock {
				switch inAction {
				case SensitiveActionBlock:
					e.recordGuardAudit(spanCtx, input, "guardrail.inbound_sensitive_blocked", map[string]any{
						"hits": inHits,
					})
					_ = yield(NewCustomEvent("CONTENT_BLOCKED", map[string]any{
						"direction": "inbound",
						"action":    SensitiveActionBlock,
					}), nil)
					safeReply := selectSafeInboundBlockedReply(evalInput.UserMessage)
					emitTextMessage(yield, msgID, safeReply)
					telemetry.FinishAgentSpan(rootSpan, isChildObs, safeReply, "input-guardrail", 0, 0, nil)
					_ = yield(NewRunFinishedEvent(threadID, runID, map[string]any{
						"model_slot": "guardrail",
						"blocked":    true,
						"latency_ms": time.Since(start).Milliseconds(),
					}), nil)
					return
				case SensitiveActionMask:
					evalInput.UserMessage = inText
					e.recordGuardAudit(spanCtx, input, "guardrail.inbound_sensitive_masked", map[string]any{
						"hits": inHits,
					})
				case SensitiveActionReview:
					e.recordGuardAudit(spanCtx, input, "guardrail.inbound_sensitive_review", map[string]any{
						"hits": inHits,
					})
				}
			}
		}

		if !input.IsEval && e.semanticCache != nil && policy.SemanticCacheEnabled &&
			IsCacheEligibleQuery(evalInput.UserMessage) && !adkruntime.IsPromptInjectionAttempt(evalInput.UserMessage) {
			if hit, ok := e.semanticCache.Lookup(spanCtx, input.WorkspaceID, input.AgentProfileSlug, policy.KBGeneration, evalInput.UserMessage); ok && strings.TrimSpace(hit.ResponseText) != "" {
				guardedHit := ApplyOutboundGuardChain(hit.ResponseText, policy, false, en)
				if guardedHit.Blocked {
					e.recordGuardAudit(spanCtx, input, "guardrail.outbound_sensitive_block", map[string]any{"source": "cache", "hits": guardedHit.SensitiveHits})
				}
				if !guardedHit.Blocked && !guardedHit.PrematureRefundClaim && strings.TrimSpace(guardedHit.Text) != "" {
					if len(hit.Citations) > 0 {
						_ = yield(NewCustomEvent("CITATIONS", map[string]any{"citations": hit.Citations}), nil)
					}
					emitTextMessage(yield, msgID, guardedHit.Text)
					latencyMs := max(time.Since(start).Milliseconds(), 1)
					outcome := RunOutcome{
						RunID:         runID,
						ModelSlot:     slot,
						ModelName:     "semantic_cache",
						AssistantText: guardedHit.Text,
						LatencyMs:     latencyMs,
						TTFTMs:        latencyMs,
						Status:        "resolved",
						CacheHit:      true,
					}
					if ctx.Err() == nil {
						meta := map[string]any{
							"run_id":     runID,
							"trace_id":   traceID,
							"model_slot": string(slot),
							"model_name": "semantic_cache",
							"cache_hit":  true,
							"latency_ms": latencyMs,
							"ttft_ms":    latencyMs,
						}
						if len(hit.Citations) > 0 {
							meta["citations"] = hit.Citations
						}
						maps.Copy(meta, input.MetadataExtras)
						adkUserID, adkSessionID := resolveADKSessionScope(input, threadID, runID)
						cacheEvents := buildSyntheticTurnEvents(evalInput.UserMessage, guardedHit.Text)
						_ = e.persistTurnOutcome(ctx, input, fenceTok, hasFence, runID, guardedHit.Text, meta, nil, adkUserID, adkSessionID, cacheEvents)
					}
					if e.observer != nil {
						e.observer(spanCtx, input, outcome)
					}
					telemetry.FinishAgentSpan(rootSpan, isChildObs, guardedHit.Text, "semantic_cache", 0, 0, nil)
					_ = yield(NewRunFinishedEvent(threadID, runID, map[string]any{
						"model_slot": string(slot),
						"model_name": "semantic_cache",
						"cache_hit":  true,
						"latency_ms": latencyMs,
						"ttft_ms":    latencyMs,
					}), nil)
					return
				}
			}
		}

		var (
			stateMu           sync.Mutex
			outcomeStatus     = "resolved"
			recordedCitations []map[string]any
			recordedCards     []map[string]any
			lastApprovalVal   map[string]any
			lastHandoffVal    map[string]any
			seenCardKeys      = make(map[string]bool)
			pendingCustoms    []AGUIEvent
		)

		queueCustom := func(ev AGUIEvent) {
			stateMu.Lock()
			pendingCustoms = append(pendingCustoms, ev)
			stateMu.Unlock()
		}
		drainCustom := func() bool {
			stateMu.Lock()
			if len(pendingCustoms) == 0 {
				stateMu.Unlock()
				return true
			}
			batch := pendingCustoms
			pendingCustoms = nil
			stateMu.Unlock()

			for _, ev := range batch {
				if !yield(ev, nil) {
					return false
				}
			}
			return true
		}

		turnCtx := WithTurnContext(spanCtx, TurnContext{
			WorkspaceID:        input.WorkspaceID,
			ConversationID:     input.ConversationID,
			VisitorID:          input.VisitorID,
			BuyerExternalID:    input.BuyerExternalID,
			CurrentUserQuery:   evalInput.UserMessage,
			RecentUserQuery:    recentUserQuery,
			RecentUserQueries:  recentUserQueries,
			IsEval:             input.IsEval,
			KBCategories:       slices.Clone(input.KBCategories),
			AgentProfileSlug:   input.AgentProfileSlug,
			RefundAutoLimitCNY: policy.RefundCapCNY,
			ConvStore:          e.convSvc,
			EmitCustom: func(name string, value map[string]any) {
				stateMu.Lock()
				switch name {
				case "APPROVAL_REQUIRED":
					lastApprovalVal = value
				case "HANDOFF_CREATED":
					lastHandoffVal = value
				}
				stateMu.Unlock()
				queueCustom(NewCustomEvent(name, value))
			},
			SetOutcome: func(status string) {
				stateMu.Lock()
				outcomeStatus = status
				stateMu.Unlock()
			},
			RecordCitations: func(c []map[string]any) {
				stateMu.Lock()
				recordedCitations = c
				stateMu.Unlock()
			},
			RecordCard: func(card map[string]any) {
				if card == nil {
					return
				}
				key := fmt.Sprintf("%v:%v", card["type"], card["order_id"])
				stateMu.Lock()
				if seenCardKeys[key] {
					stateMu.Unlock()
					return
				}
				seenCardKeys[key] = true
				recordedCards = append(recordedCards, card)
				stateMu.Unlock()
				queueCustom(NewCustomEvent("RICH_CARD", card))
			},
		})

		var firstTokenAt time.Time
		trackedYield := func(ev AGUIEvent, yErr error) bool {
			if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok && tc.Delta != "" && firstTokenAt.IsZero() {
				firstTokenAt = time.Now()
			}
			return yield(ev, yErr)
		}

		var routeOut adkruntime.RouteOutcome
		res, runErr := e.executeWithModel(
			adkruntime.WithRouteOutcome(turnCtx, &routeOut), evalInput, policy, activeLLM, threadID, runID, msgID, drainCustom, trackedYield,
		)
		if usedSlot, usedModel := routeOut.Snapshot(); usedModel != "" {
			slot = ModelSlot(usedSlot)
			modelName = usedModel
		}

		if res.promptSHA256 != "" {
			rootSpan.SetAttributes(attribute.String("vera.prompt.sha256", res.promptSHA256))
		}
		if res.recommendationSHA256 != "" {
			rootSpan.SetAttributes(attribute.String("vera.recommendation.sha256", res.recommendationSHA256))
		}
		text := res.text
		reasoningText := res.reasoningText
		toolSteps := res.toolSteps
		usageIn := res.promptTokens
		usageOut := res.completionTokens
		toolCount := res.toolCalls
		if res.injectionBlocked {
			modelName = "input-guardrail"
		}

		stateMu.Lock()
		finalOutcomeStatus := outcomeStatus
		finalCitations := slices.Clone(recordedCitations)
		finalCards := slices.Clone(recordedCards)
		finalApproval := lastApprovalVal
		finalHandoff := lastHandoffVal
		stateMu.Unlock()

		var ttftMs int64
		if !firstTokenAt.IsZero() {
			ttftMs = max(firstTokenAt.Sub(start).Milliseconds(), 1)
		}

		outcome := RunOutcome{
			RunID:            runID,
			ModelSlot:        slot,
			ModelName:        modelName,
			AssistantText:    text,
			PromptTokens:     usageIn,
			CompletionTokens: usageOut,
			ToolCalls:        toolCount,
			LatencyMs:        time.Since(start).Milliseconds(),
			TTFTMs:           ttftMs,
			Status:           finalOutcomeStatus,
		}

		if runErr != nil {
			if e.tryDeterministicFallback(ctx, spanCtx, rootSpan, isChildObs, input, outcome, fenceTok, hasFence, threadID, runID, msgID, runErr, yield) {
				return
			}
			outcome.Status = "failed"
			if e.observer != nil {
				e.observer(spanCtx, input, outcome)
			}
			telemetry.FinishAgentSpan(rootSpan, isChildObs, text, modelName, usageIn, usageOut, runErr)
			_ = yield(NewRunErrorEvent(runID, runErr.Error()), runErr)
			return
		}

		if res.sensitiveAction != "" {
			e.recordGuardAudit(spanCtx, input, "guardrail.outbound_sensitive_"+res.sensitiveAction, map[string]any{
				"hits": res.sensitiveHits,
			})
		}

		emitSystemNotice := func(notice string) {
			if strings.TrimSpace(notice) == "" {
				return
			}
			trimmedNotice := strings.TrimLeft(notice, "\n")
			hadPrior := strings.TrimSpace(text) != ""
			delta := trimmedNotice
			if hadPrior {
				delta = "\n\n" + trimmedNotice
			} else {
				_ = yield(NewTextMessageStartEvent(msgID), nil)
			}
			_ = trackedYield(NewTextMessageContentEvent(msgID, delta), nil)
			if !hadPrior {
				_ = yield(NewTextMessageEndEvent(msgID), nil)
			}
			if outcome.TTFTMs == 0 && !firstTokenAt.IsZero() {
				outcome.TTFTMs = max(firstTokenAt.Sub(start).Milliseconds(), 1)
			}
			text += delta
			outcome.AssistantText = text
		}

		triggerEscalation := func(reason, detail string) {
			if e.autoEscalator == nil || input.WorkspaceID == uuid.Nil || input.ConversationID == uuid.Nil {
				return
			}
			if outcome.Status == "handed_off" {
				return
			}
			payload := e.autoEscalator(spanCtx, input, reason, detail)
			if payload != nil {
				outcome.Status = "handed_off"
				finalHandoff = payload
				_ = yield(NewCustomEvent("HANDOFF_CREATED", payload), nil)
			}
		}

		handledGuardFollowup := false
		if res.prematureRefund {
			handledGuardFollowup = true
			e.recordGuardAudit(spanCtx, input, "guardrail.premature_refund_intercepted", map[string]any{
				"model": modelName,
			})
			_ = yield(NewCustomEvent("PREMATURE_REFUND_INTERCEPTED", map[string]any{
				"reason": "unverified_refund_claim_guard",
			}), nil)
			triggerEscalation("unverified_refund_claim_guard", MaskCustomerPII(text))
			if !strings.Contains(text, "重要更正说明") && !strings.Contains(text, "Important Clarification") {
				notice := prematureRefundNoticeZH
				if en {
					notice = prematureRefundNoticeEN
				}
				emitSystemNotice(notice)
			}
		} else if res.exhaustedIters && outcome.Status != "handed_off" && outcome.Status != "awaiting_approval" {
			handledGuardFollowup = true
			e.recordGuardAudit(spanCtx, input, "guardrail.max_tool_iterations_exhausted", map[string]any{
				"model":      modelName,
				"tool_calls": toolCount,
			})
			triggerEscalation("max_tool_iterations_exhausted", MaskCustomerPII(text))
			emitSystemNotice(selectMaxItersFallbackNotice(en))
		}

		if !handledGuardFollowup && (outcome.Status == "handed_off" || outcome.Status == "awaiting_approval") && shouldAppendTerminalFollowup(text, outcome.Status) {
			emitSystemNotice(buildTerminalFollowup(en, outcome.Status, finalApproval, finalHandoff, toolSteps))
		}

		if ctx.Err() == nil && strings.TrimSpace(text) != "" {
			meta := map[string]any{
				"run_id":     runID,
				"trace_id":   traceID,
				"model_slot": string(slot),
				"model_name": modelName,
				"latency_ms": outcome.LatencyMs,
				"ttft_ms":    outcome.TTFTMs,
			}
			if res.promptSHA256 != "" {
				meta["prompt_sha256"] = res.promptSHA256
			}
			if res.recommendationSHA256 != "" {
				meta["recommendation_sha256"] = res.recommendationSHA256
			}
			if res.injectionBlocked {
				meta["model_slot"] = "guardrail"
			}
			if strings.TrimSpace(reasoningText) != "" {
				meta["reasoning"] = reasoningText
			}
			if len(toolSteps) > 0 {
				meta["tool_steps"] = toolSteps
			}
			if len(finalCitations) > 0 {
				meta["citations"] = finalCitations
			}
			if len(finalCards) > 0 {
				meta["cards"] = finalCards
			}
			if len(res.purchaseSpec) > 0 {
				meta["purchase_spec"] = res.purchaseSpec
			}
			if res.recommendation != nil {
				meta["recommendation"] = res.recommendation
			}
			maps.Copy(meta, input.MetadataExtras)
			if res.fencedSess != nil {
				res.fencedSess.ReplaceFinalAssistantText(text)
			}
			persisted := e.persistTurnOutcome(
				ctx, input, fenceTok, hasFence, runID, text, meta,
				res.fencedSess, res.adkUserID, res.adkSessionID, nil,
			)
			if persisted && !input.IsEval && !res.blocked && !res.injectionBlocked && !res.prematureRefund {
				e.indexTurnMemory(ctx, res.adkUserID, res.adkSessionID, res.fencedSess)
			}
		}

		if e.semanticCache != nil && policy.SemanticCacheEnabled && !res.blocked && !res.injectionBlocked &&
			!res.prematureRefund && !res.exhaustedIters && res.sensitiveAction == "" &&
			evalInput.UserMessage == input.UserMessage && toolCount == 0 &&
			len(finalCitations) > 0 && outcome.Status == "resolved" &&
			strings.TrimSpace(text) != "" && IsCacheEligibleQuery(evalInput.UserMessage) {
			_ = e.semanticCache.Store(ctx, input.WorkspaceID, input.AgentProfileSlug, policy.KBGeneration, evalInput.UserMessage, text, finalCitations)
		}

		// Tombstone the runtime fence once a tool-initiated handoff finishes persisting its confirmation
		// so no stale/parallel AI turn can write to this human-owned conversation.
		if outcome.Status == "handed_off" && hasFence && e.fenceSvc != nil {
			_ = e.fenceSvc.Tombstone(
				ctx,
				pgtype.UUID{Bytes: input.WorkspaceID, Valid: true},
				pgtype.UUID{Bytes: input.ConversationID, Valid: true},
			)
		}

		if e.observer != nil {
			e.observer(spanCtx, input, outcome)
		}
		if outcome.TTFTMs > 0 {
			rootSpan.SetAttributes(attribute.Int64("vera.ttft_ms", outcome.TTFTMs))
		}
		telemetry.FinishAgentSpan(rootSpan, isChildObs, text, modelName, usageIn, usageOut, nil)

		resultModelSlot := string(slot)
		if res.injectionBlocked {
			resultModelSlot = "guardrail"
		}
		_ = yield(NewRunFinishedEvent(threadID, runID, map[string]any{
			"model_slot":        resultModelSlot,
			"model_name":        modelName,
			"latency_ms":        outcome.LatencyMs,
			"ttft_ms":           outcome.TTFTMs,
			"prompt_tokens":     usageIn,
			"completion_tokens": usageOut,
		}), nil)
	}
}
