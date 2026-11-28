package fallback

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// MatchResult describes the outcome of evaluating the deterministic degradation chain.
type MatchResult struct {
	Matched         bool     `json:"matched"`
	RuleID          string   `json:"rule_id,omitempty"`
	RuleName        string   `json:"rule_name,omitempty"`
	ResponseText    string   `json:"response_text,omitempty"`
	MenuOptions     []string `json:"menu_options,omitempty"`
	EscalateToHuman bool     `json:"escalate_to_human"`
}

// RuleInput holds parameters for creating or updating a Fallback Rule.
type RuleInput struct {
	Name            string   `json:"name"`
	MatchMode       string   `json:"match_mode"` // all | part
	Keywords        []string `json:"keywords"`
	ResponseText    string   `json:"response_text"`
	MenuOptions     []string `json:"menu_options"`
	EscalateToHuman bool     `json:"escalate_to_human"`
	Priority        int32    `json:"priority"`
	Enabled         bool     `json:"enabled"`
}

// Service manages deterministic keyword-matching and menu-guidance fallback rules.
type Service struct {
	queries *sqlc.Queries
}

func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: queries}
}

// SeedDefaultRules inserts baseline degradation rules for a workspace idempotently (Chinese default).
func (s *Service) SeedDefaultRules(ctx context.Context, workspaceID uuid.UUID) error {
	return s.SeedDefaultRulesForLocale(ctx, workspaceID, i18n.LocaleZH)
}

// SeedDefaultRulesForLocale inserts localized baseline degradation rules from internal/i18n templates.
func (s *Service) SeedDefaultRulesForLocale(ctx context.Context, workspaceID uuid.UUID, locale i18n.Locale) error {
	cat := i18n.Get(locale).Fallback
	defaults := []RuleInput{
		{
			Name:            cat.Shipping.Name,
			MatchMode:       "part",
			Keywords:        cat.Shipping.Keywords,
			ResponseText:    cat.Shipping.Response,
			MenuOptions:     cat.Shipping.Menus,
			EscalateToHuman: false,
			Priority:        10,
			Enabled:         true,
		},
		{
			Name:            cat.Returns.Name,
			MatchMode:       "part",
			Keywords:        cat.Returns.Keywords,
			ResponseText:    cat.Returns.Response,
			MenuOptions:     cat.Returns.Menus,
			EscalateToHuman: false,
			Priority:        20,
			Enabled:         true,
		},
		{
			Name:            cat.Invoice.Name,
			MatchMode:       "part",
			Keywords:        cat.Invoice.Keywords,
			ResponseText:    cat.Invoice.Response,
			MenuOptions:     cat.Invoice.Menus,
			EscalateToHuman: false,
			Priority:        30,
			Enabled:         true,
		},
	}
	for _, r := range defaults {
		if _, err := s.UpsertRule(ctx, workspaceID, r); err != nil {
			return err
		}
	}
	return nil
}

// UpsertRule creates or updates a workspace fallback rule.
func (s *Service) UpsertRule(ctx context.Context, workspaceID uuid.UUID, in RuleInput) (sqlc.FallbackRule, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.ResponseText = strings.TrimSpace(in.ResponseText)
	if in.Name == "" || in.ResponseText == "" {
		return sqlc.FallbackRule{}, apperror.BadRequest("invalid_rule", "name and response_text are required")
	}
	if in.MatchMode == "" {
		in.MatchMode = "part"
	}
	if in.MatchMode != "all" && in.MatchMode != "part" {
		return sqlc.FallbackRule{}, apperror.BadRequest("invalid_match_mode", "match_mode must be 'all' or 'part'")
	}
	cleanKeywords := make([]string, 0, len(in.Keywords))
	for _, kw := range in.Keywords {
		if t := strings.TrimSpace(kw); t != "" {
			cleanKeywords = append(cleanKeywords, t)
		}
	}
	if len(cleanKeywords) == 0 {
		return sqlc.FallbackRule{}, apperror.BadRequest("empty_keywords", "at least one keyword is required")
	}
	if in.Priority <= 0 {
		in.Priority = 100
	}

	optsJSON, _ := json.Marshal(in.MenuOptions)
	if len(optsJSON) == 0 || string(optsJSON) == "null" {
		optsJSON = []byte("[]")
	}

	return s.queries.UpsertFallbackRule(ctx, sqlc.UpsertFallbackRuleParams{
		WorkspaceID:     pgtype.UUID{Bytes: workspaceID, Valid: true},
		Name:            in.Name,
		MatchMode:       in.MatchMode,
		Keywords:        cleanKeywords,
		ResponseText:    in.ResponseText,
		MenuOptions:     optsJSON,
		EscalateToHuman: in.EscalateToHuman,
		Priority:        in.Priority,
		Enabled:         in.Enabled,
	})
}

