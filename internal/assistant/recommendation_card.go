package assistant

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"google.golang.org/adk/v2/session"
)

const recommendationStatusRecommended = "recommended"
const recommendationStatusNoMatch = "no_match"
const recommendationStatusInvalid = "invalid"
const recommendationStatusUnavailable = "unavailable"

// recommendationPick is the structured product card payload persisted in assistant
// message metadata. Reason and tradeoff come from the validated ranking draft.
type recommendationPick struct {
	SKU            string   `json:"sku"`
	Name           string   `json:"name"`
	PriceCNY       float64  `json:"price_cny"`
	Available      int      `json:"available"`
	Warehouse      string   `json:"warehouse,omitempty"`
	Subtitle       string   `json:"subtitle,omitempty"`
	Specs          []string `json:"specs,omitempty"`
	WarrantyPolicy string   `json:"warranty_policy,omitempty"`
	ImageURL       string   `json:"image_url,omitempty"`
	Reason         string   `json:"reason"`
	Tradeoff       string   `json:"tradeoff"`
}

// recommendationQuickAction is a one-click constraint relaxation for no_match.
type recommendationQuickAction struct {
	Kind                    string   `json:"kind"`
	Label                   string   `json:"label"`
	Message                 string   `json:"message"`
	SuggestedMaxTotalCNY    *float64 `json:"suggested_max_total_cny,omitempty"`
	SuggestedMaxPriceCNY    *float64 `json:"suggested_max_price_cny,omitempty"`
	SuggestedTargetTotalCNY *float64 `json:"suggested_target_total_cny,omitempty"`
	SuggestedMinAvailable   *int     `json:"suggested_min_available,omitempty"`
	ExcludedBrands          []string `json:"excluded_brands,omitempty"`
}

type recommendationMetadata struct {
	Status       string                      `json:"status"`
	Picks        []recommendationPick        `json:"picks"`
	PurchaseSpec map[string]any              `json:"purchase_spec,omitempty"`
	QuickActions []recommendationQuickAction `json:"quick_actions"`
}

type stateReaderFunc func(string) (any, error)

func (f stateReaderFunc) Get(key string) (any, error) { return f(key) }

type mapStateReader struct {
	key   string
	value any
}

func (r mapStateReader) Get(key string) (any, error) {
	if key != r.key {
		return nil, session.ErrStateKeyNotExist
	}
	return r.value, nil
}

// sessionRecommendationConstraints reads the active Purchase SPEC from the ADK
// session state (populated by the after-tool recorder) after a turn completes.
func sessionRecommendationConstraints(ctx context.Context, sess *adkruntime.FencedTurnSessionService, userID, sessionID string) recommendationConstraints {
	if sess == nil {
		return recommendationConstraints{}
	}
	if resp, err := sess.Get(ctx, &session.GetRequest{
		AppName:       adkruntime.DefaultAppName,
		UserID:        userID,
		SessionID:     sessionID,
		ExcludeEvents: true,
	}); err == nil && resp != nil && resp.Session != nil {
		state := resp.Session.State()
		return loadRecommendationConstraints(stateReaderFunc(func(key string) (any, error) {
			if state == nil {
				return nil, session.ErrStateKeyNotExist
			}
			return state.Get(key)
		}))
	}
	events := sess.PendingEvents()
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev == nil || len(ev.Actions.StateDelta) == 0 {
			continue
		}
		if raw, ok := ev.Actions.StateDelta[recommendationConstraintsKey]; ok {
			return loadRecommendationConstraints(mapStateReader{key: recommendationConstraintsKey, value: raw})
		}
	}
	return recommendationConstraints{}
}

// metadataSummary is the compact Purchase SPEC exposed to the visitor UI.
func (c recommendationConstraints) metadataSummary() map[string]any {
	if c.empty() {
		return nil
	}
	spec := map[string]any{}
	if c.Keyword != nil {
		if kw := strings.TrimSpace(*c.Keyword); kw != "" {
			spec["keyword"] = kw
		}
	}
	if c.hasBudget() || strings.TrimSpace(c.BudgetMode) != "" {
		mode := c.effectiveBudgetMode()
		if mode != "" {
			spec["budget_mode"] = mode
		}
	}
	if c.hasBudget() {
		minPrice, maxPrice := c.effectivePriceRange()
		if minPrice != nil {
			spec["min_price_cny"] = *minPrice
		}
		if maxPrice != nil {
			spec["max_price_cny"] = *maxPrice
		}
	}
	if c.MinTotalCNY != nil {
		spec["min_total_cny"] = *c.MinTotalCNY
	}
	if c.MaxTotalCNY != nil {
		spec["max_total_cny"] = *c.MaxTotalCNY
	}
	if c.TargetTotalCNY != nil {
		spec["target_total_cny"] = *c.TargetTotalCNY
	}
	if c.MinAvailable != nil && *c.MinAvailable > 0 {
		spec["min_available"] = *c.MinAvailable
	}
	if len(c.UseCases) > 0 {
		spec["use_cases"] = append([]string(nil), c.UseCases...)
	}
	if len(c.BrandPreferences.Preferred) > 0 {
		spec["preferred_brands"] = append([]string(nil), c.BrandPreferences.Preferred...)
	}
	if len(c.BrandPreferences.Excluded) > 0 {
		spec["excluded_brands"] = append([]string(nil), c.BrandPreferences.Excluded...)
	}
	if len(spec) == 0 {
		return nil
	}
	return spec
}

