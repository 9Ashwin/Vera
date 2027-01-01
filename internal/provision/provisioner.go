// Package provision consolidates idempotent multi-module workspace seeding
// behind a single interface shared by server startup, sandboxes, and workspace creation.
package provision

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/fallback"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/google/uuid"
)

const defaultZHBrandName = "Vera 旗舰店客服"

// Dependencies groups all domain modules seeded when initializing a workspace.
type Dependencies struct {
	Settings   *settings.Service
	Knowledge  *knowledge.Service
	Fallback   *fallback.Service
	EvalStudio *evalstudio.Service
	Automation *automation.Service
	OpsPro     *opspro.Service
}

// Options configures locale-specific workspace defaults.
type Options struct {
	Locale    string
	BrandName string
}

// Provisioner initializes a workspace with all default policies, settings,
// fallback rules, skill groups, agent profiles, macros, eval datasets, and automations.
type Provisioner struct {
	deps Dependencies
}

// New constructs a Workspace Provisioner from its module dependencies.
func New(deps Dependencies) *Provisioner {
	return &Provisioner{deps: deps}
}

// Provision idempotently populates default records for workspaceID according to opts.
func (p *Provisioner) Provision(ctx context.Context, workspaceID uuid.UUID, opts Options) error {
	if p == nil || workspaceID == uuid.Nil {
		return nil
	}

	loc := resolveLocale(opts.Locale)
	brandName := cmp.Or(strings.TrimSpace(opts.BrandName), defaultZHBrandName)

	if loc == i18n.LocaleEN {
		if err := p.provisionEnglishBase(ctx, workspaceID); err != nil {
			return err
		}
	} else {
		if err := p.provisionChineseBase(ctx, workspaceID, brandName); err != nil {
			return err
		}
	}

	if p.deps.Automation != nil {
		if err := p.deps.Automation.SeedDefaultRules(ctx, workspaceID); err != nil {
			return fmt.Errorf("seed automation rules: %w", err)
		}
	}
	if p.deps.OpsPro != nil {
		if err := p.deps.OpsPro.EnsureDefaultSkillGroupsForLocale(ctx, workspaceID, loc); err != nil {
			return fmt.Errorf("seed skill groups: %w", err)
		}
		if err := p.deps.OpsPro.EnsureDefaultAgentProfilesForLocale(ctx, workspaceID, loc); err != nil {
			return fmt.Errorf("seed agent profiles: %w", err)
		}
		if err := p.deps.OpsPro.EnsureDefaultCannedResponses(ctx, workspaceID, loc); err != nil {
			return fmt.Errorf("seed canned responses: %w", err)
		}
		if err := p.deps.OpsPro.EnsureDefaultMacros(ctx, workspaceID, loc); err != nil {
			return fmt.Errorf("seed macros: %w", err)
		}
	}
	return nil
}

func (p *Provisioner) provisionEnglishBase(ctx context.Context, wsID uuid.UUID) error {
	if p.deps.Fallback != nil {
		if err := p.deps.Fallback.SeedDefaultRulesForLocale(ctx, wsID, i18n.LocaleEN); err != nil {
			return fmt.Errorf("seed english fallback rules: %w", err)
		}
	}
	if p.deps.Knowledge != nil {
		if err := p.deps.Knowledge.SeedEnglishGlobalPolicies(ctx, wsID); err != nil {
			return fmt.Errorf("seed english knowledge policies: %w", err)
		}
		if err := p.deps.Knowledge.SeedProductKnowledge(ctx, wsID, string(i18n.LocaleEN)); err != nil {
			return fmt.Errorf("seed english product knowledge: %w", err)
		}
	}
	if p.deps.Settings != nil {
		if err := p.deps.Settings.EnsureEnglishGlobalDefaults(ctx, wsID); err != nil {
			return fmt.Errorf("seed english workspace settings: %w", err)
		}
	}
	if p.deps.EvalStudio != nil {
		if err := p.deps.EvalStudio.SeedEnglishDefaultDataset(ctx, wsID); err != nil {
			return fmt.Errorf("seed english eval dataset: %w", err)
		}
	}
	return nil
}

func (p *Provisioner) provisionChineseBase(ctx context.Context, wsID uuid.UUID, brandName string) error {
	if p.deps.Fallback != nil {
		if err := p.deps.Fallback.SeedDefaultRules(ctx, wsID); err != nil {
			return fmt.Errorf("seed default fallback rules: %w", err)
		}
	}
	if p.deps.Knowledge != nil {
		if err := p.deps.Knowledge.SeedDefaultPolicies(ctx, wsID); err != nil {
			return fmt.Errorf("seed default knowledge policies: %w", err)
		}
		if err := p.deps.Knowledge.SeedProductKnowledge(ctx, wsID, string(i18n.LocaleZH)); err != nil {
			return fmt.Errorf("seed product knowledge: %w", err)
		}
	}
	if p.deps.Settings != nil {
		if err := p.deps.Settings.EnsureDefaults(ctx, wsID, brandName); err != nil {
			return fmt.Errorf("seed default workspace settings: %w", err)
		}
	}
	if p.deps.EvalStudio != nil {
		if err := p.deps.EvalStudio.SeedDefaultDataset(ctx, wsID); err != nil {
			return fmt.Errorf("seed default eval dataset: %w", err)
		}
	}
	return nil
}

func resolveLocale(raw string) i18n.Locale {
	if strings.EqualFold(strings.TrimSpace(raw), "en") {
		return i18n.LocaleEN
	}
	return i18n.LocaleZH
}
