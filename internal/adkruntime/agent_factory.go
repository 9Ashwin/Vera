package adkruntime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/agent/workflowagents/sequentialagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
	"google.golang.org/adk/v2/tool/toolsearch"
	"google.golang.org/adk/v2/tool/toolutils"
	"google.golang.org/genai"
)

// DefaultAppName is the pinned deployment-level ADK application name exposed on
// ADK REST (/apps/vera/app-info, /list-apps) and A2A routes.
const DefaultAppName = "vera"

// ToolSpec defines a Vera tool (static commerce/KB/handoff tool or dynamic workspace HTTP API tool)
// adapted into a first-class ADK tool.Tool via NewToolAdapter.
type ToolSpec struct {
	Name             string
	Description      string
	JSONSchema       json.RawMessage
	ReadOnly         bool
	RequiresApproval bool
	IsLongRunning    bool
	Execute          func(ctx context.Context, args json.RawMessage) (string, error)
}

// ToolAdapter bridges Vera's ToolSpec into ADK's tool.Tool, FunctionTool, RequestProcessor,
// and ReadOnlyTool interfaces so both static tools and dynamic JSON-schema workspace API tools work natively.
type ToolAdapter struct {
	spec       ToolSpec
	schemaMap  map[string]any
	declSchema *genai.FunctionDeclaration
}

var (
	_ tool.Tool      = (*ToolAdapter)(nil)
	_ toolutils.Tool = (*ToolAdapter)(nil)
	_ ReadOnlyTool   = (*ToolAdapter)(nil)
)

// NewToolAdapter validates spec and returns an ADK-compatible ToolAdapter.
func NewToolAdapter(spec ToolSpec) (*ToolAdapter, error) {
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return nil, errors.New("adkruntime: tool name is required")
	}
	if IsForbiddenToolName(name) {
		return nil, fmt.Errorf("%w: cannot register tool %q", ErrForbiddenTool, name)
	}
	if spec.Execute == nil {
		return nil, fmt.Errorf("adkruntime: tool %q requires Execute func", name)
	}
	spec.Name = name

	schemaMap := map[string]any{
		"type":       "object",
		"properties": map[string]any{},
	}
	if len(spec.JSONSchema) > 0 {
		var parsed map[string]any
		if err := json.Unmarshal(spec.JSONSchema, &parsed); err != nil {
			return nil, fmt.Errorf("adkruntime: tool %q has invalid JSONSchema: %w", name, err)
		}
		if len(parsed) > 0 {
			if _, hasType := parsed["type"]; !hasType {
				parsed["type"] = "object"
			}
			schemaMap = parsed
		}
	}

	decl := &genai.FunctionDeclaration{
		Name:                 spec.Name,
		Description:          spec.Description,
		ParametersJsonSchema: schemaMap,
	}

	return &ToolAdapter{
		spec:       spec,
		schemaMap:  schemaMap,
		declSchema: decl,
	}, nil
}

// Name implements tool.Tool.
func (a *ToolAdapter) Name() string { return a.spec.Name }

// Description implements tool.Tool.
func (a *ToolAdapter) Description() string { return a.spec.Description }

// IsLongRunning implements tool.Tool.
func (a *ToolAdapter) IsLongRunning() bool { return a.spec.IsLongRunning }

// IsReadOnly implements ReadOnlyTool for per-invocation guardrail deduplication.
func (a *ToolAdapter) IsReadOnly() bool { return a.spec.ReadOnly }

// RequiresApproval reports whether the tool is marked as a mutating/approval-gated action.
func (a *ToolAdapter) RequiresApproval() bool { return a.spec.RequiresApproval }

// Declaration implements ADK's FunctionTool declaration surface.
func (a *ToolAdapter) Declaration() *genai.FunctionDeclaration {
	return a.declSchema
}

// ProcessRequest packs this tool's function declaration into req.
func (a *ToolAdapter) ProcessRequest(_ agent.Context, req *model.LLMRequest) error {
	return toolutils.PackTool(req, a)
}

