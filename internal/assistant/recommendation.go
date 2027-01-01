package assistant

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
)

type catalogCandidate struct {
	SKU            string   `json:"sku"`
	Name           string   `json:"item_name"`
	Price          float64  `json:"price_cny"`
	Available      int      `json:"available"`
	Warehouse      string   `json:"warehouse"`
	Subtitle       string   `json:"subtitle"`
	Description    string   `json:"description"`
	Specs          []string `json:"specs"`
	WarrantyPolicy string   `json:"warranty_policy"`
	ImageURL       string   `json:"image_url"`
}

type shortlist struct {
	Items        []catalogCandidate `json:"items"`
	MinAvailable int                `json:"min_available"`
	MinPrice     *float64           `json:"min_price_cny"`
	MaxPrice     *float64           `json:"max_price_cny"`
}

type draftPick struct {
	SKU      string `json:"sku"`
	Reason   string `json:"reason"`
	Tradeoff string `json:"tradeoff"`
}

var unverifiedDetail = regexp.MustCompile(`(?i)sku[-_]|[¥￥$]|[0-9]\s*(元|CNY|USD|RMB)|https?://`)

var (
	cjkRune           = regexp.MustCompile(`\p{Han}`)
	asciiWord         = regexp.MustCompile(`[A-Za-z]{2,}`)
	asciiLetter       = regexp.MustCompile(`[A-Za-z]`)
	allowedTechTokens = map[string]struct{}{
		"abs": {}, "anc": {}, "air": {}, "ai": {}, "android": {}, "app": {}, "apple": {}, "aptx": {}, "bluetooth": {},
		"cm": {}, "cnc": {}, "db": {}, "displayport": {}, "dpi": {}, "enc": {}, "fi": {}, "gasket": {}, "gb": {}, "ghz": {}, "gps": {}, "hc": {}, "hifi": {}, "pc": {}, "pbt": {}, "rpm": {}, "tws": {}, "tv": {}, "va": {},
		"hdr": {}, "hdmi": {}, "hz": {}, "ios": {}, "ipad": {}, "iphone": {}, "ipx": {}, "ips": {}, "ota": {},
		"kb": {}, "kg": {}, "khz": {}, "lcd": {}, "ldac": {}, "led": {}, "linux": {}, "lite": {},
		"lte": {}, "mac": {}, "macbook": {}, "macos": {}, "mah": {}, "max": {}, "mb": {},
		"mini": {}, "mm": {}, "nfc": {}, "oled": {}, "over": {}, "pd": {}, "plus": {}, "ppi": {},
		"pro": {}, "qc": {}, "rgb": {}, "se": {}, "tb": {}, "tn": {}, "type": {},
		"ultra": {}, "usb": {}, "wi": {}, "wifi": {}, "windows": {},
	}
)

// matchesVisitorLanguage keeps reason/tradeoff in the visitor's language: Chinese
// visitors must get Chinese prose (technical acronyms such as USB-C are allowed),
// while English visitors must not get Chinese prose.
func matchesVisitorLanguage(text string, en bool, extra map[string]struct{}) bool {
	if en {
		return !cjkRune.MatchString(text) && asciiLetter.MatchString(text)
	}
	if !cjkRune.MatchString(text) {
		return false
	}
	for _, word := range asciiWord.FindAllString(text, -1) {
		lower := strings.ToLower(word)
		if _, ok := allowedTechTokens[lower]; ok {
			continue
		}
		if _, ok := extra[lower]; ok {
			continue
		}
		// Short all-caps acronyms (for example EQ, DSP or MEMS) are technical
		// tokens, not English prose; mixed-case words still need verification.
		if isTechAcronym(word) {
			continue
		}
		return false
	}
	return true
}

