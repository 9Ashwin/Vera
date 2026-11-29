package opspro

import "testing"

func TestValidateMacroActions(t *testing.T) {
	t.Run("valid multi-step macro", func(t *testing.T) {
		actions := []MacroAction{
			{Type: "assign_skill_group", Value: "after_sales"},
			{Type: "add_tag", Value: "damaged-claim"},
			{Type: "create_ticket", Value: "Damaged claim", Meta: map[string]string{"priority": "urgent"}},
			{Type: "send_reply", Value: "We are on it!"},
			{Type: "resolve_conversation"},
		}
		if err := ValidateMacroActions(actions); err != nil {
			t.Fatalf("expected valid actions, got error: %v", err)
		}
	})

	t.Run("empty actions rejected", func(t *testing.T) {
		if err := ValidateMacroActions(nil); err == nil {
			t.Fatalf("expected error for empty actions")
		}
	})

	t.Run("unsupported action type rejected", func(t *testing.T) {
		if err := ValidateMacroActions([]MacroAction{{Type: "drop_database"}}); err == nil {
			t.Fatalf("expected error for unsupported action type")
		}
	})

	t.Run("missing value on value-required action rejected", func(t *testing.T) {
		for _, kind := range []string{"assign_skill_group", "add_tag", "send_reply"} {
			if err := ValidateMacroActions([]MacroAction{{Type: kind, Value: "   "}}); err == nil {
				t.Fatalf("expected error for missing value on %s", kind)
			}
		}
	})

	t.Run("more than 10 actions rejected", func(t *testing.T) {
		tooMany := make([]MacroAction, 11)
		for i := range tooMany {
			tooMany[i] = MacroAction{Type: "add_tag", Value: "t"}
		}
		if err := ValidateMacroActions(tooMany); err == nil {
			t.Fatalf("expected error for >10 actions")
		}
	})
}