// Run executes the underlying Vera tool handler and normalizes its output into map[string]any.
func (a *ToolAdapter) Run(ctx agent.Context, args any) (map[string]any, error) {
	var rawArgs json.RawMessage
	switch v := args.(type) {
	case nil:
		rawArgs = json.RawMessage(`{}`)
	case json.RawMessage:
		if len(v) == 0 {
			rawArgs = json.RawMessage(`{}`)
		} else {
			rawArgs = v
		}
	case []byte:
		if len(v) == 0 {
			rawArgs = json.RawMessage(`{}`)
		} else {
			rawArgs = json.RawMessage(v)
		}
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			rawArgs = json.RawMessage(`{}`)
		} else {
			rawArgs = json.RawMessage(trimmed)
		}
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("adkruntime: marshal args for tool %q: %w", a.spec.Name, err)
		}
		rawArgs = b
	}

	out, err := a.spec.Execute(ctx, rawArgs)
	if err != nil {
		return nil, err
	}

	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return map[string]any{"status": "ok"}, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if jErr := json.Unmarshal([]byte(trimmed), &obj); jErr == nil && obj != nil {
			return obj, nil
		}
	}
	return map[string]any{"result": out}, nil
}

// StaticToolset is a simple tool.Toolset backed by a fixed slice of ADK tools.
type StaticToolset struct {
	name  string
	tools []tool.Tool
}

var _ tool.Toolset = (*StaticToolset)(nil)

// NewStaticToolset wraps a slice of tools into a named tool.Toolset.
func NewStaticToolset(name string, tools []tool.Tool) *StaticToolset {
	return &StaticToolset{
		name:  cmp.Or(strings.TrimSpace(name), "static_tools"),
		tools: slices.Clone(tools),
	}
}

// Name implements tool.Toolset.
func (ts *StaticToolset) Name() string { return ts.name }

// Tools implements tool.Toolset.
func (ts *StaticToolset) Tools(_ agent.ReadonlyContext) ([]tool.Tool, error) {
	return slices.Clone(ts.tools), nil
}

// ApprovalAction describes the two-tier HITL decision returned by an ApprovalGate.
type ApprovalAction string

const (
	// ApprovalActionAllow permits immediate tool execution.
	ApprovalActionAllow ApprovalAction = "allow"
	// ApprovalActionConfirm pauses execution for Tier 1 Visitor Confirmation (e.g. refund <= auto limit).
	ApprovalActionConfirm ApprovalAction = "confirm"
	// ApprovalActionPendingApproval pauses execution and routes to Tier 2 Operator Approval Ledger.
	ApprovalActionPendingApproval ApprovalAction = "pending_approval"
	// ApprovalActionDeny blocks execution without creating an approval record.
	ApprovalActionDeny ApprovalAction = "deny"
)

// ApprovalDecision is returned by ApprovalGate before mutating tools run.
type ApprovalDecision struct {
	Action     ApprovalAction
	ApprovalID string
	Kind       string
	Summary    string
	Message    string
	Payload    map[string]any
}

// OwnershipChecker validates buyer/workspace ownership before executing a tool call.
type OwnershipChecker func(ctx agent.Context, toolName string, args map[string]any) error

// ApprovalGate evaluates two-tier HITL requirements before executing a tool call.
type ApprovalGate func(ctx agent.Context, toolName string, args map[string]any) (ApprovalDecision, error)

// RuntimeHooks exposes structured lifecycle callbacks so Wave 2 can map ADK events directly
// onto Vera's AGUIEvent SSE protocol (tool_call, tool_result, confirmation_required, approval_pending, handoff).
type RuntimeHooks struct {
	OnToolCall             func(ctx agent.Context, callID, toolName string, args map[string]any)
	OnToolResult           func(ctx agent.Context, callID, toolName string, result map[string]any, err error)
	OnConfirmationRequired func(ctx agent.Context, callID, toolName string, decision ApprovalDecision)
	OnApprovalPending      func(ctx agent.Context, callID, toolName string, decision ApprovalDecision)
	OnHandoff              func(ctx agent.Context, callID, toolName string, result map[string]any)
}

