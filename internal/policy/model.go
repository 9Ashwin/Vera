// Package policy implements a declarative, fail-closed Policy-as-Code gate engine
// for transactional agent write tools. Every pack validates its spec statically before
// evaluating ownership, preconditions, and tiered human-approval decisions.
package policy

// SchemaEnvelope identifies the declarative schema version and kind for PolicyPack specs.
const (
	APIVersion = "policy.vera.dev/v1"
	Kind       = "TransactionalPolicyPack"
)

// Decision is the deterministic gate outcome returned for a tool invocation.
type Decision string

const (
	DecisionAllow           Decision = "ALLOW"
	DecisionDeny            Decision = "DENY"
	DecisionConfirmVisitor  Decision = "CONFIRM_VISITOR"
	DecisionApproveOperator Decision = "APPROVE_OPERATOR"
)

// PolicyPack groups declarative transactional write-tool policies for one domain or industry.
type PolicyPack struct {
	APIVersion  string       `json:"api_version"`
	Kind        string       `json:"kind"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	NameZH      string       `json:"name_zh,omitempty"`
	Industry    string       `json:"industry"`
	Description string       `json:"description"`
	DescZH      string       `json:"description_zh,omitempty"`
	Tools       []ToolPolicy `json:"tools"`
}

// ToolPolicy declares ownership, preconditions, and approval tiers for a single mutating tool.
type ToolPolicy struct {
	ToolName            string      `json:"tool_name"`
	ResourceType        string      `json:"resource_type"`
	IdempotencyTemplate string      `json:"idempotency_template"`
	OwnershipRule       *GuardRule  `json:"ownership_rule,omitempty"`
	Preconditions       []GuardRule `json:"preconditions"`
	Tiers               []TierRule  `json:"tiers"`
	DefaultDecision     Decision    `json:"default_decision"`
	DefaultSummaryEN    string      `json:"default_summary_en,omitempty"`
	DefaultSummaryZH    string      `json:"default_summary_zh,omitempty"`
}

// GuardRule passes when When evaluates to true; otherwise the gate immediately DENYs with Reason*.
type GuardRule struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	When     Expr   `json:"when"`
	ReasonEN string `json:"reason_en"`
	ReasonZH string `json:"reason_zh"`
}

// TierRule matches the first rule whose When evaluates to true and emits Decision.
type TierRule struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	When         Expr     `json:"when"`
	Decision     Decision `json:"decision"`
	ApprovalKind string   `json:"approval_kind,omitempty"`
	SummaryEN    string   `json:"summary_en,omitempty"`
	SummaryZH    string   `json:"summary_zh,omitempty"`
}

// Expr is a typed declarative boolean predicate tree evaluated over EvalInput dot-paths.
// Either Field + Op (leaf comparison) or Children + Op ("and" / "or" / "not") must be set.
// ValueField compares Field against another dot-path in EvalInput instead of a literal Value.
type Expr struct {
	Op         string `json:"op"`
	Field      string `json:"field,omitempty"`
	Value      any    `json:"value,omitempty"`
	ValueField string `json:"value_field,omitempty"`
	Children   []Expr `json:"children,omitempty"`
}

// EvalInput supplies typed runtime facts to policy.Evaluate.
type EvalInput struct {
	Locale    string         `json:"locale,omitempty"` // "en" | "zh"
	Principal map[string]any `json:"principal,omitempty"`
	Resource  map[string]any `json:"resource,omitempty"`
	Args      map[string]any `json:"args,omitempty"`
	Workspace map[string]any `json:"workspace,omitempty"`
	Computed  map[string]any `json:"computed,omitempty"`
}

// RuleStepTrace records the observable evaluation result and latency of one rule predicate.
type RuleStepTrace struct {
	Phase         string `json:"phase"` // "ownership" | "precondition" | "tier" | "default"
	RuleID        string `json:"rule_id"`
	Name          string `json:"name"`
	Passed        bool   `json:"passed"`
	ObservedValue string `json:"observed_value,omitempty"`
	Message       string `json:"message,omitempty"`
	DurationUs    int64  `json:"duration_us"`
}

// EvalTrace is the complete auditable trace returned by Evaluate.
type EvalTrace struct {
	PackID          string          `json:"pack_id"`
	ToolName        string          `json:"tool_name"`
	Decision        Decision        `json:"decision"`
	ApprovalKind    string          `json:"approval_kind,omitempty"`
	MatchedRuleID   string          `json:"matched_rule_id"`
	Summary         string          `json:"summary,omitempty"`
	DenyMessage     string          `json:"deny_message,omitempty"`
	TotalDurationUs int64           `json:"total_duration_us"`
	RuleSteps       []RuleStepTrace `json:"rule_steps"`
}
