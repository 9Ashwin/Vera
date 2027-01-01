package assistant

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	recommendationConstraintsKey = "recommendation_constraints"
	maxConstraintSourceRunes     = 160

	budgetModeMax    = "max"
	budgetModeRange  = "range"
	budgetModeAround = "around"

	aroundLowerRatio = 0.8
	aroundUpperRatio = 1.05
)

type stateReader interface {
	Get(string) (any, error)
}

type stateWriter interface {
	stateReader
	Set(string, any) error
}

type brandPreferences struct {
	Preferred []string `json:"preferred,omitempty"`
	Excluded  []string `json:"excluded,omitempty"`
}

// recommendationConstraints is the structured Purchase SPEC kept across turns.
// Each active field records the visitor utterance that last changed it, so a later
// reply or trace can explain why a constraint is still active.
type recommendationConstraints struct {
	Keyword              *string           `json:"keyword,omitempty"`
	BudgetMode           string            `json:"budget_mode,omitempty"`
	MaxPriceCNY          *float64          `json:"max_price_cny,omitempty"`
	MaxTotalCNY          *float64          `json:"max_total_cny,omitempty"`
	MinTotalCNY          *float64          `json:"min_total_cny,omitempty"`
	TargetTotalCNY       *float64          `json:"target_total_cny,omitempty"`
	MinAvailable         *int              `json:"min_available,omitempty"`
	UseCases             []string          `json:"use_cases,omitempty"`
	BrandPreferences     brandPreferences  `json:"brand_preferences,omitzero"`
	HardConstraints      []string          `json:"hard_constraints,omitempty"`
	SoftPreferences      []string          `json:"soft_preferences,omitempty"`
	PendingConfirmations []string          `json:"pending_confirmations,omitempty"`
	Sources              map[string]string `json:"sources,omitempty"`
}

func loadRecommendationConstraints(st stateReader) recommendationConstraints {
	var c recommendationConstraints
	if st == nil {
		return c
	}
	raw, err := st.Get(recommendationConstraintsKey)
	if err != nil || raw == nil {
		return c
	}
	switch v := raw.(type) {
	case string:
		_ = json.Unmarshal([]byte(v), &c)
	case []byte:
		_ = json.Unmarshal(v, &c)
	default:
		if b, mErr := json.Marshal(v); mErr == nil {
			_ = json.Unmarshal(b, &c)
		}
	}
	c.sanitizeBudget()
	c.pruneSources()
	return c
}

func saveRecommendationConstraints(st stateWriter, c recommendationConstraints) {
	if st == nil || c.empty() {
		if st != nil {
			_ = st.Set(recommendationConstraintsKey, "")
		}
		return
	}
	if b, err := json.Marshal(c); err == nil {
		_ = st.Set(recommendationConstraintsKey, string(b))
	}
}

func (c recommendationConstraints) empty() bool {
	return c.Keyword == nil && c.MaxPriceCNY == nil && c.MaxTotalCNY == nil &&
		c.MinTotalCNY == nil && c.TargetTotalCNY == nil && c.MinAvailable == nil &&
		len(c.UseCases) == 0 && len(c.BrandPreferences.Preferred) == 0 &&
		len(c.BrandPreferences.Excluded) == 0 && len(c.HardConstraints) == 0 &&
		len(c.SoftPreferences) == 0 && len(c.PendingConfirmations) == 0 &&
		strings.TrimSpace(c.BudgetMode) == ""
}

func (c recommendationConstraints) hasBudget() bool {
	return c.MaxPriceCNY != nil || c.MaxTotalCNY != nil || c.MinTotalCNY != nil || c.TargetTotalCNY != nil
}

func (c *recommendationConstraints) ensureSources() map[string]string {
	if c.Sources == nil {
		c.Sources = make(map[string]string)
	}
	return c.Sources
}

func clipConstraintSource(src string) string {
	src = strings.Join(strings.Fields(src), " ")
	if utf8.RuneCountInString(src) <= maxConstraintSourceRunes {
		return src
	}
	runes := []rune(src)
	return string(runes[:maxConstraintSourceRunes]) + "…"
}

func sameStringPtr(a *string, b string) bool  { return a != nil && *a == b }
func sameFloatPtr(a *float64, b float64) bool { return a != nil && *a == b }
func sameIntPtr(a *int, b int) bool           { return a != nil && *a == b }

