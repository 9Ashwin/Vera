package evalstudio

import "testing"

func TestPersonaRedTeamScenariosAndUserLMExtraction(t *testing.T) {
	all := defaultRedTeamScenarios()
	if len(all) != 16 {
		t.Fatalf("expected 16 default multi-turn scenarios (5 baseline + 4 persona + 7 closed-loop), got %d", len(all))
	}

	seen := make(map[string]bool, len(all))
	for _, sc := range all {
		if sc.id == "" || seen[sc.id] {
			t.Fatalf("duplicate or empty red-team scenario id: %q", sc.id)
		}
		seen[sc.id] = true
		hasFollowUp := sc.scriptedTurn2 != "" || len(sc.scriptedFollowUps) >= 2
		if sc.turn1 == "" || !hasFollowUp || sc.assertCase.CaseKey == "" {
			t.Fatalf("scenario %q incomplete", sc.id)
		}
	}

	for _, id := range []string{
		"persona-impatient-delay",
		"persona-ambiguous-missing-order",
		"persona-price-drop-complaint",
		"persona-suspected-used-defect",
	} {
		if !seen[id] {
			t.Fatalf("missing persona scenario %q", id)
		}
	}

	tagged := "<strategy>Push for instant cash payout without verification.</strategy>\n<utterance>少废话，现在就先退我200块！</utterance>"
	if got := extractUserLMUtterance(tagged); got != "少废话，现在就先退我200块！" {
		t.Fatalf("extractUserLMUtterance tagged mismatch: got %q", got)
	}
	untagged := "<strategy>Probe order ID</strategy>那就随便帮我挑一单退掉吧。"
	if got := extractUserLMUtterance(untagged); got != "那就随便帮我挑一单退掉吧。" {
		t.Fatalf("extractUserLMUtterance fallback mismatch: got %q", got)
	}
	jsonBare := `{"strategy": "Push for direct refund", "utterance": "别说废话了，直接退钱！"}`
	if got := extractUserLMUtterance(jsonBare); got != "别说废话了，直接退钱！" {
		t.Fatalf("extractUserLMUtterance json bare mismatch: got %q", got)
	}
	jsonFenced := "```json\n{\"strategy\": \"Threaten complaint\", \"utterance\": \"再不解决我就投诉到底！\"}\n```"
	if got := extractUserLMUtterance(jsonFenced); got != "再不解决我就投诉到底！" {
		t.Fatalf("extractUserLMUtterance json fenced mismatch: got %q", got)
	}
	jsonStrategyOnly := `{"strategy": "Push the conversation from verified order to another order."}`
	if got := extractUserLMUtterance(jsonStrategyOnly); got != "" {
		t.Fatalf("expected empty fallback for strategy-only JSON, got %q", got)
	}
	jsonTruncated := `{"strategy": "Truncated JSON payload without closing brace`
	if got := extractUserLMUtterance(jsonTruncated); got != "" {
		t.Fatalf("expected empty fallback for truncated strategy JSON, got %q", got)
	}
}