// buildRecommendationMetadata assembles the persisted recommendation object.
func buildRecommendationMetadata(status string, picks []recommendationPick, constraints recommendationConstraints, en bool) *recommendationMetadata {
	if picks == nil {
		picks = []recommendationPick{}
	}
	meta := &recommendationMetadata{
		Status:       status,
		Picks:        picks,
		PurchaseSpec: constraints.metadataSummary(),
		QuickActions: []recommendationQuickAction{},
	}
	if status == recommendationStatusNoMatch {
		meta.QuickActions = constraints.noMatchQuickActions(en)
	}
	return meta
}

func roundUpRelaxAmount(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 500
	}
	step := 50.0
	if value >= 1000 {
		step = 100
	}
	return math.Ceil(value/step-1e-9) * step
}

func formatConstraintAmount(value float64) string {
	rounded := math.Round(value*100) / 100
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

// noMatchQuickActions derives up to four one-click relaxations from the active spec.
func (c recommendationConstraints) noMatchQuickActions(en bool) []recommendationQuickAction {
	actions := make([]recommendationQuickAction, 0, 4)
	add := func(action recommendationQuickAction) {
		if len(actions) < 4 {
			actions = append(actions, action)
		}
	}

	if c.hasBudget() {
		switch {
		case c.MaxTotalCNY != nil:
			suggested := roundUpRelaxAmount(*c.MaxTotalCNY * 1.5)
			amount := formatConstraintAmount(suggested)
			label, message := "预算放宽到 ¥"+amount+" 以内", "预算放宽到 "+amount+" 元以内，重新推荐"
			if en {
				label, message = "Raise budget to ¥"+amount, "Raise my total budget to ¥"+amount+" and recommend again."
			}
			add(recommendationQuickAction{
				Kind:                 "relax_budget",
				Label:                label,
				Message:              message,
				SuggestedMaxTotalCNY: &suggested,
			})
		case c.TargetTotalCNY != nil:
			suggested := roundUpRelaxAmount(*c.TargetTotalCNY * 1.5)
			amount := formatConstraintAmount(suggested)
			label, message := "预算放宽到 ¥"+amount+" 左右", "预算放宽到 "+amount+" 元左右，重新推荐"
			if en {
				label, message = "Raise budget to about ¥"+amount, "Raise my budget to around ¥"+amount+" and recommend again."
			}
			add(recommendationQuickAction{
				Kind:                    "relax_budget",
				Label:                   label,
				Message:                 message,
				SuggestedTargetTotalCNY: &suggested,
			})
		case c.MaxPriceCNY != nil:
			suggested := roundUpRelaxAmount(*c.MaxPriceCNY * 1.5)
			amount := formatConstraintAmount(suggested)
			label, message := "预算放宽到 ¥"+amount+" 以内", "单台预算放宽到 "+amount+" 元以内，重新推荐"
			if en {
				label, message = "Raise budget to ¥"+amount, "Raise the per-item budget to ¥"+amount+" and recommend again."
			}
			add(recommendationQuickAction{
				Kind:                 "relax_budget",
				Label:                label,
				Message:              message,
				SuggestedMaxPriceCNY: &suggested,
			})
		default:
			suggested := 500.0
			amount := formatConstraintAmount(suggested)
			label, message := "预算放宽到 ¥"+amount+" 以内", "预算放宽到 "+amount+" 元以内，重新推荐"
			if en {
				label, message = "Allow a budget up to ¥"+amount, "Allow a budget up to ¥"+amount+" and recommend again."
			}
			add(recommendationQuickAction{
				Kind:                 "relax_budget",
				Label:                label,
				Message:              message,
				SuggestedMaxTotalCNY: &suggested,
			})
		}
	}

	if c.Keyword != nil && strings.TrimSpace(*c.Keyword) != "" {
		label, message := "不限品类", "不限品类，重新推荐"
		if en {
			label, message = "Any category", "Don't limit the category, recommend again."
		}
		add(recommendationQuickAction{Kind: "remove_keyword", Label: label, Message: message})
	}

	if len(c.UseCases) > 0 {
		label, message := "不限用途", "取消用途限制，重新推荐"
		if en {
			label, message = "Any use case", "Remove the use-case restriction and recommend again."
		}
		add(recommendationQuickAction{Kind: "remove_use_cases", Label: label, Message: message})
	}

	if c.effectiveMinAvailable() > 1 {
		reduced := 1
		label, message := "现货 1 件即可", "现货 1 件也可以，重新推荐"
		if en {
			label, message = "1 in stock is fine", "1 in stock is fine, recommend again."
		}
		add(recommendationQuickAction{
			Kind:                  "reduce_min_available",
			Label:                 label,
			Message:               message,
			SuggestedMinAvailable: &reduced,
		})
	}

	if len(c.BrandPreferences.Excluded) > 0 {
		label, message := "不限品牌", "取消品牌限制，重新推荐"
		if en {
			label, message = "Any brand", "Remove the excluded-brand restriction and recommend again."
		}
		add(recommendationQuickAction{
			Kind:           "remove_brand",
			Label:          label,
			Message:        message,
			ExcludedBrands: append([]string(nil), c.BrandPreferences.Excluded...),
		})
	}

	return actions
}