// SupportAgentConfig configures declarative construction of Vera's customer-service LLM agent.
type SupportAgentConfig struct {
	Name                  string
	Description           string
	Model                 model.LLM
	SystemPrompt          string
	InstructionProvider   llmagent.InstructionProvider
	Tools                 []tool.Tool
	ToolSpecs             []ToolSpec
	AllowedTools          []string
	SkillSource           skill.Source
	WorkspaceAPITools     []tool.Tool
	EnableToolSearch      bool
	ToolSearchMaxResults  int
	Toolsets              []tool.Toolset
	OwnershipChecker      OwnershipChecker
	ApprovalGate          ApprovalGate
	Hooks                 RuntimeHooks
	HandoffToolNames      []string
	GenerateContentConfig *genai.GenerateContentConfig
	BeforeToolCallbacks   []llmagent.BeforeToolCallback
	AfterToolCallbacks    []llmagent.AfterToolCallback
}

// BuildSupportAgent constructs a declarative single-hop customer-service LLMAgent (ModeChat)
// with profile allowlisting, shell-tool rejection, skilltoolset, optional toolsearch for
// workspace API tools, ownership & two-tier HITL callbacks, and deterministic handoff stop.
func BuildSupportAgent(ctx context.Context, cfg SupportAgentConfig) (agent.Agent, error) {
	if cfg.Model == nil {
		return nil, errors.New("adkruntime: support agent model is required")
	}

	// Reject any profile attempting to allowlist shell/exec/code-execution tools.
	var allowSet map[string]bool
	if len(cfg.AllowedTools) > 0 {
		allowSet = make(map[string]bool, len(cfg.AllowedTools))
		for _, raw := range cfg.AllowedTools {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			if IsForbiddenToolName(name) {
				return nil, fmt.Errorf("%w: profile allowlist includes %q", ErrForbiddenTool, name)
			}
			allowSet[name] = true
		}
	}

	tools := make([]tool.Tool, 0, len(cfg.Tools)+len(cfg.ToolSpecs))
	for _, t := range cfg.Tools {
		if t == nil {
			continue
		}
		if IsForbiddenToolName(t.Name()) {
			return nil, fmt.Errorf("%w: tool %q is forbidden", ErrForbiddenTool, t.Name())
		}
		if allowSet != nil && !allowSet[t.Name()] {
			continue
		}
		tools = append(tools, t)
	}
	for _, spec := range cfg.ToolSpecs {
		if IsForbiddenToolName(spec.Name) {
			return nil, fmt.Errorf("%w: tool spec %q is forbidden", ErrForbiddenTool, spec.Name)
		}
		if allowSet != nil && !allowSet[strings.TrimSpace(spec.Name)] {
			continue
		}
		adapted, err := NewToolAdapter(spec)
		if err != nil {
			return nil, err
		}
		tools = append(tools, adapted)
	}

	toolsets := make([]tool.Toolset, 0, len(cfg.Toolsets)+2)
	toolsets = append(toolsets, cfg.Toolsets...)

	if cfg.SkillSource != nil {
		sts, err := NewSkillToolset(ctx, cfg.SkillSource)
		if err != nil {
			return nil, fmt.Errorf("adkruntime: init skill toolset: %w", err)
		}
		toolsets = append(toolsets, sts)
	}

	if len(cfg.WorkspaceAPITools) > 0 {
		filteredAPI := make([]tool.Tool, 0, len(cfg.WorkspaceAPITools))
		gatedNames := make([]string, 0, len(cfg.WorkspaceAPITools))
		for _, t := range cfg.WorkspaceAPITools {
			if t == nil {
				continue
			}
			if IsForbiddenToolName(t.Name()) {
				return nil, fmt.Errorf("%w: workspace API tool %q is forbidden", ErrForbiddenTool, t.Name())
			}
			if allowSet != nil && !allowSet[t.Name()] {
				continue
			}
			filteredAPI = append(filteredAPI, t)
			gatedNames = append(gatedNames, t.Name())
		}
		if len(filteredAPI) > 0 {
			if cfg.EnableToolSearch {
				baseTS := NewStaticToolset("workspace_api_tools", filteredAPI)
				gatedTS, err := toolsearch.New(baseTS, toolsearch.Config{
					GatedToolNames: gatedNames,
					MaxResults:     cfg.ToolSearchMaxResults,
				})
				if err != nil {
					return nil, fmt.Errorf("adkruntime: init toolsearch toolset: %w", err)
				}
				toolsets = append(toolsets, gatedTS)
			} else {
				tools = append(tools, filteredAPI...)
			}
		}
	}

	handoffSet := map[string]bool{"escalate_to_human": true}
	if len(cfg.HandoffToolNames) > 0 {
		handoffSet = make(map[string]bool, len(cfg.HandoffToolNames))
		for _, name := range cfg.HandoffToolNames {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				handoffSet[trimmed] = true
			}
		}
	}

	beforeCallbacks := make([]llmagent.BeforeToolCallback, 0, 1+len(cfg.BeforeToolCallbacks))
	beforeCallbacks = append(beforeCallbacks, buildSupportBeforeToolCallback(cfg.OwnershipChecker, cfg.ApprovalGate, cfg.Hooks))
	beforeCallbacks = append(beforeCallbacks, cfg.BeforeToolCallbacks...)

	afterCallbacks := make([]llmagent.AfterToolCallback, 0, 1+len(cfg.AfterToolCallbacks))
	afterCallbacks = append(afterCallbacks, buildSupportAfterToolCallback(handoffSet, cfg.Hooks))
	afterCallbacks = append(afterCallbacks, cfg.AfterToolCallbacks...)

	instructionProvider := cfg.InstructionProvider
	if instructionProvider == nil && cfg.SystemPrompt != "" {
		rawPrompt := cfg.SystemPrompt
		// Use InstructionProvider so literal braces (JSON examples, policy snippets) are never
		// misinterpreted as ADK {state_key} template placeholders.
		instructionProvider = func(_ agent.ReadonlyContext) (string, error) {
			return rawPrompt, nil
		}
	}

	return llmagent.New(llmagent.Config{
		Name:                  cmp.Or(strings.TrimSpace(cfg.Name), "vera_support_agent"),
		Description:           cmp.Or(strings.TrimSpace(cfg.Description), "Vera e-commerce customer support agent"),
		Model:                 cfg.Model,
		Mode:                  llmagent.ModeChat,
		InstructionProvider:   instructionProvider,
		GenerateContentConfig: cfg.GenerateContentConfig,
		Tools:                 tools,
		Toolsets:              toolsets,
		BeforeToolCallbacks:   beforeCallbacks,
		AfterToolCallbacks:    afterCallbacks,
	})
}