func constraintStrings(raw any) ([]string, bool) {
	var values []string
	switch v := raw.(type) {
	case []string:
		values = v
	case []any:
		for _, item := range v {
			if item == nil {
				continue
			}
			if s, ok := item.(string); ok {
				values = append(values, s)
			} else {
				values = append(values, fmt.Sprint(item))
			}
		}
	case string:
		values = []string{v}
	default:
		return nil, false
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		cleaned := strings.Join(strings.Fields(value), " ")
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, cleaned)
	}
	return out, true
}

func (c *recommendationConstraints) applyListField(sourceKey string, raw any, dst *[]string, src string) {
	if raw == nil {
		*dst = nil
		delete(c.Sources, sourceKey)
		return
	}
	values, ok := constraintStrings(raw)
	if !ok {
		return
	}
	if len(values) == 0 {
		*dst = nil
		delete(c.Sources, sourceKey)
		return
	}
	if slices.Equal(*dst, values) {
		return
	}
	*dst = values
	c.ensureSources()[sourceKey] = src
}

func parseBudgetArg(args map[string]any, key string, allowZero bool) (val *float64, present, valid bool) {
	raw, ok := args[key]
	if !ok {
		return nil, false, false
	}
	if raw == nil {
		return nil, true, true
	}
	f, ok := constraintFloat(raw)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return nil, true, false
	}
	if !allowZero && f == 0 {
		return nil, true, false
	}
	return &f, true, true
}

func (c *recommendationConstraints) clearBudgetValues() {
	c.MaxPriceCNY = nil
	c.MaxTotalCNY = nil
	c.MinTotalCNY = nil
	c.TargetTotalCNY = nil
	delete(c.Sources, "max_price_cny")
	delete(c.Sources, "max_total_cny")
	delete(c.Sources, "min_total_cny")
	delete(c.Sources, "target_total_cny")
}

func (c *recommendationConstraints) applyBudgetArgs(args map[string]any, src string) {
	maxPrice, maxPriceKey, maxPriceValid := parseBudgetArg(args, "max_price_cny", true)
	maxTotal, maxTotalKey, maxTotalValid := parseBudgetArg(args, "max_total_cny", true)
	minTotal, minTotalKey, minTotalValid := parseBudgetArg(args, "min_total_cny", true)
	target, targetKey, targetValid := parseBudgetArg(args, "target_total_cny", false)

	explicitMode := ""
	modeKeyPresent := false
	modeValid := false
	if raw, ok := args["budget_mode"]; ok {
		modeKeyPresent = true
		if raw == nil {
			modeValid = true
		} else if s, ok := raw.(string); ok {
			s = strings.ToLower(strings.TrimSpace(s))
			switch s {
			case "", budgetModeMax, budgetModeRange, budgetModeAround:
				explicitMode = s
				modeValid = true
			}
		}
	}

	curMode := c.effectiveBudgetMode()
	desiredMode := curMode
	modeDrivenByArgs := false
	if modeKeyPresent && modeValid {
		modeDrivenByArgs = true
		if explicitMode == budgetModeRange || explicitMode == budgetModeAround {
			desiredMode = explicitMode
		} else {
			desiredMode = budgetModeMax
		}
	} else if !modeKeyPresent {
		switch {
		case targetKey && targetValid && target != nil:
			desiredMode = budgetModeAround
			modeDrivenByArgs = true
		case minTotalKey && minTotalValid && minTotal != nil:
			desiredMode = budgetModeRange
			modeDrivenByArgs = true
		case (maxTotalKey && maxTotalValid && maxTotal != nil) || (maxPriceKey && maxPriceValid && maxPrice != nil):
			if curMode != budgetModeMax {
				desiredMode = budgetModeMax
				modeDrivenByArgs = true
			}
		}
	}

	if desiredMode != curMode {
		c.clearBudgetValues()
		c.BudgetMode = desiredMode
		c.ensureSources()["budget_mode"] = src
	} else if modeDrivenByArgs {
		if modeKeyPresent && explicitMode == "" {
			c.BudgetMode = ""
			delete(c.Sources, "budget_mode")
		} else {
			c.BudgetMode = desiredMode
			if _, ok := c.Sources["budget_mode"]; !ok {
				c.ensureSources()["budget_mode"] = src
			}
		}
	}

	applyFloat := func(key string, dst **float64, value *float64, present, valid bool) {
		if !present || !valid {
			return
		}
		if value == nil {
			*dst = nil
			delete(c.Sources, key)
			return
		}
		if !sameFloatPtr(*dst, *value) {
			v := *value
			*dst = &v
			c.ensureSources()[key] = src
		}
	}
	applyFloat("max_price_cny", &c.MaxPriceCNY, maxPrice, maxPriceKey, maxPriceValid)
	applyFloat("max_total_cny", &c.MaxTotalCNY, maxTotal, maxTotalKey, maxTotalValid)
	applyFloat("min_total_cny", &c.MinTotalCNY, minTotal, minTotalKey, minTotalValid)
	applyFloat("target_total_cny", &c.TargetTotalCNY, target, targetKey, targetValid)
	c.sanitizeBudget()
}