func isTechAcronym(word string) bool {
	if len(word) < 2 || len(word) > 6 {
		return false
	}
	for _, r := range word {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// verifiedProductTokens collects English feature terms that appear verbatim in
// the candidate's own catalog fields (for example "Gasket" or "CNC"), so the
// visitor-language check rejects English prose without rejecting verified specs.
func (c catalogCandidate) verifiedProductTokens() map[string]struct{} {
	parts := []string{c.Name, c.Subtitle, c.Description, c.WarrantyPolicy}
	parts = append(parts, c.Specs...)
	tokens := map[string]struct{}{}
	for _, part := range parts {
		for _, word := range asciiWord.FindAllString(part, -1) {
			tokens[strings.ToLower(word)] = struct{}{}
		}
	}
	return tokens
}

func parseDraftPicks(text string) ([]draftPick, bool) {
	trimmed := adkruntime.StripMarkdownCodeFence(strings.TrimSpace(text))
	var draft struct {
		Picks []draftPick `json:"picks"`
	}
	if err := json.Unmarshal([]byte(trimmed), &draft); err == nil && draft.Picks != nil {
		return draft.Picks, true
	}
	// Lightweight recovery for a JSON object wrapped in brief prose.
	start, end := strings.Index(trimmed, "{"), strings.LastIndex(trimmed, "}")
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(trimmed[start:end+1]), &draft); err == nil && draft.Picks != nil {
			return draft.Picks, true
		}
	}
	return nil, false
}

// render validates the draft against the current tool result before any recommendation is streamed.
func (s shortlist) render(text string, en bool) (string, string) {
	rendered, status, _ := s.renderDetailed(text, en)
	return rendered, status
}

// renderDetailed validates the draft and also returns the structured picks for the visitor card.
func (s shortlist) renderDetailed(text string, en bool) (string, string, []recommendationPick) {
	unavailable, noMatch := "暂时无法核实合适的商品，请稍后重试。", "目前没有符合全部条件的商品。您愿意调整哪项要求？"
	if en {
		unavailable, noMatch = "I couldn't verify a suitable product. Please try again later.", "No products meet all your requirements. Which constraint would you like to change?"
	}
	if s.Items == nil {
		return unavailable, recommendationStatusUnavailable, nil
	}
	if len(s.Items) == 0 {
		return noMatch, recommendationStatusNoMatch, nil
	}
	picks, ok := parseDraftPicks(text)
	if !ok {
		return unavailable, recommendationStatusInvalid, nil
	}
	if len(picks) == 0 {
		return noMatch, recommendationStatusNoMatch, nil
	}
	eligible := make(map[string]catalogCandidate)
	for _, it := range s.Items {
		if strings.TrimSpace(it.SKU) == "" || strings.TrimSpace(it.Name) == "" || it.Price < 0 || it.Available < max(1, s.MinAvailable) ||
			(s.MinPrice != nil && it.Price < *s.MinPrice) || (s.MaxPrice != nil && it.Price > *s.MaxPrice) {
			continue
		}
		eligible[it.SKU] = it
	}
	var lines []string
	structured := make([]recommendationPick, 0, 2)
	for _, pick := range picks {
		it, exists := eligible[pick.SKU]
		reason, tradeoff := strings.TrimSpace(pick.Reason), strings.TrimSpace(pick.Tradeoff)
		allowed := it.verifiedProductTokens()
		if !exists || reason == "" || tradeoff == "" || unverifiedDetail.MatchString(reason+" "+tradeoff) ||
			!matchesVisitorLanguage(reason, en, allowed) || !matchesVisitorLanguage(tradeoff, en, allowed) {
			continue
		}
		delete(eligible, pick.SKU)
		if en {
			lines = append(lines, fmt.Sprintf("%s (%s) · ¥%.2f — %s Trade-off: %s", it.Name, it.SKU, it.Price, reason, tradeoff))
		} else {
			lines = append(lines, fmt.Sprintf("%s（%s）· ¥%.2f。%s 取舍是%s", it.Name, it.SKU, it.Price, reason, tradeoff))
		}
		structured = append(structured, recommendationPick{
			SKU:            it.SKU,
			Name:           it.Name,
			PriceCNY:       it.Price,
			Available:      it.Available,
			Warehouse:      it.Warehouse,
			Subtitle:       it.Subtitle,
			Specs:          append([]string(nil), it.Specs...),
			WarrantyPolicy: it.WarrantyPolicy,
			ImageURL:       it.ImageURL,
			Reason:         reason,
			Tradeoff:       tradeoff,
		})
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) == 0 {
		return unavailable, recommendationStatusInvalid, nil
	}
	return strings.Join(lines, "\n\n"), recommendationStatusRecommended, structured
}

