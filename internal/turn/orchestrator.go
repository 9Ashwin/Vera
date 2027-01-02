package turn

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/settings"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ConversationStore is the narrow persistence contract required to load conversation state and append messages.
type ConversationStore interface {
	Get(ctx context.Context, workspaceID, convID uuid.UUID) (sqlc.Conversation, error)
	ListMessages(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Message, error)
	AppendMessage(ctx context.Context, workspaceID, convID uuid.UUID, role, senderType, content string, metadata map[string]any) (sqlc.Message, error)
}

// HandoffEscalator escalates a conversation to human support when explicit triggers match.
type HandoffEscalator interface {
	Escalate(ctx context.Context, in handoff.EscalateInput) (sqlc.HandoffPackage, error)
}

// StreamEngine streams AG-UI events for a single AI turn.
type StreamEngine interface {
	RunStream(ctx context.Context, input assistant.RunInput) iter.Seq2[assistant.AGUIEvent, error]
}

// PromptABAssignment carries a conversation-sticky online prompt A/B assignment.
type PromptABAssignment struct {
	ExperimentID   string
	Variant        string
	PromptOverride string
}

// PromptABResolver resolves a sticky A/B prompt experiment variant for a live conversation.
type PromptABResolver func(ctx context.Context, workspaceID, conversationID, visitorID uuid.UUID, explicitHint string) (PromptABAssignment, bool)

// Dependencies configures the shared channel turn Orchestrator.
type Dependencies struct {
	ConvSvc       ConversationStore
	Engine        StreamEngine
	HandoffSvc    HandoffEscalator
	OpsProSvc     *opspro.Service
	SettingsSvc   *settings.Service
	AutomationSvc *automation.Service
	Broker        *realtime.Broker
	RunRegistry   *realtime.RunRegistry
	ABResolver    PromptABResolver
}

// EventSink receives streamed AG-UI events and the optional Redis stream offset (>0 when TrackStreamRun is enabled).
type EventSink func(evt assistant.AGUIEvent, offset int64)

// Request describes a normalized inbound customer turn from Web Chat, Embed Widget, or IM channels.
type Request struct {
	WorkspaceID                 uuid.UUID
	ConversationID              uuid.UUID
	ActiveADKSessionID          string
	VisitorID                   uuid.UUID
	BuyerExternalID             string
	ConversationStatus          string
	SkillGroupSlug              string
	Content                     string
	PromptText                  string
	ExtraInstructions           string
	ExplicitAgentProfileID      uuid.UUID
	MessageMetadata             map[string]any
	VisitorEventPayloadExtras   map[string]any
	AssistantEventPayloadExtras map[string]any
	HandoffEntitiesExtras       map[string]any
	HandoffActions              []string
	RunID                       string
	TrackStreamRun              bool
	QueueBurstOnLockContention  bool
	DebounceMs                  int
	OnVisitorPersisted          func(msg sqlc.Message, runID string)
	PreparePrompt               func(ctx context.Context, emit func(assistant.AGUIEvent)) (string, error)
}

// Result summarizes the outcome of an orchestrated visitor turn.
type Result struct {
	RunID                   string
	VisitorMessage          sqlc.Message
	VisitorMessagePersisted bool
	Reply                   string
	RoutedToOperator        bool
	HandoffCreated          bool
	HandoffReason           string
	MessageQueued           bool
	Superseded              bool
	Canceled                bool
	CancelReason            string
}

// Orchestrator executes the single canonical visitor turn lifecycle across Web Chat, Embed Widget, and IM channels:
// persist visitor message -> async memory/insight/automation hooks -> human-handling/trigger routing ->
// run preemption & conversation lock/burst -> ADK streaming -> assistant broadcast.
type Orchestrator struct {
	deps Dependencies
}

// New constructs a turn Orchestrator from deps.
func New(deps Dependencies) *Orchestrator {
	return &Orchestrator{deps: deps}
}

// CancelActiveRun cancels any in-flight AI generation for convID via the configured RunRegistry.
func (o *Orchestrator) CancelActiveRun(ctx context.Context, convID uuid.UUID, reason string) (bool, string) {
	if o == nil || o.deps.RunRegistry == nil || convID == uuid.Nil {
		return false, ""
	}
	return o.deps.RunRegistry.Cancel(ctx, convID, reason)
}