// sanitizeBudget keeps the budget block internally consistent after merges and clears.
func (c *recommendationConstraints) sanitizeBudget() {
	c.BudgetMode = strings.ToLower(strings.TrimSpace(c.BudgetMode))
	switch c.BudgetMode {
	case "", budgetModeMax, budgetModeRange, budgetModeAround:
	default:
		c.BudgetMode = ""
		delete(c.Sources, "budget_mode")
	}
	if c.BudgetMode == "" {
		if c.TargetTotalCNY != nil {
			c.BudgetMode = budgetModeAround
		} else if c.MinTotalCNY != nil {
			c.BudgetMode = budgetModeRange
		}
	}
	if c.BudgetMode == budgetModeAround {
		if c.TargetTotalCNY == nil {
			switch {
			case c.MinTotalCNY != nil && c.MaxTotalCNY != nil:
				c.BudgetMode = budgetModeRange
				delete(c.Sources, "budget_mode")
			case c.MaxTotalCNY != nil || c.MaxPriceCNY != nil:
				c.BudgetMode = budgetModeMax
				delete(c.Sources, "budget_mode")
			default:
				c.BudgetMode = ""
				delete(c.Sources, "budget_mode")
			}
		} else {
			if c.MinTotalCNY != nil {
				c.MinTotalCNY = nil
				delete(c.Sources, "min_total_cny")
			}
			if c.MaxTotalCNY != nil {
				c.MaxTotalCNY = nil
				delete(c.Sources, "max_total_cny")
			}
		}
	}
	if c.BudgetMode == budgetModeRange && (c.MinTotalCNY == nil || c.MaxTotalCNY == nil) {
		switch {
		case c.MinTotalCNY == nil && c.MaxTotalCNY != nil:
			c.BudgetMode = budgetModeMax
		case c.MinTotalCNY != nil && c.MaxTotalCNY == nil:
			c.MinTotalCNY = nil
			delete(c.Sources, "min_total_cny")
			if c.MaxPriceCNY != nil || c.MaxTotalCNY != nil {
				c.BudgetMode = budgetModeMax
			} else {
				c.BudgetMode = ""
			}
		default:
			c.BudgetMode = ""
		}
		delete(c.Sources, "budget_mode")
	}
	if c.BudgetMode == budgetModeMax || c.BudgetMode == "" {
		if c.MaxPriceCNY == nil && c.MaxTotalCNY == nil {
			c.BudgetMode = ""
			delete(c.Sources, "budget_mode")
		} else if c.BudgetMode == "" {
			c.BudgetMode = budgetModeMax
		}
	}
}

func (c *recommendationConstraints) pruneSources() {
	if len(c.Sources) == 0 {
		c.Sources = nil
		return
	}
	active := func(key string) bool {
		switch key {
		case "keyword":
			return c.Keyword != nil
		case "budget_mode":
			return c.BudgetMode != ""
		case "max_price_cny":
			return c.MaxPriceCNY != nil
		case "max_total_cny":
			return c.MaxTotalCNY != nil
		case "min_total_cny":
			return c.MinTotalCNY != nil
		case "target_total_cny":
			return c.TargetTotalCNY != nil
		case "min_available":
			return c.MinAvailable != nil
		case "use_cases":
			return len(c.UseCases) > 0
		case "brand_preferences.preferred":
			return len(c.BrandPreferences.Preferred) > 0
		case "brand_preferences.excluded":
			return len(c.BrandPreferences.Excluded) > 0
		case "hard_constraints":
			return len(c.HardConstraints) > 0
		case "soft_preferences":
			return len(c.SoftPreferences) > 0
		case "pending_confirmations":
			return len(c.PendingConfirmations) > 0
		default:
			return true
		}
	}
	for key := range c.Sources {
		if !active(key) {
			delete(c.Sources, key)
		}
	}
	if len(c.Sources) == 0 {
		c.Sources = nil
	}
}