// purchaseSpecSummary renders the active Purchase SPEC for the model tool result.
func (c recommendationConstraints) purchaseSpecSummary(includeSources bool) map[string]any {
	mode := c.effectiveBudgetMode()
	minPrice, maxPrice := c.effectivePriceRange()
	spec := map[string]any{
		"budget_mode":   mode,
		"min_available": c.effectiveMinAvailable(),
	}
	if c.Keyword != nil {
		spec["keyword"] = *c.Keyword
	}
	if c.hasBudget() {
		if minPrice != nil {
			spec["min_price_cny"] = *minPrice
		}
		if maxPrice != nil {
			spec["max_price_cny"] = *maxPrice
		}
		if c.MinTotalCNY != nil {
			spec["min_total_cny"] = *c.MinTotalCNY
		}
		if c.MaxTotalCNY != nil {
			spec["max_total_cny"] = *c.MaxTotalCNY
		}
		if c.TargetTotalCNY != nil {
			minTotal, maxTotal := aroundTotalBounds(*c.TargetTotalCNY)
			spec["target_total_cny"] = *c.TargetTotalCNY
			spec["effective_min_total_cny"] = minTotal
			spec["effective_max_total_cny"] = maxTotal
		}
	}
	if len(c.UseCases) > 0 {
		spec["use_cases"] = append([]string(nil), c.UseCases...)
	}
	if len(c.BrandPreferences.Preferred) > 0 || len(c.BrandPreferences.Excluded) > 0 {
		brands := map[string]any{}
		if len(c.BrandPreferences.Preferred) > 0 {
			brands["preferred"] = append([]string(nil), c.BrandPreferences.Preferred...)
		}
		if len(c.BrandPreferences.Excluded) > 0 {
			brands["excluded"] = append([]string(nil), c.BrandPreferences.Excluded...)
		}
		spec["brand_preferences"] = brands
	}
	if len(c.HardConstraints) > 0 {
		spec["hard_constraints"] = append([]string(nil), c.HardConstraints...)
	}
	if len(c.SoftPreferences) > 0 {
		spec["soft_preferences"] = append([]string(nil), c.SoftPreferences...)
	}
	if len(c.PendingConfirmations) > 0 {
		spec["pending_confirmations"] = append([]string(nil), c.PendingConfirmations...)
	}
	if includeSources && len(c.Sources) > 0 {
		sources := make(map[string]string, len(c.Sources))
		for k, v := range c.Sources {
			sources[k] = v
		}
		spec["sources"] = sources
	}
	return spec
}

func (c recommendationConstraints) relaxableConstraints() []string {
	var out []string
	if c.hasBudget() {
		out = append(out, "budget")
	}
	if c.effectiveMinAvailable() > 1 || c.MinAvailable != nil {
		out = append(out, "min_available")
	}
	if c.Keyword != nil {
		out = append(out, "keyword")
	}
	if len(c.BrandPreferences.Excluded) > 0 {
		out = append(out, "excluded_brand")
	}
	if len(c.HardConstraints) > 0 {
		out = append(out, "hard_constraints")
	}
	if len(c.UseCases) > 0 {
		out = append(out, "use_cases")
	}
	return out
}

func noMatchHint(catalogTotal int, relaxable []string, pending []string) string {
	hint := fmt.Sprintf("No product matches all active requirements among %d catalog products.", catalogTotal)
	if len(relaxable) > 0 {
		hint += " Ask the visitor which requirement to relax or confirm first: " + strings.Join(relaxable, ", ") + "."
	}
	if len(pending) > 0 {
		hint += " Pending confirmations: " + strings.Join(pending, ", ") + "."
	}
	return hint
}