// Execute runs a visitor turn end-to-end and forwards AG-UI events to sink.
func (o *Orchestrator) Execute(ctx context.Context, req Request, sink EventSink) (Result, error) {
	runID := cmp.Or(strings.TrimSpace(req.RunID), uuid.NewString())
	promptText := cmp.Or(strings.TrimSpace(req.PromptText), req.Content)
	convIDStr := req.ConversationID.String()

	convStatus := strings.TrimSpace(req.ConversationStatus)
	activeADKSessionID := strings.TrimSpace(req.ActiveADKSessionID)
	skillGroup := strings.TrimSpace(req.SkillGroupSlug)
	var (
		convLoaded       bool
		contextClearedAt pgtype.Timestamptz
	)
	if (convStatus == "" || activeADKSessionID == "") && o.deps.ConvSvc != nil && req.ConversationID != uuid.Nil {
		conv, err := o.deps.ConvSvc.Get(ctx, req.WorkspaceID, req.ConversationID)
		if err != nil {
			return Result{RunID: runID}, err
		}
		convLoaded = true
		contextClearedAt = conv.ContextClearedAt
		if convStatus == "" {
			convStatus = conv.Status
		}
		activeADKSessionID = cmp.Or(activeADKSessionID, strings.TrimSpace(conv.ActiveAdkSessionID))
		if skillGroup == "" {
			skillGroup = conv.SkillGroupSlug
		}
	}

	var (
		visitorMsg sqlc.Message
		persisted  bool
	)
	if o.deps.ConvSvc != nil {
		msg, err := o.deps.ConvSvc.AppendMessage(
			ctx, req.WorkspaceID, req.ConversationID,
			"visitor", req.VisitorID.String(), req.Content, req.MessageMetadata,
		)
		if err != nil {
			return Result{RunID: runID}, err
		}
		visitorMsg = msg
		persisted = true
	}

	res := Result{
		RunID:                   runID,
		VisitorMessage:          visitorMsg,
		VisitorMessagePersisted: persisted,
	}

	activeProfile, fallbackAllowedTools := o.resolveProfileFailClosed(ctx, req.WorkspaceID, req.ExplicitAgentProfileID, skillGroup)
	// Post-response hooks always receive context.Background() so client disconnects cannot abort background persistence.
	if o.deps.OpsProSvc != nil {
		go o.deps.OpsProSvc.RecordVisitorInsightFromMessage(context.Background(), req.WorkspaceID, req.VisitorID, req.Content)
	}
	if o.deps.AutomationSvc != nil {
		wsID, convID, visitorID := req.WorkspaceID, req.ConversationID, req.VisitorID
		msgContent, sg := req.Content, skillGroup
		settingsSvc := o.deps.SettingsSvc
		autoSvc := o.deps.AutomationSvc
		go func() {
			offHours := false
			if settingsSvc != nil {
				within, _ := settingsSvc.CheckWorkingHours(context.Background(), wsID, time.Now())
				offHours = !within
			}
			autoSvc.EvaluateEvent(context.Background(), automation.EventContext{
				WorkspaceID:    wsID,
				ConversationID: convID,
				VisitorID:      visitorID,
				EventType:      "visitor_message",
				MessageText:    msgContent,
				SkillGroup:     sg,
				OffHours:       offHours,
			})
		}()
	}

	if o.deps.Broker != nil {
		payload := map[string]any{
			"message_id": uuid.UUID(visitorMsg.ID.Bytes).String(),
			"role":       "visitor",
			"content":    req.Content,
			"created_at": visitorMsg.CreatedAt.Time,
		}
		maps.Copy(payload, req.VisitorEventPayloadExtras)
		_ = o.deps.Broker.PublishWorkspace(ctx, req.WorkspaceID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: convIDStr,
			Payload:        payload,
		})
	}

	if req.OnVisitorPersisted != nil {
		req.OnVisitorPersisted(visitorMsg, runID)
	}

	if req.TrackStreamRun && o.deps.Broker != nil {
		_ = o.deps.Broker.StartStreamRun(context.Background(), req.ConversationID, runID)
		defer func() {
			finCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = o.deps.Broker.FinishStreamRun(finCtx, req.ConversationID, runID)
		}()
	}

	emit := func(evt assistant.AGUIEvent) {
		var offset int64
		if req.TrackStreamRun && o.deps.Broker != nil {
			if raw, jErr := evt.ToJSON(); jErr == nil {
				offset, _ = o.deps.Broker.AppendStreamEvent(context.Background(), req.ConversationID, runID, raw)
			}
		}
		if sink != nil {
			sink(evt, offset)
		}
	}

	if convStatus == string(conversation.StatusHumanHandling) {
		res.RoutedToOperator = true
		emit(assistant.NewCustomEvent("ROUTED_TO_OPERATOR", map[string]any{"status": convStatus}))
		emit(assistant.NewRunFinishedEvent(convIDStr, runID, nil))
		return res, nil
	}

	if o.deps.HandoffSvc != nil {
		triggerMatched, hitProfileTrigger := opspro.MatchesHandoffTrigger(activeProfile, req.Content)
		if handoff.IsExplicitHumanRequest(req.Content) || hitProfileTrigger {
			reason := "visitor_requested_human"
			nextStep := "访客主动要求人工服务，请坐席立即接待。"
			actions := []string{"explicit_human_request_guardrail"}
			if hitProfileTrigger {
				reason = "agent_profile_handoff_trigger:" + triggerMatched
				nextStep = i18n.Get(i18n.LocaleZH).Handoff.ProfileTriggerNextStep
				actions = []string{"agent_profile_handoff_trigger"}
			}
			return o.escalateBeforeModel(ctx, req, res, runID, convIDStr, reason, nextStep, actions, nil, emit)
		}
		if activeProfile != nil && activeProfile.MaxTurnsBeforeHandoff > 0 && o.deps.ConvSvc != nil && req.ConversationID != uuid.Nil {
			if !convLoaded {
				if conv, cErr := o.deps.ConvSvc.Get(ctx, req.WorkspaceID, req.ConversationID); cErr == nil {
					contextClearedAt = conv.ContextClearedAt
				}
			}
			if msgs, lErr := o.deps.ConvSvc.ListMessages(ctx, req.WorkspaceID, req.ConversationID); lErr == nil {
				aiTurns := countAITurnsSinceReset(msgs, contextClearedAt)
				if aiTurns >= activeProfile.MaxTurnsBeforeHandoff {
					extra := map[string]any{
						"ai_turns_elapsed":         aiTurns,
						"max_turns_before_handoff": activeProfile.MaxTurnsBeforeHandoff,
						"agent_profile_slug":       activeProfile.Slug,
					}
					return o.escalateBeforeModel(
						ctx,
						req,
						res,
						runID,
						convIDStr,
						"agent_profile_max_turns_exceeded",
						i18n.Get(i18n.LocaleZH).Handoff.MaxTurnsNextStep,
						[]string{"agent_profile_max_turns_guardrail"},
						extra,
						emit,
					)
				}
			}
		}
	}

	lockToken := uuid.NewString()
	// Preempt any in-flight AI run so rapid follow-up messages supersede stale generation
	// and trigger one coherent reply over the full PostgreSQL history.
	preemptedPrev, _ := o.CancelActiveRun(ctx, req.ConversationID, "superseded_by_new_message")
	if o.deps.Broker != nil {
		acquired, lErr := acquireConvLockWithPreempt(ctx, o.deps.Broker, req.ConversationID, lockToken, 60*time.Second, 1500*time.Millisecond)
		if lErr == nil && !acquired {
			if req.QueueBurstOnLockContention {
				_ = o.deps.Broker.EnqueueBurst(ctx, req.ConversationID, promptText)
				res.MessageQueued = true
				emit(assistant.NewCustomEvent("MESSAGE_QUEUED", map[string]any{"queued": true}))
				emit(assistant.NewRunFinishedEvent(convIDStr, runID, nil))
				return res, nil
			}
			res.Superseded = true
			return res, nil
		}
		if lErr == nil && acquired {
			defer func() {
				relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = o.deps.Broker.ReleaseConvLock(relCtx, req.ConversationID, lockToken)
			}()
		}
	}

	runCtx := ctx
	if o.deps.RunRegistry != nil {
		var cleanupRun func()
		runCtx, cleanupRun = o.deps.RunRegistry.Register(ctx, req.ConversationID, runID)
		defer cleanupRun()
	}

	if req.DebounceMs > 0 {
		timer := time.NewTimer(time.Duration(req.DebounceMs) * time.Millisecond)
		select {
		case <-runCtx.Done():
			timer.Stop()
			res.Superseded = true
			return res, nil
		case <-timer.C:
		}
	}

	if o.deps.Engine == nil {
		return res, fmt.Errorf("turn: assistant engine is not configured")
	}

	var customInstructions string
	if o.deps.SettingsSvc != nil {
		if wsCfg, sErr := o.deps.SettingsSvc.Get(runCtx, req.WorkspaceID); sErr == nil && strings.TrimSpace(wsCfg.SystemPrompt) != "" {
			customInstructions = wsCfg.SystemPrompt
		}
	}
	allowedTools := fallbackAllowedTools
	var kbCategories []string
	var skillSlugs []string
	var profileSlug string
	if activeProfile != nil {
		if strings.TrimSpace(activeProfile.SystemPrompt) != "" {
			if customInstructions != "" {
				customInstructions += "\n\n[Active Agent Profile: " + activeProfile.Name + "]\n" + activeProfile.SystemPrompt
			} else {
				customInstructions = activeProfile.SystemPrompt
			}
		}
		if len(activeProfile.AllowedTools) > 0 {
			allowedTools = activeProfile.AllowedTools
		}
		kbCategories = activeProfile.KBCategories
		skillSlugs = activeProfile.SkillSlugs
		profileSlug = activeProfile.Slug
	}
	var abMeta map[string]any
	if o.deps.ABResolver != nil && req.ConversationID != uuid.Nil {
		hint := ""
		if req.MessageMetadata != nil {
			if raw, ok := req.MessageMetadata["ab"].(string); ok {
				hint = raw
			}
		}
		if assignment, ok := o.deps.ABResolver(runCtx, req.WorkspaceID, req.ConversationID, req.VisitorID, hint); ok {
			if strings.TrimSpace(assignment.PromptOverride) != "" {
				customInstructions = assignment.PromptOverride
			}
			abMeta = map[string]any{
				"ab_experiment_id": assignment.ExperimentID,
				"ab_variant":       assignment.Variant,
			}
		}
	}

	if extra := strings.TrimSpace(req.ExtraInstructions); extra != "" {
		if customInstructions != "" {
			customInstructions += "\n\n" + extra
		} else {
			customInstructions = extra
		}
	}

	if req.PreparePrompt != nil {
		if prepared, pErr := req.PreparePrompt(runCtx, emit); pErr == nil && strings.TrimSpace(prepared) != "" {
			promptText = prepared
		}
	}

	currentPrompt := promptText
	coalescePending := preemptedPrev
	var allReplies []string
	for {
		var replyBuf strings.Builder
		canceled := false
		for evt, streamErr := range o.deps.Engine.RunStream(runCtx, assistant.RunInput{
			WorkspaceID:                    req.WorkspaceID,
			ConversationID:                 req.ConversationID,
			ActiveADKSessionID:             activeADKSessionID,
			VisitorID:                      req.VisitorID,
			BuyerExternalID:                req.BuyerExternalID,
			UserMessage:                    currentPrompt,
			Instructions:                   customInstructions,
			AllowedTools:                   allowedTools,
			KBCategories:                   kbCategories,
			SkillSlugs:                     skillSlugs,
			AgentProfileSlug:               profileSlug,
			MetadataExtras:                 abMeta,
			CoalescePendingVisitorMessages: coalescePending,
		}) {
			if reason, ok := realtime.CancelReason(context.Cause(runCtx)); ok {
				canceled = true
				res.Canceled = true
				res.CancelReason = reason
				res.Superseded = reason == "superseded_by_new_message"
				emit(assistant.NewCustomEvent("RUN_CANCELED", map[string]any{"reason": reason, "run_id": runID}))
				emit(assistant.NewRunFinishedEvent(convIDStr, runID, nil))
				break
			}
			switch e := evt.(type) {
			case *aguievents.TextMessageContentEvent:
				if e.Delta != "" {
					replyBuf.WriteString(e.Delta)
				}
			case *aguievents.CustomEvent:
				if e.Name == "HANDOFF_CREATED" {
					res.HandoffCreated = true
					if valMap, ok := e.Value.(map[string]any); ok {
						if r, ok := valMap["reason"].(string); ok && res.HandoffReason == "" {
							res.HandoffReason = r
						}
					}
				}
			}
			emit(evt)
			if streamErr != nil {
				if part := strings.TrimSpace(replyBuf.String()); part != "" {
					allReplies = append(allReplies, part)
				}
				res.Reply = strings.Join(allReplies, "\n")
				return res, streamErr
			}
		}
		if part := strings.TrimSpace(replyBuf.String()); part != "" {
			allReplies = append(allReplies, part)
		}
		res.Reply = strings.Join(allReplies, "\n")

		if canceled {
			return res, nil
		}
		if reason, ok := realtime.CancelReason(context.Cause(runCtx)); ok {
			res.Canceled = true
			res.CancelReason = reason
			res.Superseded = reason == "superseded_by_new_message"
			emit(assistant.NewCustomEvent("RUN_CANCELED", map[string]any{"reason": reason, "run_id": runID}))
			emit(assistant.NewRunFinishedEvent(convIDStr, runID, nil))
			return res, nil
		}

		if o.deps.Broker != nil && (req.TrackStreamRun || strings.TrimSpace(replyBuf.String()) != "") {
			payload := map[string]any{
				"role":      "assistant",
				"run_id":    runID,
				"timestamp": time.Now().UnixMilli(),
			}
			maps.Copy(payload, req.AssistantEventPayloadExtras)
			maps.Copy(payload, abMeta)
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = o.deps.Broker.PublishWorkspace(pubCtx, req.WorkspaceID, realtime.Event{
				Type:           "ASSISTANT_MESSAGE",
				ConversationID: convIDStr,
				Payload:        payload,
			})
			cancel()
		}

		if !req.QueueBurstOnLockContention || o.deps.Broker == nil {
			return res, nil
		}
		queued, qErr := o.deps.Broker.DrainBurst(ctx, req.ConversationID)
		if qErr != nil || len(queued) == 0 {
			return res, nil
		}
		currentPrompt = strings.Join(queued, "\n")
		coalescePending = false
	}
}

