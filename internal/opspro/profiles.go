package opspro

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	rootskills "github.com/9Ashwin/vera/skills"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

// ToolDescriptor describes one safe, declarative tool selectable in an Agent Profile.
// Code/shell execution sandboxes are intentionally excluded from customer-facing support agents.
type ToolDescriptor struct {
	Name        string `json:"name"`
	Category    string `json:"category"` // read_only | approval_guarded | handoff
	Description string `json:"description"`
}

// SupportedToolCatalog enumerates every built-in tool an Agent Profile may allow.
var SupportedToolCatalog = []ToolDescriptor{
	{Name: "query_product_catalog", Category: "read_only", Description: "Look up live pre-sales storefront catalog pricing, specs, warehouse stock, and warranties"},
	{Name: "list_buyer_orders", Category: "read_only", Description: "List orders owned by the current verified buyer when order_id is omitted or ambiguous"},
	{Name: "search_knowledge", Category: "read_only", Description: "Search official store policies and FAQs within the workspace and profile scope"},
	{Name: "read_document", Category: "read_only", Description: "Read full details of a cited store policy or FAQ document within profile scope"},
	{Name: "recall_conversation_detail", Category: "read_only", Description: "Recall verbatim earlier messages from the current conversation index"},
	{Name: "query_order", Category: "read_only", Description: "Look up verified order details for the current buyer"},
	{Name: "query_shipping", Category: "read_only", Description: "Look up carrier tracking status and timeline"},
	{Name: "present_after_sales_options", Category: "read_only", Description: "Render an interactive after-sales resolution options card for a verified order"},
	{Name: "query_invoice", Category: "read_only", Description: "Look up invoice status, red-flush state, and saved billing profiles for an order"},
	{Name: "load_memory", Category: "read_only", Description: "Search ADK long-term conversation memory entries for the current visitor"},
	{Name: "create_refund", Category: "approval_guarded", Description: "Submit a refund request via two-tier approval & idempotent ledger"},
	{Name: "create_return", Category: "approval_guarded", Description: "Submit a return request with return warehouse instructions"},
	{Name: "request_invoice", Category: "approval_guarded", Description: "Request an electronic invoice through Confirmation or VAT special Approval"},
	{Name: "red_flush_invoice", Category: "approval_guarded", Description: "Void (red-flush) an issued invoice and reissue with updated billing details"},
	{Name: "escalate_to_human", Category: "handoff", Description: "Hand off conversation with structured context to a human agent"},
}

// AgentProfile defines a declarative customer-support agent persona bound to a workspace / skill group.
type AgentProfile struct {
	ID                    string    `json:"id"`
	Slug                  string    `json:"slug"`
	Name                  string    `json:"name"`
	Description           string    `json:"description"`
	SkillGroupSlug        string    `json:"skill_group_slug"`
	SystemPrompt          string    `json:"system_prompt"`
	AllowedTools          []string  `json:"allowed_tools"`
	KBCategories          []string  `json:"kb_categories"`
	SkillSlugs            []string  `json:"skill_slugs"`
	HandoffTriggers       []string  `json:"handoff_triggers"`
	MaxTurnsBeforeHandoff int       `json:"max_turns_before_handoff"`
	IsDefault             bool      `json:"is_default"`
	Enabled               bool      `json:"enabled"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// UpsertAgentProfileInput carries fields for creating or updating a declarative Agent Profile.
type UpsertAgentProfileInput struct {
	Slug                  string   `json:"slug"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	SkillGroupSlug        string   `json:"skill_group_slug"`
	SystemPrompt          string   `json:"system_prompt"`
	AllowedTools          []string `json:"allowed_tools"`
	KBCategories          []string `json:"kb_categories"`
	SkillSlugs            []string `json:"skill_slugs"`
	HandoffTriggers       []string `json:"handoff_triggers"`
	MaxTurnsBeforeHandoff int      `json:"max_turns_before_handoff"`
	IsDefault             bool     `json:"is_default"`
	Enabled               *bool    `json:"enabled,omitempty"`
}