// ListRules lists all fallback rules for a workspace.
func (s *Service) ListRules(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.FallbackRule, error) {
	return s.queries.ListFallbackRules(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
}

// ToggleRule enables or disables a fallback rule.
func (s *Service) ToggleRule(ctx context.Context, workspaceID, ruleID uuid.UUID, enabled bool) (sqlc.FallbackRule, error) {
	return s.queries.ToggleFallbackRule(ctx, sqlc.ToggleFallbackRuleParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		ID:          pgtype.UUID{Bytes: ruleID, Valid: true},
		Enabled:     enabled,
	})
}

// TotalHits returns total fallback rule hits across the workspace.
func (s *Service) TotalHits(ctx context.Context, workspaceID uuid.UUID) (int64, error) {
	return s.queries.SumFallbackHits(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
}

// Evaluate checks enabled rules in priority order using ALL (exact) and PART (substring + 10x length guard).
func (s *Service) Evaluate(ctx context.Context, workspaceID uuid.UUID, message string) (MatchResult, error) {
	rules, err := s.queries.ListEnabledFallbackRules(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return MatchResult{}, err
	}

	normMsg := strings.ToLower(strings.TrimSpace(message))
	msgLen := utf8.RuneCountInString(normMsg)
	if msgLen == 0 {
		return MatchResult{Matched: false, EscalateToHuman: true}, nil
	}

	for _, rule := range rules {
		if matchesRule(normMsg, msgLen, rule.MatchMode, rule.Keywords) {
			_ = s.queries.IncrementFallbackRuleHit(ctx, sqlc.IncrementFallbackRuleHitParams{
				WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
				ID:          rule.ID,
			})
			var opts []string
			_ = json.Unmarshal(rule.MenuOptions, &opts)
			return MatchResult{
				Matched:         true,
				RuleID:          uuid.UUID(rule.ID.Bytes).String(),
				RuleName:        rule.Name,
				ResponseText:    rule.ResponseText,
				MenuOptions:     opts,
				EscalateToHuman: rule.EscalateToHuman,
			}, nil
		}
	}

	return MatchResult{
		Matched:         false,
		ResponseText:    "当前智能引擎暂时不可用，已为您转接人工客服，请稍候。",
		MenuOptions:     []string{"转人工客服"},
		EscalateToHuman: true,
	}, nil
}

func matchesRule(normMsg string, msgLen int, mode string, keywords []string) bool {
	if len(keywords) == 0 {
		return false
	}
	if mode == "all" {
		for _, kw := range keywords {
			if normMsg != strings.ToLower(strings.TrimSpace(kw)) {
				return false
			}
		}
		return true
	}
	// PART mode: any keyword contained in message, guarded by 10x length ratio to avoid false positives.
	for _, kw := range keywords {
		normKW := strings.ToLower(strings.TrimSpace(kw))
		kwLen := utf8.RuneCountInString(normKW)
		if kwLen == 0 {
			continue
		}
		if msgLen > kwLen*10 {
			continue
		}
		if strings.Contains(normMsg, normKW) {
			return true
		}
	}
	return false
}