// applyArgs merges one query_product_catalog(recommend=true) call into the stored state.
// Only values present in args change; omitted fields keep their previous constraint.
// A field whose value is unchanged keeps its original source utterance.
func (c *recommendationConstraints) applyArgs(args map[string]any, source string) {
	if args == nil {
		return
	}
	src := clipConstraintSource(source)
	if raw, ok := args["keyword"]; ok {
		kw := ""
		if raw != nil {
			kw = strings.TrimSpace(fmt.Sprint(raw))
			if kw == "<nil>" {
				kw = ""
			}
		}
		if kw == "" {
			c.Keyword = nil
			delete(c.Sources, "keyword")
		} else if !sameStringPtr(c.Keyword, kw) {
			val := kw
			c.Keyword = &val
			c.ensureSources()["keyword"] = src
		}
	}

	c.applyBudgetArgs(args, src)

	if raw, ok := args["min_available"]; ok {
		v, valid := constraintInt(raw)
		if !valid {
			// Absent or malformed values must not erase a confirmed quantity.
		} else if v <= 0 {
			c.MinAvailable = nil
			delete(c.Sources, "min_available")
		} else if !sameIntPtr(c.MinAvailable, v) {
			val := v
			c.MinAvailable = &val
			c.ensureSources()["min_available"] = src
		}
	}

	for _, field := range []struct {
		argKey    string
		sourceKey string
		dst       *[]string
	}{
		{"use_cases", "use_cases", &c.UseCases},
		{"hard_constraints", "hard_constraints", &c.HardConstraints},
		{"soft_preferences", "soft_preferences", &c.SoftPreferences},
		{"pending_confirmations", "pending_confirmations", &c.PendingConfirmations},
	} {
		if raw, ok := args[field.argKey]; ok {
			c.applyListField(field.sourceKey, raw, field.dst, src)
		}
	}

	if raw, ok := args["brand_preferences"]; ok {
		if raw == nil {
			c.BrandPreferences = brandPreferences{}
			delete(c.Sources, "brand_preferences.preferred")
			delete(c.Sources, "brand_preferences.excluded")
		} else if m, ok := raw.(map[string]any); ok {
			if v, ok := m["preferred"]; ok {
				c.applyListField("brand_preferences.preferred", v, &c.BrandPreferences.Preferred, src)
			}
			if v, ok := m["excluded"]; ok {
				c.applyListField("brand_preferences.excluded", v, &c.BrandPreferences.Excluded, src)
			}
		}
	}
	if raw, ok := args["brand_preferred"]; ok {
		c.applyListField("brand_preferences.preferred", raw, &c.BrandPreferences.Preferred, src)
	}
	if raw, ok := args["brand_excluded"]; ok {
		c.applyListField("brand_preferences.excluded", raw, &c.BrandPreferences.Excluded, src)
	}
	c.pruneSources()
}

