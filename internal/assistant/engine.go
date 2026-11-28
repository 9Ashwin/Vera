package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/9Ashwin/relaydesk/internal/conversation"
	"github.com/9Ashwin/relaydesk/internal/telemetry"
	"github.com/google/uuid"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/agent/harness/toolautocall"
	"github.com/microsoft/agent-framework-go/message"
	"github.com/microsoft/agent-framework-go/provider/openaiprovider"
	"github.com/microsoft/agent-framework-go/tool"
)

// AGUIEvent is a standard AG-UI Server-Sent Event payload streamed to /chat and /desk.
type AGUIEvent struct {
	Type           string         `json:"type"`
	ThreadID       string         `json:"threadId,omitempty"`
	RunID          string         `json:"runId,omitempty"`
	MessageID      string         `json:"messageId,omitempty"`
	Role           string         `json:"role,omitempty"`
	Delta          string         `json:"delta,omitempty"`
	ToolCallID     string         `json:"toolCallId,omitempty"`
	ToolCallName   string         `json:"toolCallName,omitempty"`
	Name           string         `json:"name,omitempty"`
	Value          map[string]any `json:"value,omitempty"`
	Message        string         `json:"message,omitempty"`
	Timestamp      int64          `json:"timestamp"`
}

// RunInput carries per-turn context for executing the MAF Assistant.
type RunInput struct {
	WorkspaceID     uuid.UUID
	ConversationID  uuid.UUID
	VisitorID       uuid.UUID
	BuyerExternalID string
	UserMessage     string
	Tools           []tool.Tool
	ContextProviders []agent.ContextProvider
	FuncMiddlewares []agent.FunctionInvocationMiddleware
	Middlewares     []agent.Middleware
	Instructions    string
}

// RunOutcome summarizes a completed Assistant run for metrics and state updates.
type RunOutcome struct {
	RunID            string
	ModelSlot        ModelSlot
	ModelName        string
	AssistantText    string
	PromptTokens     int
	CompletionTokens int
	ToolCalls        int
	LatencyMs        int64
	Status           string // resolved | handed_off | awaiting_approval | failed
}

// RunObserver is an optional hook called when an Assistant turn completes (used by Ticket 08 metrics).
type RunObserver func(ctx context.Context, input RunInput, outcome RunOutcome)

// FallbackResult is returned by an optional deterministic fallback handler when all LLM providers fail.
type FallbackResult struct {
	Handled         bool
	RuleName        string
	ResponseText    string
	MenuOptions     []string
	EscalateToHuman bool
	HandoffPayload  map[string]any
}

// FallbackHandler evaluates deterministic degradation rules (keyword -> menu -> handoff) when LLM calls fail.
type FallbackHandler func(ctx context.Context, input RunInput, cause error) (FallbackResult, error)

// Engine orchestrates the MAF Assistant, Model Router, PG HistoryProvider, and AG-UI event streaming.
type Engine struct {
	router          *ModelRouter
	convSvc         *conversation.Service
	baseTools       []tool.Tool
	ctxProvs        []agent.ContextProvider
	funcMWs         []agent.FunctionInvocationMiddleware
	agentMWs        []agent.Middleware
	observer        RunObserver
	fallbackHandler FallbackHandler
}

func NewEngine(router *ModelRouter, convSvc *conversation.Service) *Engine {
	return &Engine{
		router:  router,
		convSvc: convSvc,
	}
}

// RegisterTool adds a tool available to every Assistant turn.
func (e *Engine) RegisterTool(t tool.Tool) {
	e.baseTools = append(e.baseTools, t)
}

// RegisterContextProvider adds a MAF ContextProvider (e.g. textsearch RAG, fsskills SOP).
func (e *Engine) RegisterContextProvider(cp agent.ContextProvider) {
	e.ctxProvs = append(e.ctxProvs, cp)
}

