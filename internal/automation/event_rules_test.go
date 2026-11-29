package automation

import "testing"

func TestEvaluateConditions(t *testing.T) {
	t.Run("contains_any matches case-insensitively", func(t *testing.T) {
		conds := []RuleCondition{
			{Attribute: "message_text", Operator: "contains_any", Values: []string{"12315", "Complaint"}},
		}
		if !EvaluateConditions(conds, EventContext{MessageText: "我要打 12315 投诉你们"}) {
			t.Fatalf("expected Chinese keyword match")
		}
		if !EvaluateConditions(conds, EventContext{MessageText: "I will file a COMPLAINT today"}) {
			t.Fatalf("expected case-insensitive English match")
		}
		if EvaluateConditions(conds, EventContext{MessageText: "请问运费险怎么赔付？"}) {
			t.Fatalf("did not expect normal policy question to match")
		}
	})

	t.Run("multiple conditions use logical AND", func(t *testing.T) {
		conds := []RuleCondition{
			{Attribute: "buyer_tier", Operator: "eq", Values: []string{"vip"}},
			{Attribute: "wait_seconds", Operator: "gte", Values: []string{"120"}},
			{Attribute: "off_hours", Operator: "eq", Values: []string{"false"}},
		}
		if !EvaluateConditions(conds, EventContext{BuyerTier: "VIP", WaitSeconds: 180, OffHours: false}) {
			t.Fatalf("expected all AND conditions to match")
		}
		if EvaluateConditions(conds, EventContext{BuyerTier: "VIP", WaitSeconds: 60, OffHours: false}) {
			t.Fatalf("expected wait_seconds < 120 to fail")
		}
		if EvaluateConditions(conds, EventContext{BuyerTier: "VIP", WaitSeconds: 180, OffHours: true}) {
			t.Fatalf("expected off_hours=true to fail")
		}
	})

	t.Run("shorthand operator aliases work without attribute", func(t *testing.T) {
		conds := []RuleCondition{
			{Operator: "buyer_tier_eq", Values: []string{"gold"}},
			{Operator: "wait_seconds_gte", Values: []string{"30"}},
			{Operator: "off_hours_eq", Values: []string{"true"}},
		}
		if !EvaluateConditions(conds, EventContext{BuyerTier: "gold", WaitSeconds: 45, OffHours: true}) {
			t.Fatalf("expected shorthand operator aliases to match")
		}
	})

	t.Run("empty conditions always match", func(t *testing.T) {
		if !EvaluateConditions(nil, EventContext{EventType: "conversation_created"}) {
			t.Fatalf("expected empty conditions to match")
		}
	})
}