func constraintFloat(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	case float32:
		f := float64(v)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func constraintInt(raw any) (int, bool) {
	f, ok := constraintFloat(raw)
	if !ok || math.Trunc(f) != f {
		return 0, false
	}
	return int(f), true
}

func (c recommendationConstraints) effectiveMinAvailable() int {
	if c.MinAvailable != nil && *c.MinAvailable > 0 {
		return *c.MinAvailable
	}
	return 1
}

func (c recommendationConstraints) effectiveBudgetMode() string {
	switch strings.ToLower(strings.TrimSpace(c.BudgetMode)) {
	case budgetModeRange, budgetModeAround, budgetModeMax:
		return strings.ToLower(strings.TrimSpace(c.BudgetMode))
	}
	if c.TargetTotalCNY != nil {
		return budgetModeAround
	}
	if c.MinTotalCNY != nil {
		return budgetModeRange
	}
	return budgetModeMax
}

func perUnitUpperFromTotal(total float64, qty int) float64 {
	return math.Floor(math.Round(total*100)/float64(qty)) / 100
}

func perUnitLowerFromTotal(total float64, qty int) float64 {
	return math.Ceil(math.Round(total*100)/float64(qty)) / 100
}

func aroundTotalBounds(target float64) (minTotal, maxTotal float64) {
	minTotal = math.Floor(target*aroundLowerRatio*100+1e-9) / 100
	maxTotal = math.Ceil(target*aroundUpperRatio*100-1e-9) / 100
	return minTotal, maxTotal
}

// effectivePriceRange converts active budget constraints and quantity into inclusive
// per-unit price bounds. Either bound may be nil when unrestricted.
func (c recommendationConstraints) effectivePriceRange() (minPrice, maxPrice *float64) {
	qty := c.effectiveMinAvailable()
	if qty < 1 {
		qty = 1
	}
	if c.MaxPriceCNY != nil {
		v := *c.MaxPriceCNY
		maxPrice = &v
	}
	tightenMax := func(v float64) {
		if maxPrice == nil || v < *maxPrice {
			maxPrice = new(v)
		}
	}
	raiseMin := func(v float64) {
		if minPrice == nil || v > *minPrice {
			minPrice = new(v)
		}
	}
	switch c.effectiveBudgetMode() {
	case budgetModeRange:
		if c.MinTotalCNY != nil {
			raiseMin(perUnitLowerFromTotal(*c.MinTotalCNY, qty))
		}
		if c.MaxTotalCNY != nil {
			tightenMax(perUnitUpperFromTotal(*c.MaxTotalCNY, qty))
		}
	case budgetModeAround:
		if c.TargetTotalCNY != nil {
			minTotal, maxTotal := aroundTotalBounds(*c.TargetTotalCNY)
			raiseMin(perUnitLowerFromTotal(minTotal, qty))
			tightenMax(perUnitUpperFromTotal(maxTotal, qty))
		}
	default:
		if c.MaxTotalCNY != nil {
			tightenMax(perUnitUpperFromTotal(*c.MaxTotalCNY, qty))
		}
	}
	return minPrice, maxPrice
}

// effectiveMaxPrice combines the per-unit ceiling and the total-budget ceiling.
func (c recommendationConstraints) effectiveMaxPrice() *float64 {
	_, maxPrice := c.effectivePriceRange()
	return maxPrice
}

func formatPriceRange(minPrice, maxPrice *float64) string {
	switch {
	case minPrice != nil && maxPrice != nil:
		return fmt.Sprintf("%.2f-%.2f", *minPrice, *maxPrice)
	case maxPrice != nil:
		return fmt.Sprintf("<= %.2f", *maxPrice)
	case minPrice != nil:
		return fmt.Sprintf(">= %.2f", *minPrice)
	default:
		return ""
	}
}

// instructionBlock renders the confirmed Purchase SPEC for the model instruction.
func (c recommendationConstraints) instructionBlock() string {
	if c.empty() {
		return ""
	}
	var lines []string
	add := func(key, value string) {
		line := "- " + key + ": " + value
		if src := strings.TrimSpace(c.Sources[key]); src != "" {
			line += " (confirmed from: " + src + ")"
		}
		lines = append(lines, line)
	}
	if c.Keyword != nil {
		add("keyword", *c.Keyword)
	}
	if c.hasBudget() {
		add("budget_mode", c.effectiveBudgetMode())
	}
	if c.MinTotalCNY != nil {
		add("min_total_cny", fmt.Sprintf("%.2f", *c.MinTotalCNY))
	}
	if c.MaxTotalCNY != nil {
		add("max_total_cny", fmt.Sprintf("%.2f", *c.MaxTotalCNY))
	}
	if c.TargetTotalCNY != nil {
		add("target_total_cny", fmt.Sprintf("%.2f", *c.TargetTotalCNY))
	}
	if c.MaxPriceCNY != nil {
		add("max_price_cny", fmt.Sprintf("%.2f", *c.MaxPriceCNY))
	}
	if c.hasBudget() {
		minPrice, maxPrice := c.effectivePriceRange()
		if band := formatPriceRange(minPrice, maxPrice); band != "" {
			add("effective_price_cny", band)
		}
	}
	if c.MinAvailable != nil {
		add("min_available", fmt.Sprintf("%d", *c.MinAvailable))
	}
	if len(c.UseCases) > 0 {
		add("use_cases", strings.Join(c.UseCases, ", "))
	}
	if len(c.BrandPreferences.Preferred) > 0 {
		add("brand_preferences.preferred", strings.Join(c.BrandPreferences.Preferred, ", "))
	}
	if len(c.BrandPreferences.Excluded) > 0 {
		add("brand_preferences.excluded", strings.Join(c.BrandPreferences.Excluded, ", "))
	}
	if len(c.HardConstraints) > 0 {
		add("hard_constraints", strings.Join(c.HardConstraints, ", "))
	}
	if len(c.SoftPreferences) > 0 {
		add("soft_preferences", strings.Join(c.SoftPreferences, ", "))
	}
	if len(c.PendingConfirmations) > 0 {
		add("pending_confirmations", strings.Join(c.PendingConfirmations, ", "))
	}
	if len(lines) == 0 {
		return ""
	}
	return "Confirmed shopping constraints from earlier turns:\n" + strings.Join(lines, "\n") +
		"\nReuse every active constraint unless the visitor explicitly changes or clears it." +
		"\nWhen pending_confirmations is non-empty or no product matches, ask the visitor to confirm which requirement to relax first; never silently drop an active constraint."
}