// RegisterFunctionMiddleware adds a MAF FunctionInvocationMiddleware (e.g. guardrails, ledger).
func (e *Engine) RegisterFunctionMiddleware(mw agent.FunctionInvocationMiddleware) {
	e.funcMWs = append(e.funcMWs, mw)
}

// RegisterMiddleware adds an agent-level MAF Middleware (e.g. otelprovider, toolapproval).
func (e *Engine) RegisterMiddleware(mw agent.Middleware) {
	e.agentMWs = append(e.agentMWs, mw)
}

// SetObserver sets the post-run observer for metrics recording.
func (e *Engine) SetObserver(obs RunObserver) {
	e.observer = obs
}

// SetFallbackHandler sets the deterministic degradation chain invoked when all LLM providers fail.
func (e *Engine) SetFallbackHandler(fn FallbackHandler) {
	e.fallbackHandler = fn
}

const defaultSystemInstructions = `You are RelayDesk Assistant, a professional e-commerce after-sales customer support specialist.
Follow these strict rules:
1. Respond concisely, politely, and accurately in the Visitor's language (default Chinese) using clean Markdown (bold key points, bullet lists).
2. Distinguish between two request types:
   - Pure policy / FAQ questions (e.g. 运费险规则、七天无理由条件、破损理赔、发票规则): answer directly and completely using the retrieved Official Knowledge Base Context (structure: 核心结论 + 政策依据 + 操作建议). Do NOT ask for an order_id unless the Visitor explicitly asks to operate on a specific order.
   - Order-specific inquiries or after-sales actions (query order/shipping, refund, return): call query_order / query_shipping first, then follow the matching Operating Procedure skill and always respect Confirmation (<=500 CNY) / Approval (>500 CNY) boundaries.
3. Never fabricate order numbers, tracking numbers, refund approvals, or extra cash compensation outside official policy.
4. If no official policy matches an out-of-scope question, state clearly that you cannot make unofficial promises and offer to connect to a human Operator via escalate_to_human.`