// WorkspaceSkill is a workspace-editable SOP playbook stored in PostgreSQL.
type WorkspaceSkill struct {
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Content     string    `json:"content"`
	Enabled     bool      `json:"enabled"`
	UpdatedBy   string    `json:"updated_by"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// UpsertWorkspaceSkillInput carries fields for creating or editing a workspace SOP skill.
type UpsertWorkspaceSkillInput struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

func mapAgentProfile(row sqlc.AgentProfile) AgentProfile {
	p := AgentProfile{
		ID:                    fromPGUUID(row.ID),
		Slug:                  row.Slug,
		Name:                  row.Name,
		Description:           row.Description,
		SkillGroupSlug:        row.SkillGroupSlug,
		SystemPrompt:          row.SystemPrompt,
		MaxTurnsBeforeHandoff: int(row.MaxTurnsBeforeHandoff),
		IsDefault:             row.IsDefault,
		Enabled:               row.Enabled,
		UpdatedAt:             row.UpdatedAt.Time,
	}
	_ = json.Unmarshal(row.AllowedTools, &p.AllowedTools)
	_ = json.Unmarshal(row.KbCategories, &p.KBCategories)
	_ = json.Unmarshal(row.SkillSlugs, &p.SkillSlugs)
	_ = json.Unmarshal(row.HandoffTriggers, &p.HandoffTriggers)
	if p.AllowedTools == nil {
		p.AllowedTools = []string{}
	}
	if p.KBCategories == nil {
		p.KBCategories = []string{}
	}
	if p.SkillSlugs == nil {
		p.SkillSlugs = []string{}
	}
	if p.HandoffTriggers == nil {
		p.HandoffTriggers = []string{}
	}
	return p
}

func mapWorkspaceSkill(row sqlc.WorkspaceSkill) WorkspaceSkill {
	return WorkspaceSkill{
		ID:          fromPGUUID(row.ID),
		Slug:        row.Slug,
		Name:        row.Name,
		Description: row.Description,
		Content:     row.Content,
		Enabled:     row.Enabled,
		UpdatedBy:   row.UpdatedBy,
		UpdatedAt:   row.UpdatedAt.Time,
	}
}

// EnsureDefaultAgentProfiles idempotently seeds 3 structured Agent Profiles for a workspace using Chinese defaults.
func (s *Service) EnsureDefaultAgentProfiles(ctx context.Context, workspaceID uuid.UUID) error {
	return s.EnsureDefaultAgentProfilesForLocale(ctx, workspaceID, i18n.LocaleZH)
}

// EnsureDefaultAgentProfilesForLocale idempotently seeds 3 structured Agent Profiles using templates from internal/i18n.
func (s *Service) EnsureDefaultAgentProfilesForLocale(ctx context.Context, workspaceID uuid.UUID, locale i18n.Locale) error {
	wsID := toPGUUID(workspaceID)
	cat := i18n.Get(locale).AgentProfile
	generalTriggers := []string{"投诉消协", "12315", "legal action", "chargeback"}
	preSalesTriggers := []string{"大额团购", "企业采购", "bulk order", "b2b quote"}
	afterTriggers := []string{"假货", "工商投诉", "lawyer", "chargeback"}
	vipTriggers := []string{"加急", "urgent", "manager"}
	if locale == i18n.LocaleEN {
		generalTriggers = []string{"chargeback", "legal action", "better business bureau", "dispute"}
		preSalesTriggers = []string{"bulk order", "wholesale", "b2b quote", "enterprise procurement"}
		afterTriggers = []string{"counterfeit", "attorney", "lawyer", "chargeback"}
		vipTriggers = []string{"urgent", "supervisor", "manager"}
	}
	seeds := []UpsertAgentProfileInput{
		{
			Slug:                  "default-concierge",
			Name:                  cat.DefaultConcierge.Name,
			Description:           cat.DefaultConcierge.Description,
			SkillGroupSlug:        "general",
			SystemPrompt:          cat.DefaultConcierge.Prompt,
			AllowedTools:          []string{"query_product_catalog", "list_buyer_orders", "search_knowledge", "read_document", "recall_conversation_detail", "query_order", "query_shipping", "query_invoice", "present_after_sales_options", "load_memory", "create_refund", "create_return", "request_invoice", "red_flush_invoice", "escalate_to_human"},
			KBCategories:          []string{},
			SkillSlugs:            []string{},
			HandoffTriggers:       generalTriggers,
			MaxTurnsBeforeHandoff: 12,
			IsDefault:             true,
		},
		{
			Slug:                  "pre-sales-advisor",
			Name:                  cat.PreSalesAdvisor.Name,
			Description:           cat.PreSalesAdvisor.Description,
			SkillGroupSlug:        "pre_sales",
			SystemPrompt:          cat.PreSalesAdvisor.Prompt,
			AllowedTools:          []string{"query_product_catalog", "list_buyer_orders", "search_knowledge", "read_document", "recall_conversation_detail", "query_order", "load_memory", "escalate_to_human"},
			KBCategories:          []string{},
			SkillSlugs:            []string{"product-recommendation"},
			HandoffTriggers:       preSalesTriggers,
			MaxTurnsBeforeHandoff: 10,
			IsDefault:             false,
		},
		{
			Slug:                  "after-sales-specialist",
			Name:                  cat.AfterSales.Name,
			Description:           cat.AfterSales.Description,
			SkillGroupSlug:        "after_sales",
			SystemPrompt:          cat.AfterSales.Prompt,
			AllowedTools:          []string{"list_buyer_orders", "search_knowledge", "read_document", "recall_conversation_detail", "query_order", "query_shipping", "query_invoice", "present_after_sales_options", "load_memory", "create_refund", "create_return", "request_invoice", "red_flush_invoice", "escalate_to_human"},
			KBCategories:          []string{"Returns & Refunds", "Claims & Replacements"},
			SkillSlugs:            []string{"return-refund", "shipping-issue", "invoice"},
			HandoffTriggers:       afterTriggers,
			MaxTurnsBeforeHandoff: 8,
			IsDefault:             false,
		},
		{
			Slug:                  "vip-concierge",
			Name:                  cat.VIPConcierge.Name,
			Description:           cat.VIPConcierge.Description,
			SkillGroupSlug:        "vip",
			SystemPrompt:          cat.VIPConcierge.Prompt,
			AllowedTools:          []string{"query_product_catalog", "list_buyer_orders", "search_knowledge", "read_document", "recall_conversation_detail", "query_order", "query_shipping", "query_invoice", "present_after_sales_options", "load_memory", "create_refund", "create_return", "request_invoice", "red_flush_invoice", "escalate_to_human"},
			KBCategories:          []string{},
			SkillSlugs:            []string{"return-refund", "shipping-issue", "invoice"},
			HandoffTriggers:       vipTriggers,
			MaxTurnsBeforeHandoff: 5,
			IsDefault:             false,
		},
	}

	for _, p := range seeds {
		toolsJSON, _ := json.Marshal(p.AllowedTools)
		kbJSON, _ := json.Marshal(p.KBCategories)
		skillsJSON, _ := json.Marshal(p.SkillSlugs)
		trigJSON, _ := json.Marshal(p.HandoffTriggers)
		if err := s.q.SeedAgentProfile(ctx, sqlc.SeedAgentProfileParams{
			WorkspaceID:           wsID,
			Slug:                  p.Slug,
			Name:                  p.Name,
			Description:           p.Description,
			SkillGroupSlug:        p.SkillGroupSlug,
			SystemPrompt:          p.SystemPrompt,
			AllowedTools:          toolsJSON,
			KbCategories:          kbJSON,
			SkillSlugs:            skillsJSON,
			HandoffTriggers:       trigJSON,
			MaxTurnsBeforeHandoff: int32(p.MaxTurnsBeforeHandoff),
			IsDefault:             p.IsDefault,
			Enabled:               true,
		}); err != nil {
			return apperror.Internal("seed agent profiles", err)
		}
	}
	return nil
}

// ListAgentProfiles returns all declarative Agent Profiles for workspaceID.
func (s *Service) ListAgentProfiles(ctx context.Context, workspaceID uuid.UUID) ([]AgentProfile, error) {
	_ = s.EnsureDefaultAgentProfiles(ctx, workspaceID)
	rows, err := s.q.ListAgentProfiles(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list agent profiles", err)
	}
	out := make([]AgentProfile, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapAgentProfile(r))
	}
	return out, nil
}

// ResolveAgentProfile finds the enabled Agent Profile matching skillGroupSlug (falling back to workspace default).
func (s *Service) ResolveAgentProfile(ctx context.Context, workspaceID uuid.UUID, skillGroupSlug string) (*AgentProfile, error) {
	_ = s.EnsureDefaultAgentProfiles(ctx, workspaceID)
	if strings.TrimSpace(skillGroupSlug) == "" {
		skillGroupSlug = "general"
	}
	row, err := s.q.ResolveAgentProfileBySkillGroup(ctx, sqlc.ResolveAgentProfileBySkillGroupParams{
		WorkspaceID:    toPGUUID(workspaceID),
		SkillGroupSlug: skillGroupSlug,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	p := mapAgentProfile(row)
	return &p, nil
}

// ResolveAgentProfileByID loads a specific enabled Agent Profile by UUID within workspaceID.
func (s *Service) ResolveAgentProfileByID(ctx context.Context, workspaceID, profileID uuid.UUID) (*AgentProfile, error) {
	if profileID == uuid.Nil {
		return nil, nil
	}
	row, err := s.q.GetAgentProfileByID(ctx, sqlc.GetAgentProfileByIDParams{
		ID:          toPGUUID(profileID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if !row.Enabled {
		return nil, nil
	}
	p := mapAgentProfile(row)
	return &p, nil
}

// UpsertAgentProfile validates and saves a declarative Agent Profile.
func (s *Service) UpsertAgentProfile(ctx context.Context, workspaceID uuid.UUID, in UpsertAgentProfileInput) (AgentProfile, error) {
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.Name = strings.TrimSpace(in.Name)
	if in.Slug == "" || in.Name == "" {
		return AgentProfile{}, apperror.BadRequest("invalid_profile", "slug and name are required")
	}
	if strings.TrimSpace(in.SkillGroupSlug) == "" {
		in.SkillGroupSlug = "general"
	}
	if in.MaxTurnsBeforeHandoff <= 0 {
		in.MaxTurnsBeforeHandoff = 12
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	// Enforce explicit safe tool allowlist (reject unknown or unsafe tools).
	validTools := make(map[string]bool, len(SupportedToolCatalog))
	for _, td := range SupportedToolCatalog {
		validTools[td.Name] = true
	}
	sanitizedTools := make([]string, 0, len(in.AllowedTools))
	for _, tn := range in.AllowedTools {
		tn = strings.TrimSpace(tn)
		if tn == "" {
			continue
		}
		if !validTools[tn] {
			return AgentProfile{}, apperror.BadRequest("unsupported_tool", "tool not in safe support catalog: "+tn)
		}
		sanitizedTools = appendUnique(sanitizedTools, tn)
	}
	if in.KBCategories == nil {
		in.KBCategories = []string{}
	}
	sanitizedSkills := make([]string, 0, len(in.SkillSlugs))
	for _, rawSlug := range in.SkillSlugs {
		slug := strings.ToLower(strings.TrimSpace(rawSlug))
		if slug == "" {
			continue
		}
		sanitizedSkills = appendUnique(sanitizedSkills, slug)
	}
	if in.HandoffTriggers == nil {
		in.HandoffTriggers = []string{}
	}

	toolsJSON, _ := json.Marshal(sanitizedTools)
	kbJSON, _ := json.Marshal(in.KBCategories)
	skillsJSON, _ := json.Marshal(sanitizedSkills)
	trigJSON, _ := json.Marshal(in.HandoffTriggers)

	row, err := s.q.UpsertAgentProfile(ctx, sqlc.UpsertAgentProfileParams{
		WorkspaceID:           toPGUUID(workspaceID),
		Slug:                  in.Slug,
		Name:                  in.Name,
		Description:           strings.TrimSpace(in.Description),
		SkillGroupSlug:        strings.TrimSpace(in.SkillGroupSlug),
		SystemPrompt:          strings.TrimSpace(in.SystemPrompt),
		AllowedTools:          toolsJSON,
		KbCategories:          kbJSON,
		SkillSlugs:            skillsJSON,
		HandoffTriggers:       trigJSON,
		MaxTurnsBeforeHandoff: int32(in.MaxTurnsBeforeHandoff),
		IsDefault:             in.IsDefault,
		Enabled:               enabled,
	})
	if err != nil {
		return AgentProfile{}, apperror.Internal("upsert agent profile", err)
	}
	return mapAgentProfile(row), nil
}

// DeleteAgentProfile removes a non-default Agent Profile.
func (s *Service) DeleteAgentProfile(ctx context.Context, workspaceID, profileID uuid.UUID) error {
	affected, err := s.q.DeleteAgentProfile(ctx, sqlc.DeleteAgentProfileParams{
		ID:          toPGUUID(profileID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("delete agent profile", err)
	}
	if affected == 0 {
		return apperror.BadRequest("cannot_delete_profile", "profile not found or cannot delete default profile")
	}
	return nil
}

// MatchesHandoffTrigger checks whether userText hits any custom handoff trigger configured on the profile.
func MatchesHandoffTrigger(p *AgentProfile, userText string) (string, bool) {
	if p == nil || len(p.HandoffTriggers) == 0 {
		return "", false
	}
	lower := strings.ToLower(strings.TrimSpace(userText))
	if lower == "" {
		return "", false
	}
	for _, trig := range p.HandoffTriggers {
		t := strings.ToLower(strings.TrimSpace(trig))
		if t != "" && strings.Contains(lower, t) {
			return trig, true
		}
	}
	return "", false
}

// EnsureDefaultWorkspaceSkills seeds embedded SOP playbooks into workspace_skills so operators can edit them per store.
func (s *Service) EnsureDefaultWorkspaceSkills(ctx context.Context, workspaceID uuid.UUID) error {
	wsID := toPGUUID(workspaceID)
	for _, emb := range knowledge.ListEmbeddedSkills() {
		content := "## " + emb.Name + "\n\n" + emb.Description
		if raw, err := fs.ReadFile(rootskills.FS, path.Join(emb.Name, "SKILL.md")); err == nil {
			if _, body, pErr := skill.ParseBytes(raw); pErr == nil && strings.TrimSpace(body) != "" {
				content = strings.TrimSpace(body)
			}
		}
		if err := s.q.SeedWorkspaceSkill(ctx, sqlc.SeedWorkspaceSkillParams{
			WorkspaceID: wsID,
			Slug:        emb.Name,
			Name:        emb.Name,
			Description: emb.Description,
			Content:     content,
			Enabled:     true,
			UpdatedBy:   "system",
		}); err != nil {
			return apperror.Internal("seed workspace skills", err)
		}
	}
	return nil
}

// ListWorkspaceSkills returns all workspace-scoped SOP skills.
func (s *Service) ListWorkspaceSkills(ctx context.Context, workspaceID uuid.UUID) ([]WorkspaceSkill, error) {
	_ = s.EnsureDefaultWorkspaceSkills(ctx, workspaceID)
	rows, err := s.q.ListWorkspaceSkills(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list workspace skills", err)
	}
	out := make([]WorkspaceSkill, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapWorkspaceSkill(r))
	}
	return out, nil
}

// UpsertWorkspaceSkill creates or updates a workspace SOP skill.
func (s *Service) UpsertWorkspaceSkill(ctx context.Context, op auth.Principal, in UpsertWorkspaceSkillInput) (WorkspaceSkill, error) {
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.Name = strings.TrimSpace(in.Name)
	in.Content = strings.TrimSpace(in.Content)
	if in.Slug == "" || in.Name == "" || in.Content == "" {
		return WorkspaceSkill{}, apperror.BadRequest("invalid_skill", "slug, name, and content are required")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	updatedBy := strings.TrimSpace(op.Name)
	if updatedBy == "" {
		updatedBy = op.Email
	}
	row, err := s.q.UpsertWorkspaceSkill(ctx, sqlc.UpsertWorkspaceSkillParams{
		WorkspaceID: toPGUUID(op.WorkspaceID),
		Slug:        in.Slug,
		Name:        in.Name,
		Description: strings.TrimSpace(in.Description),
		Content:     in.Content,
		Enabled:     enabled,
		UpdatedBy:   updatedBy,
	})
	if err != nil {
		return WorkspaceSkill{}, apperror.Internal("upsert workspace skill", err)
	}
	return mapWorkspaceSkill(row), nil
}

// DeleteWorkspaceSkill removes a workspace SOP skill.
func (s *Service) DeleteWorkspaceSkill(ctx context.Context, workspaceID, skillID uuid.UUID) error {
	affected, err := s.q.DeleteWorkspaceSkill(ctx, sqlc.DeleteWorkspaceSkillParams{
		ID:          toPGUUID(skillID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("delete workspace skill", err)
	}
	if affected == 0 {
		return apperror.NotFound("skill_not_found", "workspace skill not found")
	}
	return nil
}
