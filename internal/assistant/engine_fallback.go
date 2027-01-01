package assistant

import (
	"context"
	"slices"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel/trace"
)

func emitTextMessage(yield func(AGUIEvent, error) bool, msgID, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if yield(NewTextMessageStartEvent(msgID), nil) {
		_ = yield(NewTextMessageContentEvent(msgID, text), nil)
		_ = yield(NewTextMessageEndEvent(msgID), nil)
	}
}

func (e *Engine) loadConversationWindow(
	ctx context.Context,
	workspaceID, conversationID uuid.UUID,
	curMsg string,
	coalescePending bool,
) (string, string, []string) {
	if e.convSvc == nil || conversationID == uuid.Nil {
		return curMsg, "", nil
	}
	msgs, mErr := e.convSvc.ListMessages(ctx, workspaceID, conversationID)
	if mErr != nil {
		return curMsg, "", nil
	}
	curTrimmed := strings.TrimSpace(curMsg)
	var recent []string
	for i := len(msgs) - 1; i >= 0 && len(recent) < 3; i-- {
		if msgs[i].Role != "visitor" {
			continue
		}
		if txt := strings.TrimSpace(msgs[i].Content); txt != "" && txt != curTrimmed && !slices.Contains(recent, txt) {
			recent = append(recent, txt)
		}
	}

	effectiveMsg := curMsg
	if coalescePending {
		var trailing []string
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Role != "visitor" {
				break
			}
			trailing = append(trailing, msgs[i].Content)
		}
		slices.Reverse(trailing)
		var prior []string
		for _, raw := range trailing {
			txt := strings.TrimSpace(raw)
			if txt == "" {
				continue
			}
			if curTrimmed != "" && (txt == curTrimmed || strings.Contains(curTrimmed, txt)) {
				continue
			}
			if !slices.Contains(prior, txt) {
				prior = append(prior, txt)
			}
		}
		if len(prior) > 5 {
			prior = prior[len(prior)-5:]
		}
		if len(prior) > 0 {
			if curTrimmed != "" {
				effectiveMsg = strings.Join(append(prior, curTrimmed), "\n")
			} else {
				effectiveMsg = strings.Join(prior, "\n")
			}
		}
	}

	if len(recent) == 0 {
		return effectiveMsg, "", nil
	}
	return effectiveMsg, recent[0], recent
}

func (e *Engine) tryDeterministicFallback(
	ctx, spanCtx context.Context,
	rootSpan trace.Span,
	isChildObs bool,
	input RunInput,
	outcome RunOutcome,
	fenceTok runtimefence.Token,
	hasFence bool,
	threadID, runID, msgID string,
	runErr error,
	yield func(AGUIEvent, error) bool,
) bool {
	if e.fallbackHandler == nil || outcome.AssistantText != "" {
		return false
	}
	fb, fbErr := e.fallbackHandler(ctx, input, runErr)
	if fbErr != nil || !fb.Handled {
		return false
	}
	fbText := strings.TrimSpace(fb.ResponseText)
	if id := adkruntime.OutputRuleID(fbText + "\n" + strings.Join(fb.MenuOptions, "\n")); id != "" {
		fbText = protectedReply(id, adkruntime.IsLikelyEnglish(input.UserMessage)).Text
		fb.MenuOptions = nil
		e.recordGuardAudit(spanCtx, input, "guardrail.outbound_sensitive_block", map[string]any{"source": "fallback", "rule_id": id})
	}
	if fbText != "" {
		emitTextMessage(yield, msgID, fbText)
	}
	_ = yield(NewCustomEvent("FALLBACK_APPLIED", map[string]any{
		"rule_name":         fb.RuleName,
		"menu_options":      fb.MenuOptions,
		"escalate_to_human": fb.EscalateToHuman,
	}), nil)
	if fb.HandoffPayload != nil {
		_ = yield(NewCustomEvent("HANDOFF_CREATED", fb.HandoffPayload), nil)
	}
	if fbText != "" {
		meta := map[string]any{
			"run_id":        runID,
			"model_slot":    "fallback_rule",
			"model_name":    "deterministic_fallback",
			"fallback_rule": fb.RuleName,
			"menu_options":  fb.MenuOptions,
			"latency_ms":    outcome.LatencyMs,
		}
		adkUserID, adkSessionID := resolveADKSessionScope(input, threadID, runID)
		fbEvents := buildSyntheticTurnEvents(input.UserMessage, fbText)
		_ = e.persistTurnOutcome(ctx, input, fenceTok, hasFence, runID, fbText, meta, nil, adkUserID, adkSessionID, fbEvents)
	}
	if fb.EscalateToHuman && hasFence && e.fenceSvc != nil {
		_ = e.fenceSvc.Tombstone(
			ctx,
			pgtype.UUID{Bytes: input.WorkspaceID, Valid: true},
			pgtype.UUID{Bytes: input.ConversationID, Valid: true},
		)
	}
	outcome.AssistantText = fbText
	outcome.ModelSlot = SlotFallback
	outcome.ModelName = "deterministic_fallback"
	if fb.EscalateToHuman {
		outcome.Status = "handed_off"
	} else {
		outcome.Status = "resolved"
	}
	if e.observer != nil {
		e.observer(spanCtx, input, outcome)
	}
	telemetry.FinishAgentSpan(rootSpan, isChildObs, fbText, "deterministic_fallback", 0, 0, nil)
	_ = yield(NewRunFinishedEvent(threadID, runID, map[string]any{
		"model_slot":    "fallback_rule",
		"fallback_rule": fb.RuleName,
		"latency_ms":    outcome.LatencyMs,
	}), nil)
	return true
}
