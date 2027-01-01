package assistant

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
)

// Only requested after a shortlist call. Tool payloads are untrusted data.
const recommendationFormat = `For this recommendation, reply with JSON only: {"picks":[{"sku":"exact catalog sku","reason":"benefit","tradeoff":"limitation"}]}. Select at most two distinct items. Keep prices and SKU codes out of reason and tradeoff. If none qualify return {"picks":[]}.`

type catalogCandidate struct {
	SKU       string  `json:"sku"`
	Name      string  `json:"item_name"`
	Price     float64 `json:"price_cny"`
	Available int     `json:"available"`
}

type shortlist struct {
	Items        []catalogCandidate `json:"items"`
	MinAvailable int                `json:"min_available"`
	MaxPrice     *float64           `json:"max_price_cny"`
}

var unverifiedDetail = regexp.MustCompile(`(?i)sku[-_]|[¥￥$]|[0-9]\s*(元|CNY|USD|RMB)|https?://`)

// render validates the draft against the current tool result before any recommendation is streamed.
func (s shortlist) render(text string, en bool) (string, string) {
	unavailable, noMatch := "暂时无法核实合适的商品，请稍后重试。", "目前没有符合全部条件的商品。您愿意调整哪项要求？"
	if en {
		unavailable, noMatch = "I couldn't verify a suitable product. Please try again later.", "No products meet all your requirements. Which constraint would you like to change?"
	}
	if s.Items == nil {
		return unavailable, "unavailable"
	}
	if len(s.Items) == 0 {
		return noMatch, "no_match"
	}
	var draft struct {
		Picks []struct{ SKU, Reason, Tradeoff string }
	}
	if json.Unmarshal([]byte(adkruntime.StripMarkdownCodeFence(strings.TrimSpace(text))), &draft) != nil || draft.Picks == nil {
		return unavailable, "invalid"
	}
	if len(draft.Picks) == 0 {
		return noMatch, "no_match"
	}
	eligible := make(map[string]catalogCandidate)
	for _, it := range s.Items {
		if strings.TrimSpace(it.SKU) == "" || strings.TrimSpace(it.Name) == "" || it.Price < 0 || it.Available < max(1, s.MinAvailable) || (s.MaxPrice != nil && it.Price > *s.MaxPrice) {
			continue
		}
		eligible[it.SKU] = it
	}
	var lines []string
	for _, pick := range draft.Picks {
		it, ok := eligible[pick.SKU]
		reason, tradeoff := strings.TrimSpace(pick.Reason), strings.TrimSpace(pick.Tradeoff)
		if !ok || reason == "" || tradeoff == "" || unverifiedDetail.MatchString(reason+" "+tradeoff) {
			continue
		}
		delete(eligible, pick.SKU)
		if en {
			lines = append(lines, fmt.Sprintf("%s (%s) · ¥%.2f — %s Trade-off: %s", it.Name, it.SKU, it.Price, reason, tradeoff))
		} else {
			lines = append(lines, fmt.Sprintf("%s（%s）· ¥%.2f。%s 取舍是%s", it.Name, it.SKU, it.Price, reason, tradeoff))
		}
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) == 0 {
		return unavailable, "invalid"
	}
	return strings.Join(lines, "\n\n"), "recommended"
}
