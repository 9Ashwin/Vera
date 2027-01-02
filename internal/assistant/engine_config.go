package assistant

import (
	"context"
	"slices"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

// ModelSlot identifies a logical model routing role.
type ModelSlot string

const (
	SlotPrimary  ModelSlot = "primary"
	SlotFallback ModelSlot = "fallback"
)

// RunInput carries per-turn context for executing the Assistant runtime.
type RunInput struct {
	WorkspaceID                    uuid.UUID
	ConversationID                 uuid.UUID
	ActiveADKSessionID             string
	VisitorID                      uuid.UUID
	BuyerExternalID                string
	UserMessage                    string
	Tools                          []Tool
	AllowedTools                   []string
	KBCategories                   []string
	SkillSlugs                     []string
	AgentProfileSlug               string
	ContextProviders               []ContextProvider
	Instructions                   string
	SkillOverrides                 map[string]string
	ExtraKBContext                 string
	MetadataExtras                 map[string]any
	CoalescePendingVisitorMessages bool
	IsEval                         bool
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
	TTFTMs           int64
	Status           string // resolved | handed_off | awaiting_approval | failed
	CacheHit         bool
}

// RunObserver is an optional hook called when an Assistant turn completes.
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

// MCPToolsetsProvider builds per-turn ADK MCP toolsets and returns an idempotent cleanup hook.
type MCPToolsetsProvider func(ctx context.Context, workspaceID uuid.UUID) ([]tool.Toolset, func(), error)

// Engine orchestrates the ADK-Go v2 Assistant runner, ResilientRouter, runtime fence, persistent ADK sessions, and AG-UI event streaming.
type Engine struct {
	router                   *adkruntime.ResilientRouter
	convSvc                  ConversationStore
	fenceSvc                 *runtimefence.Service
	baseTools                []Tool
	ctxProvs                 []ContextProvider
	approvalGate             adkruntime.ApprovalGate
	skillSourceFactory       func(workspaceID uuid.UUID) skill.Source
	wsAPIToolsProvider       func(ctx context.Context, workspaceID uuid.UUID) ([]tool.Tool, error)
	mcpToolsetsProvider      MCPToolsetsProvider
	adkSessionSvc            session.Service
	adkMemorySvc             memory.Service
	guardPolicyProvider      GuardPolicyProvider
	pendingApprovalsProvider PendingApprovalsProvider
	autoEscalator            AutoEscalator
	guardAuditRecorder       GuardAuditRecorder
	quotaChecker             QuotaChecker
	semanticCache            SemanticCacheStore
	observer                 RunObserver
	fallbackHandler          FallbackHandler
	replaySkillOverrides     map[string]string
	replayExtraKBContext     string
}

// NewEngine creates an ADK-Go v2 Assistant Engine over router and convSvc.
func NewEngine(router *adkruntime.ResilientRouter, convSvc ConversationStore) *Engine {
	return &Engine{
		router:  router,
		convSvc: convSvc,
	}
}

// EngineOptions configures optional runtime collaborators on Engine in a single call.
type EngineOptions struct {
	FenceService              *runtimefence.Service
	ADKSessionService         session.Service
	ADKMemoryService          memory.Service
	ApprovalGate              adkruntime.ApprovalGate
	SkillSourceFactory        func(workspaceID uuid.UUID) skill.Source
	WorkspaceAPIToolsProvider func(ctx context.Context, workspaceID uuid.UUID) ([]tool.Tool, error)
	MCPToolsetsProvider       MCPToolsetsProvider
	Observer                  RunObserver
	FallbackHandler           FallbackHandler
	GuardPolicyProvider       GuardPolicyProvider
	PendingApprovalsProvider  PendingApprovalsProvider
	AutoEscalator             AutoEscalator
	GuardAuditRecorder        GuardAuditRecorder
	QuotaChecker              QuotaChecker
	SemanticCache             SemanticCacheStore
}

// Configure wires non-nil runtime collaborators onto Engine.
func (e *Engine) Configure(opts EngineOptions) {
	if opts.FenceService != nil {
		e.fenceSvc = opts.FenceService
	}
	if opts.ADKSessionService != nil {
		e.adkSessionSvc = opts.ADKSessionService
	}
	if opts.ADKMemoryService != nil {
		e.adkMemorySvc = opts.ADKMemoryService
	}
	if opts.ApprovalGate != nil {
		e.approvalGate = opts.ApprovalGate
	}
	if opts.SkillSourceFactory != nil {
		e.skillSourceFactory = opts.SkillSourceFactory
	}
	if opts.WorkspaceAPIToolsProvider != nil {
		e.wsAPIToolsProvider = opts.WorkspaceAPIToolsProvider
	}
	if opts.MCPToolsetsProvider != nil {
		e.mcpToolsetsProvider = opts.MCPToolsetsProvider
	}
	if opts.Observer != nil {
		e.observer = opts.Observer
	}
	if opts.FallbackHandler != nil {
		e.fallbackHandler = opts.FallbackHandler
	}
	if opts.GuardPolicyProvider != nil {
		e.guardPolicyProvider = opts.GuardPolicyProvider
	}
	if opts.PendingApprovalsProvider != nil {
		e.pendingApprovalsProvider = opts.PendingApprovalsProvider
	}
	if opts.AutoEscalator != nil {
		e.autoEscalator = opts.AutoEscalator
	}
	if opts.GuardAuditRecorder != nil {
		e.guardAuditRecorder = opts.GuardAuditRecorder
	}
	if opts.QuotaChecker != nil {
		e.quotaChecker = opts.QuotaChecker
	}
	if opts.SemanticCache != nil {
		e.semanticCache = opts.SemanticCache
	}
}

// ReplayCloneOptions overrides collaborators on an isolated Safe Mock Replay Engine cloned from a base Engine.
type ReplayCloneOptions struct {
	AutoEscalator  AutoEscalator
	SkillOverrides map[string]string
	ExtraKBContext string
}

// CloneForReplay creates an isolated Engine backed by convStore that preserves read-only
// context providers, skill sources, workspace API tools, and guard policies while intentionally omitting
// external MCP toolsets, write approval gates, runtime fences, semantic caches, persistent observers,
// and fallback handlers.
func (e *Engine) CloneForReplay(convStore ConversationStore, opts ReplayCloneOptions) *Engine {
	clone := NewEngine(e.router, convStore)
	clone.ctxProvs = slices.Clone(e.ctxProvs)
	clone.skillSourceFactory = e.skillSourceFactory
	clone.wsAPIToolsProvider = e.wsAPIToolsProvider
	clone.guardPolicyProvider = e.guardPolicyProvider
	clone.pendingApprovalsProvider = e.pendingApprovalsProvider
	clone.adkSessionSvc = session.InMemoryService()
	clone.autoEscalator = opts.AutoEscalator
	clone.replaySkillOverrides = opts.SkillOverrides
	clone.replayExtraKBContext = opts.ExtraKBContext
	return clone
}

// Router returns the underlying ADK ResilientRouter.
func (e *Engine) Router() *adkruntime.ResilientRouter {
	return e.router
}

// BaseTools returns a shallow clone of all registered base tools.
func (e *Engine) BaseTools() []Tool {
	return slices.Clone(e.baseTools)
}

// ContextProviders returns a shallow clone of all registered base context providers.
func (e *Engine) ContextProviders() []ContextProvider {
	return slices.Clone(e.ctxProvs)
}

// DefaultSystemPrompt returns Vera's canonical customer-support system instructions.
func DefaultSystemPrompt() string {
	return defaultSystemInstructions
}

// RegisterTool adds a tool available to every Assistant turn.
func (e *Engine) RegisterTool(t Tool) {
	e.baseTools = append(e.baseTools, t)
}

// RegisterContextProvider adds a ContextProvider (e.g. RAG policy retrieval).
func (e *Engine) RegisterContextProvider(cp ContextProvider) {
	e.ctxProvs = append(e.ctxProvs, cp)
}

// SetApprovalGate wires the single authoritative ADK BeforeToolCallback gate used for write-tool
// ownership verification and two-tier approval pause.
func (e *Engine) SetApprovalGate(gate adkruntime.ApprovalGate) {
	e.approvalGate = gate
}

// ApprovalGate returns the configured ADK ApprovalGate (nil if unset).
func (e *Engine) ApprovalGate() adkruntime.ApprovalGate {
	return e.approvalGate
}

func (e *Engine) loadTurnPolicy(ctx context.Context, workspaceID uuid.UUID) TurnGuardPolicy {
	if e.guardPolicyProvider != nil && workspaceID != uuid.Nil {
		return e.guardPolicyProvider(ctx, workspaceID)
	}
	return TurnGuardPolicy{KBGeneration: 1}
}

func (e *Engine) recordGuardAudit(ctx context.Context, input RunInput, action string, meta map[string]any) {
	if e.guardAuditRecorder == nil || input.WorkspaceID == uuid.Nil {
		return
	}
	actorType := "system"
	actorID := "assistant-guard"
	if input.VisitorID != uuid.Nil {
		actorID = input.VisitorID.String()
	}
	targetID := ""
	if input.ConversationID != uuid.Nil {
		targetID = input.ConversationID.String()
	}
	_ = e.guardAuditRecorder(ctx, input.WorkspaceID, actorType, actorID, action, "conversation", targetID, meta)
}