func buildSupportBeforeToolCallback(
	ownership OwnershipChecker,
	approval ApprovalGate,
	hooks RuntimeHooks,
) llmagent.BeforeToolCallback {
	return func(ctx agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
		if t == nil {
			return nil, nil
		}
		toolName := t.Name()
		if IsForbiddenToolName(toolName) {
			return nil, fmt.Errorf("%w: %q", ErrForbiddenTool, toolName)
		}
		callID := ctx.FunctionCallID()
		if hooks.OnToolCall != nil {
			hooks.OnToolCall(ctx, callID, toolName, args)
		}

		if ownership != nil {
			if err := ownership(ctx, toolName, args); err != nil {
				return map[string]any{
					"status": "ownership_denied",
					"error":  err.Error(),
				}, nil
			}
		}

		if approval != nil {
			decision, err := approval(ctx, toolName, args)
			if err != nil {
				return nil, err
			}
			switch decision.Action {
			case "", ApprovalActionAllow:
				return nil, nil

			case ApprovalActionDeny:
				return map[string]any{
					"status":  "denied",
					"message": cmp.Or(decision.Message, "Action denied by workspace policy."),
				}, nil

			case ApprovalActionConfirm:
				if confirmation := ctx.ToolConfirmation(); confirmation != nil {
					if !confirmation.Confirmed {
						return map[string]any{
							"status":  "rejected",
							"message": "Customer rejected the requested action.",
						}, nil
					}
					return nil, nil
				}
				hint := cmp.Or(decision.Summary, decision.Message, fmt.Sprintf("Confirm execution of %s", toolName))
				if callID != "" {
					_ = ctx.RequestConfirmation(hint, decision.Payload)
				}
				ctx.Actions().SkipSummarization = true
				if hooks.OnConfirmationRequired != nil {
					hooks.OnConfirmationRequired(ctx, callID, toolName, decision)
				}
				return map[string]any{
					"status":      "confirmation_required",
					"approval_id": decision.ApprovalID,
					"kind":        cmp.Or(decision.Kind, "confirmation"),
					"summary":     decision.Summary,
					"message":     cmp.Or(decision.Message, hint),
					"payload":     decision.Payload,
				}, nil

			case ApprovalActionPendingApproval:
				ctx.Actions().SkipSummarization = true
				if hooks.OnApprovalPending != nil {
					hooks.OnApprovalPending(ctx, callID, toolName, decision)
				}
				return map[string]any{
					"status":      "approval_pending",
					"approval_id": decision.ApprovalID,
					"kind":        cmp.Or(decision.Kind, "approval"),
					"summary":     decision.Summary,
					"message":     cmp.Or(decision.Message, "Submitted for operator approval."),
					"payload":     decision.Payload,
				}, nil
			}
		}

		return nil, nil
	}
}

