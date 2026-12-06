package i18n

import (
	"embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed locales/*.json
var localeFS embed.FS

// Locale represents a supported backend template language.
type Locale string

const (
	LocaleZH Locale = "zh"
	LocaleEN Locale = "en"
)

// FallbackRuleTemplate holds localized strings for one seeded degradation rule.
type FallbackRuleTemplate struct {
	Name     string   `json:"name"`
	Keywords []string `json:"keywords"`
	Response string   `json:"response"`
	Menus    []string `json:"menus"`
}

// AgentProfileTemplate holds localized metadata for one seeded Agent Profile.
type AgentProfileTemplate struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
}

// SkillGroupTemplate holds localized metadata for one seeded routing skill group.
type SkillGroupTemplate struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords"`
}

// Catalog represents the structured backend i18n resource bundle for one locale.
type Catalog struct {
	Fallback struct {
		Shipping FallbackRuleTemplate `json:"shipping"`
		Returns  FallbackRuleTemplate `json:"returns"`
		Invoice  FallbackRuleTemplate `json:"invoice"`
	} `json:"fallback"`
	SkillGroup struct {
		General    SkillGroupTemplate `json:"general"`
		PreSales   SkillGroupTemplate `json:"pre_sales"`
		AfterSales SkillGroupTemplate `json:"after_sales"`
		VIP        SkillGroupTemplate `json:"vip"`
	} `json:"skill_group"`
	AgentProfile struct {
		DefaultConcierge AgentProfileTemplate `json:"default_concierge"`
		PreSalesAdvisor  AgentProfileTemplate `json:"pre_sales_advisor"`
		AfterSales       AgentProfileTemplate `json:"after_sales"`
		VIPConcierge     AgentProfileTemplate `json:"vip_concierge"`
	} `json:"agent_profile"`
	Handoff struct {
		ProfileTriggerNextStep string `json:"profile_trigger_next_step"`
		MaxTurnsNextStep       string `json:"max_turns_next_step"`
	} `json:"handoff"`
}

var (
	loadOnce sync.Once
	catalogs map[Locale]Catalog
)

func loadAll() {
	loadOnce.Do(func() {
		catalogs = make(map[Locale]Catalog, 2)
		for _, loc := range []Locale{LocaleZH, LocaleEN} {
			raw, err := localeFS.ReadFile("locales/" + string(loc) + ".json")
			if err != nil {
				continue
			}
			var c Catalog
			if json.Unmarshal(raw, &c) == nil {
				catalogs[loc] = c
			}
		}
	})
}

// Get returns the structured Catalog for locale (falling back to Chinese when unknown).
func Get(locale Locale) Catalog {
	loadAll()
	if c, ok := catalogs[locale]; ok {
		return c
	}
	return catalogs[LocaleZH]
}

// LocaleForWorkspace derives the default backend template locale from a workspace slug.
func LocaleForWorkspace(slug string) Locale {
	s := strings.ToLower(strings.TrimSpace(slug))
	if strings.Contains(s, "global") || strings.HasSuffix(s, "-en") || s == "en" {
		return LocaleEN
	}
	return LocaleZH
}