// RunStream executes one Assistant turn and yields AG-UI SSE events.
func (e *Engine) RunStream(ctx context.Context, input RunInput) iter.Seq2[AGUIEvent, error] {
	return func(yield func(AGUIEvent, error) bool) {
		start := time.Now()
		runID := uuid.NewString()
		threadID := input.ConversationID.String()
		msgID := uuid.NewString()

		slot, modelName := e.router.Resolve(SlotPrimary)
		traceName := "visitor-chat-turn"
		tags := []string{"feature:chat", "slot:" + string(slot)}
		if input.Instructions != "" {
			traceName = "eval-case-run"
			tags = []string{"feature:eval", "slot:" + string(slot)}
		}
		spanCtx, rootSpan := telemetry.StartObservation(ctx, telemetry.TraceMeta{
			Name:      traceName,
			SessionID: threadID,
			UserID:    input.BuyerExternalID,
			Input:     input.UserMessage,
			Tags:      tags,
			ObsType:   "agent",
			ModelName: modelName,
		})
		traceID := telemetry.TraceID(spanCtx)

		if !yield(AGUIEvent{
			Type:      "RUN_STARTED",
			ThreadID:  threadID,
			RunID:     runID,
			Timestamp: time.Now().UnixMilli(),
		}, nil) {
			telemetry.FinishObservation(rootSpan, "", modelName, 0, 0, nil)
			return
		}

		outcomeStatus := "resolved"
		var recordedCitations []map[string]any
		var recordedCards []map[string]any
		seenCardKeys := make(map[string]bool)
		turnCtx := WithTurnContext(spanCtx, TurnContext{
			WorkspaceID:     input.WorkspaceID,
			ConversationID:  input.ConversationID,
			VisitorID:       input.VisitorID,
			BuyerExternalID: input.BuyerExternalID,
			EmitCustom: func(name string, value map[string]any) {
				_ = yield(AGUIEvent{
					Type:      "CUSTOM",
					ThreadID:  threadID,
					RunID:     runID,
					Name:      name,
					Value:     value,
					Timestamp: time.Now().UnixMilli(),
				}, nil)
			},
			SetOutcome: func(status string) {
				outcomeStatus = status
			},
			RecordCitations: func(c []map[string]any) {
				recordedCitations = c
			},
			RecordCard: func(card map[string]any) {
				if card == nil {
					return
				}
				key := fmt.Sprintf("%v:%v", card["type"], card["order_id"])
				if seenCardKeys[key] {
					return
				}
				seenCardKeys[key] = true
				recordedCards = append(recordedCards, card)
				_ = yield(AGUIEvent{
					Type:      "CUSTOM",
					ThreadID:  threadID,
					RunID:     runID,
					Name:      "RICH_CARD",
					Value:     card,
					Timestamp: time.Now().UnixMilli(),
				}, nil)
			},
		})

		text, reasoningText, toolSteps, usageIn, usageOut, toolCount, runErr := e.executeWithModel(turnCtx, input, modelName, threadID, runID, msgID, yield)

		// Automatic failover to fallback slot when primary fails before emitting content.
		if runErr != nil && slot == SlotPrimary && text == "" && e.router.FallbackModel() != "" {
			e.router.RecordPrimaryFailure()
			slot = SlotFallback
			modelName = e.router.FallbackModel()
			text, reasoningText, toolSteps, usageIn, usageOut, toolCount, runErr = e.executeWithModel(turnCtx, input, modelName, threadID, runID, msgID, yield)
		} else if runErr == nil && slot == SlotPrimary {
			e.router.RecordPrimarySuccess()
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
			Status:           outcomeStatus,
		}

		if runErr != nil {
			// Deterministic degradation chain: keyword rule -> guided menu -> human handoff.
			if e.fallbackHandler != nil && text == "" {
				if fb, fbErr := e.fallbackHandler(ctx, input, runErr); fbErr == nil && fb.Handled {
					fbText := strings.TrimSpace(fb.ResponseText)
					if fbText != "" {
						_ = yield(AGUIEvent{Type: "TEXT_MESSAGE_START", ThreadID: threadID, RunID: runID, MessageID: msgID, Role: "assistant", Timestamp: time.Now().UnixMilli()}, nil)
						_ = yield(AGUIEvent{Type: "TEXT_MESSAGE_CONTENT", ThreadID: threadID, RunID: runID, MessageID: msgID, Delta: fbText, Timestamp: time.Now().UnixMilli()}, nil)
						_ = yield(AGUIEvent{Type: "TEXT_MESSAGE_END", ThreadID: threadID, RunID: runID, MessageID: msgID, Timestamp: time.Now().UnixMilli()}, nil)
					}
					_ = yield(AGUIEvent{
						Type:     "CUSTOM",
						ThreadID: threadID,
						RunID:    runID,
						Name:     "FALLBACK_APPLIED",
						Value: map[string]any{
							"rule_name":         fb.RuleName,
							"menu_options":      fb.MenuOptions,
							"escalate_to_human": fb.EscalateToHuman,
						},
						Timestamp: time.Now().UnixMilli(),
					}, nil)
					if fb.HandoffPayload != nil {
						_ = yield(AGUIEvent{
							Type:      "CUSTOM",
							ThreadID:  threadID,
							RunID:     runID,
							Name:      "HANDOFF_CREATED",
							Value:     fb.HandoffPayload,
							Timestamp: time.Now().UnixMilli(),
						}, nil)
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
						_, _ = e.convSvc.AppendMessage(ctx, input.WorkspaceID, input.ConversationID, "assistant", "assistant", fbText, meta)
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
					telemetry.FinishObservation(rootSpan, fbText, "deterministic_fallback", 0, 0, nil)
					_ = yield(AGUIEvent{
						Type:     "RUN_FINISHED",
						ThreadID: threadID,
						RunID:    runID,
						Value: map[string]any{
							"model_slot":    "fallback_rule",
							"fallback_rule": fb.RuleName,
							"latency_ms":    outcome.LatencyMs,
						},
						Timestamp: time.Now().UnixMilli(),
					}, nil)
					return
				}
			}

			outcome.Status = "failed"
			if e.observer != nil {
				e.observer(spanCtx, input, outcome)
			}
			telemetry.FinishObservation(rootSpan, text, modelName, usageIn, usageOut, runErr)
			_ = yield(AGUIEvent{
				Type:      "RUN_ERROR",
				ThreadID:  threadID,
				RunID:     runID,
				Message:   runErr.Error(),
				Timestamp: time.Now().UnixMilli(),
			}, runErr)
			return
		}

		if strings.TrimSpace(text) != "" {
			meta := map[string]any{
				"run_id":     runID,
				"trace_id":   traceID,
				"model_slot": string(slot),
				"model_name": modelName,
				"latency_ms": outcome.LatencyMs,
			}
			if strings.TrimSpace(reasoningText) != "" {
				meta["reasoning"] = reasoningText
			}
			if len(toolSteps) > 0 {
				meta["tool_steps"] = toolSteps
			}
			if len(recordedCitations) > 0 {
				meta["citations"] = recordedCitations
			}
			if len(recordedCards) > 0 {
				meta["cards"] = recordedCards
			}
			_, _ = e.convSvc.AppendMessage(ctx, input.WorkspaceID, input.ConversationID, "assistant", "assistant", text, meta)
		}

		if e.observer != nil {
			e.observer(spanCtx, input, outcome)
		}
		telemetry.FinishObservation(rootSpan, text, modelName, usageIn, usageOut, nil)

		_ = yield(AGUIEvent{
			Type:      "RUN_FINISHED",
			ThreadID:  threadID,
			RunID:     runID,
			Value: map[string]any{
				"model_slot": string(slot),
				"model_name": modelName,
				"latency_ms": outcome.LatencyMs,
			},
			Timestamp: time.Now().UnixMilli(),
		}, nil)
	}
}

func (e *Engine) executeWithModel(
	ctx context.Context,
	input RunInput,
	modelName, threadID, runID, msgID string,
	yield func(AGUIEvent, error) bool,
) (fullText, reasoningText string, toolSteps []map[string]any, promptTokens, completionTokens, toolCalls int, err error) {
	instructions := defaultSystemInstructions
	if input.Instructions != "" {
		instructions = input.Instructions
	}
	if input.BuyerExternalID != "" {
		instructions += fmt.Sprintf("\nCurrent local date: %s\nCurrent verified Visitor external_id: %s", time.Now().Format("2006-01-02"), input.BuyerExternalID)
	}

	allTools := make([]tool.Tool, 0, len(e.baseTools)+len(input.Tools))
	allTools = append(allTools, e.baseTools...)
	allTools = append(allTools, input.Tools...)

	allCtxProvs := make([]agent.ContextProvider, 0, len(e.ctxProvs)+len(input.ContextProviders))
	allCtxProvs = append(allCtxProvs, e.ctxProvs...)
	allCtxProvs = append(allCtxProvs, input.ContextProviders...)

	allFuncMWs := make([]agent.FunctionInvocationMiddleware, 0, len(e.funcMWs)+len(input.FuncMiddlewares))
	allFuncMWs = append(allFuncMWs, e.funcMWs...)
	allFuncMWs = append(allFuncMWs, input.FuncMiddlewares...)

	allMWs := make([]agent.Middleware, 0, len(e.agentMWs)+len(input.Middlewares))
	allMWs = append(allMWs, e.agentMWs...)
	allMWs = append(allMWs, input.Middlewares...)

	a := openaiprovider.NewChatCompletionsAgent(e.router.Client(), openaiprovider.AgentConfig{
		Config: agent.Config{
			Name:                                    "RelayDeskAssistant",
			HistoryProvider:                         NewPGHistoryProvider(e.convSvc, input.WorkspaceID, input.ConversationID),
			RequirePerServiceCallHistoryPersistence: true,
			Tools:                                   allTools,
			ContextProviders:                        allCtxProvs,
			FunctionMiddlewares:                     allFuncMWs,
			Middlewares:                             allMWs,
		},
		ToolAutoCall: &toolautocall.Config{
			MaximumIterationsPerRequest: new(8),
		},
		Instructions: instructions,
		Model:        modelName,
	})

	session, err := a.CreateSession(ctx)
	if err != nil {
		return "", "", nil, 0, 0, 0, fmt.Errorf("create agent session: %w", err)
	}

	var sb strings.Builder
	var rsb strings.Builder
	toolStarts := make(map[string]time.Time)
	toolIdx := make(map[string]int)
	startedText := false

	for upd, iterErr := range a.RunText(ctx, input.UserMessage, agent.WithSession(session), agent.Stream(true)) {
		if iterErr != nil {
			return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, iterErr
		}
		if upd == nil {
			continue
		}
		for _, c := range upd.Contents {
			switch ct := c.(type) {
			case *message.TextReasoningContent:
				if ct.Text == "" {
					continue
				}
				rsb.WriteString(ct.Text)
				if !yield(AGUIEvent{
					Type:      "CUSTOM",
					ThreadID:  threadID,
					RunID:     runID,
					Name:      "REASONING_DELTA",
					Delta:     ct.Text,
					Timestamp: time.Now().UnixMilli(),
				}, nil) {
					return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, nil
				}
			case *message.TextContent:
				if ct.Text == "" {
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
						return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, nil
					}
				}
				sb.WriteString(ct.Text)
				if !yield(AGUIEvent{
					Type:      "TEXT_MESSAGE_CONTENT",
					ThreadID:  threadID,
					RunID:     runID,
					MessageID: msgID,
					Delta:     ct.Text,
					Timestamp: time.Now().UnixMilli(),
				}, nil) {
					return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, nil
				}
			case *message.FunctionCallContent:
				toolCalls++
				toolStarts[ct.CallID] = time.Now()
				toolIdx[ct.CallID] = len(toolSteps)
				toolSteps = append(toolSteps, map[string]any{
					"call_id": ct.CallID,
					"name":    ct.Name,
					"status":  "running",
				})
				if !yield(AGUIEvent{
					Type:         "TOOL_CALL_START",
					ThreadID:     threadID,
					RunID:        runID,
					ToolCallID:   ct.CallID,
					ToolCallName: ct.Name,
					Timestamp:    time.Now().UnixMilli(),
				}, nil) {
					return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, nil
				}
			case *message.FunctionResultContent:
				if idx, ok := toolIdx[ct.CallID]; ok {
					toolSteps[idx]["status"] = "done"
					if st, ok2 := toolStarts[ct.CallID]; ok2 {
						toolSteps[idx]["duration_ms"] = time.Since(st).Milliseconds()
					}
				}
				if !yield(AGUIEvent{
					Type:       "TOOL_CALL_END",
					ThreadID:   threadID,
					RunID:      runID,
					ToolCallID: ct.CallID,
					Timestamp:  time.Now().UnixMilli(),
				}, nil) {
					return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, nil
				}
			case *message.UsageContent:
				promptTokens += int(ct.Details.InputTokenCount)
				completionTokens += int(ct.Details.OutputTokenCount)
			}
		}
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

	return sb.String(), rsb.String(), toolSteps, promptTokens, completionTokens, toolCalls, nil
}

// MarshalSSE formats an AGUIEvent as an SSE data frame.
func (e AGUIEvent) MarshalSSE() ([]byte, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "data: %s\n\n", b), nil
}