func buildSupportAfterToolCallback(handoffTools map[string]bool, hooks RuntimeHooks) llmagent.AfterToolCallback {
	return func(ctx agent.Context, t tool.Tool, _ map[string]any, result map[string]any, err error) (map[string]any, error) {
		if t == nil {
			return nil, nil
		}
		toolName := t.Name()
		callID := ctx.FunctionCallID()
		if hooks.OnToolResult != nil {
			hooks.OnToolResult(ctx, callID, toolName, result, err)
		}
		if err == nil && handoffTools[toolName] {
			ctx.Actions().SkipSummarization = true
			if hooks.OnHandoff != nil {
				hooks.OnHandoff(ctx, callID, toolName, result)
			}
		}
		return nil, nil
	}
}

// NewCopilotAgent creates a ModeSingleTurn ADK LLMAgent for Operator Copilot reply drafts & summaries.
func NewCopilotAgent(llm model.LLM, instruction string) (agent.Agent, error) {
	if llm == nil {
		return nil, errors.New("adkruntime: copilot agent model is required")
	}
	raw := instruction
	return llmagent.New(llmagent.Config{
		Name:        "vera_copilot",
		Description: "Vera Operator Copilot for drafting policy-grounded support replies and summaries.",
		Model:       llm,
		Mode:        llmagent.ModeSingleTurn,
		InstructionProvider: func(_ agent.ReadonlyContext) (string, error) {
			return raw, nil
		},
		IncludeContents:          llmagent.IncludeContentsNone,
		DisallowTransferToParent: true,
		DisallowTransferToPeers:  true,
		GenerateContentConfig: &genai.GenerateContentConfig{
			ResponseMIMEType: "application/json",
		},
	})
}

// NewJudgeAgent creates a ModeSingleTurn ADK LLMAgent for Eval Studio LLM-as-a-Judge rubric scoring.
func NewJudgeAgent(llm model.LLM, instruction string) (agent.Agent, error) {
	if llm == nil {
		return nil, errors.New("adkruntime: judge agent model is required")
	}
	raw := instruction
	return llmagent.New(llmagent.Config{
		Name:        "vera_eval_judge",
		Description: "Vera Eval Studio semantic rubric judge for grading support responses.",
		Model:       llm,
		Mode:        llmagent.ModeSingleTurn,
		InstructionProvider: func(_ agent.ReadonlyContext) (string, error) {
			return raw, nil
		},
		IncludeContents:          llmagent.IncludeContentsNone,
		DisallowTransferToParent: true,
		DisallowTransferToPeers:  true,
		GenerateContentConfig: &genai.GenerateContentConfig{
			ResponseMIMEType: "application/json",
		},
	})
}