// filterResult enforces the merged Purchase SPEC on a catalog tool response, so a
// model that forgets an earlier filter cannot revive an old or ineligible candidate.
func (c recommendationConstraints) filterResult(result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	rawItems, hasItems := result["items"]
	if !hasItems {
		return result
	}
	var rows []map[string]any
	if b, err := json.Marshal(rawItems); err == nil {
		_ = json.Unmarshal(b, &rows)
	}
	minAvail := c.effectiveMinAvailable()
	minPrice, maxPrice := c.effectivePriceRange()
	kw := ""
	if c.Keyword != nil {
		kw = strings.ToLower(strings.TrimSpace(*c.Keyword))
	}
	excludedBrands := make([]string, 0, len(c.BrandPreferences.Excluded))
	for _, brand := range c.BrandPreferences.Excluded {
		if trimmed := strings.ToLower(strings.TrimSpace(brand)); trimmed != "" {
			excludedBrands = append(excludedBrands, trimmed)
		}
	}
	filtered := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		price, _ := constraintFloat(row["price_cny"])
		avail, _ := constraintInt(row["available"])
		if strings.TrimSpace(fmt.Sprint(row["sku"])) == "" || price < 0 || avail < minAvail {
			continue
		}
		if minPrice != nil && price < *minPrice {
			continue
		}
		if maxPrice != nil && price > *maxPrice {
			continue
		}
		if kw != "" && !catalogRowMatches(row, kw) {
			continue
		}
		if len(excludedBrands) > 0 && catalogRowMatchesAny(row, excludedBrands) {
			continue
		}
		filtered = append(filtered, row)
	}
	out := make(map[string]any, len(result)+8)
	for k, v := range result {
		out[k] = v
	}
	out["items"] = filtered
	out["total"] = len(filtered)
	out["min_available"] = minAvail
	if minPrice != nil {
		out["min_price_cny"] = *minPrice
	} else {
		delete(out, "min_price_cny")
	}
	if maxPrice != nil {
		out["max_price_cny"] = *maxPrice
	} else {
		delete(out, "max_price_cny")
	}
	out["purchase_spec"] = c.purchaseSpecSummary(true)
	if raw, ok := result["product_details"]; ok {
		if kept := filterCatalogDetails(raw, filtered); len(kept) > 0 {
			out["product_details"] = kept
		} else {
			delete(out, "product_details")
		}
	}
	relaxable := c.relaxableConstraints()
	if len(filtered) == 0 {
		catalogTotal := len(rows)
		if raw, ok := result["catalog_total"]; ok {
			if parsed, valid := constraintInt(raw); valid && parsed > 0 {
				catalogTotal = parsed
			}
		}
		out["no_match"] = true
		out["catalog_total"] = catalogTotal
		out["relaxable_constraints"] = relaxable
		out["no_match_hint"] = noMatchHint(catalogTotal, relaxable, c.PendingConfirmations)
	} else {
		delete(out, "no_match")
		delete(out, "no_match_hint")
		delete(out, "relaxable_constraints")
	}
	return out
}

func catalogRowMatches(row map[string]any, keywordLower string) bool {
	return strings.Contains(strings.ToLower(catalogRowText(row)), keywordLower)
}

func catalogRowMatchesAny(row map[string]any, needles []string) bool {
	hay := strings.ToLower(catalogRowText(row))
	for _, needle := range needles {
		if needle != "" && strings.Contains(hay, needle) {
			return true
		}
	}
	return false
}

func catalogRowText(row map[string]any) string {
	var parts []string
	for _, field := range []string{"sku", "item_name", "subtitle", "description", "category"} {
		if v, ok := row[field]; ok && v != nil {
			parts = append(parts, fmt.Sprint(v))
		}
	}
	if specs, ok := row["specs"].([]any); ok {
		for _, s := range specs {
			parts = append(parts, fmt.Sprint(s))
		}
	} else if specs, ok := row["specs"].([]string); ok {
		parts = append(parts, specs...)
	}
	return strings.Join(parts, " ")
}

func filterCatalogDetails(raw any, filtered []map[string]any) []map[string]any {
	var details []map[string]any
	if b, err := json.Marshal(raw); err != nil || json.Unmarshal(b, &details) != nil {
		return nil
	}
	allowed := make(map[string]struct{}, len(filtered))
	for _, row := range filtered {
		if row == nil {
			continue
		}
		if sku := strings.ToUpper(strings.TrimSpace(fmt.Sprint(row["sku"]))); sku != "" {
			allowed[sku] = struct{}{}
		}
	}
	kept := make([]map[string]any, 0, len(details))
	seen := make(map[string]struct{}, len(details))
	for _, detail := range details {
		if detail == nil {
			continue
		}
		sku := strings.ToUpper(strings.TrimSpace(fmt.Sprint(detail["sku"])))
		if _, ok := allowed[sku]; !ok {
			continue
		}
		if _, dup := seen[sku]; dup {
			continue
		}
		seen[sku] = struct{}{}
		kept = append(kept, detail)
	}
	return kept
}