// acquireConvLockWithPreempt tries to acquire the per-conversation Redis lock, retrying briefly
// so a just-preempted AI run has time to unwind and release its lock before falling back to burst queueing.
func acquireConvLockWithPreempt(ctx context.Context, broker *realtime.Broker, convID uuid.UUID, token string, ttl, waitBudget time.Duration) (bool, error) {
	if broker == nil {
		return true, nil
	}
	acquired, err := broker.AcquireConvLock(ctx, convID, token, ttl)
	if err != nil || acquired || waitBudget <= 0 {
		return acquired, err
	}
	deadline := time.Now().Add(waitBudget)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
			acquired, err = broker.AcquireConvLock(ctx, convID, token, ttl)
			if err != nil || acquired {
				return acquired, err
			}
		}
	}
	return false, nil
}

func (o *Orchestrator) escalateBeforeModel(
	ctx context.Context,
	req Request,
	res Result,
	runID, convIDStr, reason, nextStep string,
	defaultActions []string,
	extraEntities map[string]any,
	emit func(assistant.AGUIEvent),
) (Result, error) {
	o.CancelActiveRun(ctx, req.ConversationID, "handoff_requested")
	actions := defaultActions
	if len(req.HandoffActions) > 0 {
		actions = req.HandoffActions
	}
	entities := map[string]any{"buyer_external_id": req.BuyerExternalID}
	maps.Copy(entities, req.HandoffEntitiesExtras)
	maps.Copy(entities, extraEntities)

	pkg, hErr := o.deps.HandoffSvc.Escalate(ctx, handoff.EscalateInput{
		WorkspaceID:       req.WorkspaceID,
		ConversationID:    req.ConversationID,
		Reason:            reason,
		Intent:            req.Content,
		VerifiedEntities:  entities,
		ActionsTaken:      actions,
		SuggestedNextStep: nextStep,
	})
	if hErr != nil {
		emit(assistant.NewRunErrorEvent(runID, hErr.Error()))
		return res, hErr
	}
	res.HandoffCreated = true
	res.HandoffReason = pkg.Reason
	emit(assistant.NewCustomEvent("HANDOFF_CREATED", map[string]any{
		"handoff_package_id":  uuid.UUID(pkg.ID.Bytes).String(),
		"reason":              pkg.Reason,
		"intent":              pkg.Intent,
		"suggested_next_step": pkg.SuggestedNextStep,
	}))
	emit(assistant.NewRunFinishedEvent(convIDStr, runID, nil))
	return res, nil
}

func countAITurnsSinceReset(msgs []sqlc.Message, contextClearedAt pgtype.Timestamptz) int {
	turns := 0
	for _, m := range msgs {
		if contextClearedAt.Valid && m.CreatedAt.Valid && !m.CreatedAt.Time.After(contextClearedAt.Time) {
			continue
		}
		switch m.Role {
		case "operator":
			turns = 0
		case "system":
			if isTurnResetSystemEvent(m.Metadata) {
				turns = 0
			}
		case "assistant":
			turns++
		}
	}
	return turns
}

func isTurnResetSystemEvent(rawMeta []byte) bool {
	if len(rawMeta) == 0 {
		return false
	}
	var meta map[string]any
	if json.Unmarshal(rawMeta, &meta) != nil {
		return false
	}
	ev, _ := meta["event"].(string)
	return ev == "context_cleared" || ev == "resolved"
}