// RunSingleTurnAgent executes a ModeSingleTurn ADK agent (such as Copilot or Judge) once through
// an ephemeral ADK Runner wrapped in a single-step SequentialAgent, returning the final text and
// usage metadata. Wrapping in SequentialAgent satisfies ADK v2.9.0's requirement that a root
// LlmAgent in runner.Run be ModeChat while preserving ModeSingleTurn semantics on the agent.
func RunSingleTurnAgent(
	ctx context.Context,
	ag agent.Agent,
	userPrompt string,
	plugins ...*plugin.Plugin,
) (string, *genai.GenerateContentResponseUsageMetadata, error) {
	if ag == nil {
		return "", nil, errors.New("adkruntime: single-turn agent is nil")
	}
	wrapper, err := sequentialagent.New(sequentialagent.Config{
		AgentConfig: agent.Config{
			Name:      ag.Name() + "_runner",
			SubAgents: []agent.Agent{ag},
		},
	})
	if err != nil {
		return "", nil, fmt.Errorf("adkruntime: wrap single-turn agent %q: %w", ag.Name(), err)
	}

	sessSvc := session.InMemoryService()
	created, err := sessSvc.Create(ctx, &session.CreateRequest{
		AppName: DefaultAppName,
		UserID:  "system",
	})
	if err != nil {
		return "", nil, fmt.Errorf("adkruntime: create single-turn session: %w", err)
	}

	r, err := runner.New(runner.Config{
		AppName:        DefaultAppName,
		Agent:          wrapper,
		SessionService: sessSvc,
		PluginConfig: runner.PluginConfig{
			Plugins: plugins,
		},
	})
	if err != nil {
		return "", nil, fmt.Errorf("adkruntime: init single-turn runner: %w", err)
	}

	var (
		finalText string
		usage     *genai.GenerateContentResponseUsageMetadata
	)
	for ev, runErr := range r.Run(ctx, "system", created.Session.ID(), genai.NewContentFromText(userPrompt, genai.RoleUser), agent.RunConfig{}) {
		if runErr != nil {
			return "", usage, runErr
		}
		if ev == nil {
			continue
		}
		if ev.UsageMetadata != nil {
			usage = ev.UsageMetadata
		}
		if ev.Content != nil && !ev.Partial {
			var sb strings.Builder
			for _, p := range ev.Content.Parts {
				if p != nil && !p.Thought && p.Text != "" {
					sb.WriteString(p.Text)
				}
			}
			if sb.Len() > 0 {
				finalText = sb.String()
			}
		}
	}
	return finalText, usage, nil
}

// AppLoader implements ADK's agent.Loader while pinning the deployment-level app name (default "vera")
// separately from the root agent's semantic telemetry name.
type AppLoader struct {
	appName string
	root    agent.Agent
	agents  map[string]agent.Agent
}

var _ agent.Loader = (*AppLoader)(nil)

// NewAppLoader constructs an AppLoader exposing root under appName (defaults to "vera").
// Optional extraAgents are also registered by their agent.Name().
func NewAppLoader(appName string, root agent.Agent, extraAgents ...agent.Agent) (*AppLoader, error) {
	if root == nil {
		return nil, errors.New("adkruntime: root agent is required")
	}
	pinned := cmp.Or(strings.TrimSpace(appName), DefaultAppName)
	agentMap := map[string]agent.Agent{
		pinned: root,
	}
	for _, a := range extraAgents {
		if a == nil {
			continue
		}
		if _, dup := agentMap[a.Name()]; dup {
			return nil, fmt.Errorf("adkruntime: duplicate agent name %q in AppLoader", a.Name())
		}
		agentMap[a.Name()] = a
	}
	return &AppLoader{
		appName: pinned,
		root:    root,
		agents:  agentMap,
	}, nil
}

// ListAgents returns the exposed ADK application names (starting with the pinned app name).
func (l *AppLoader) ListAgents() []string {
	names := make([]string, 0, len(l.agents))
	for name := range l.agents {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// LoadAgent resolves an agent by app name (empty string resolves to the pinned root agent).
func (l *AppLoader) LoadAgent(name string) (agent.Agent, error) {
	if name == "" || name == l.appName {
		return l.root, nil
	}
	if a, ok := l.agents[name]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("adkruntime: agent %q not found (available: %v)", name, l.ListAgents())
}

// RootAgent returns the pinned root agent.
func (l *AppLoader) RootAgent() agent.Agent {
	return l.root
}
