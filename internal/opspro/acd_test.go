package opspro

import (
	"testing"

	"github.com/google/uuid"
)

func TestSelectBestOperator(t *testing.T) {
	opA := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	opB := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	opC := uuid.MustParse("00000000-0000-0000-0000-000000000003")

	t.Run("picks least-loaded online operator matching skill group", func(t *testing.T) {
		candidates := []OperatorCandidate{
			{ID: opA, Name: "Alice", Status: "online", IsActive: true, MaxConcurrentChats: 5, ActiveChatCount: 3, SkillGroups: []string{"after_sales"}},
			{ID: opB, Name: "Bob", Status: "online", IsActive: true, MaxConcurrentChats: 5, ActiveChatCount: 1, SkillGroups: []string{"after_sales"}},
			{ID: opC, Name: "Cara", Status: "online", IsActive: true, MaxConcurrentChats: 5, ActiveChatCount: 0, SkillGroups: []string{"general"}},
		}
		got, ok := SelectBestOperator(candidates, "after_sales")
		if !ok || got.ID != opB {
			t.Fatalf("expected Bob (least loaded after_sales), got (%+v, %v)", got, ok)
		}
	})

	t.Run("excludes offline, busy, inactive, and full-capacity operators", func(t *testing.T) {
		candidates := []OperatorCandidate{
			{ID: opA, Status: "busy", IsActive: true, MaxConcurrentChats: 5, ActiveChatCount: 0, SkillGroups: []string{"vip"}},
			{ID: opB, Status: "online", IsActive: true, MaxConcurrentChats: 2, ActiveChatCount: 2, SkillGroups: []string{"vip"}},
			{ID: opC, Status: "online", IsActive: false, MaxConcurrentChats: 5, ActiveChatCount: 0, SkillGroups: []string{"vip"}},
		}
		if got, ok := SelectBestOperator(candidates, "vip"); ok {
			t.Fatalf("expected no eligible operator, got %+v", got)
		}
	})

	t.Run("wildcard skill group matches any queue", func(t *testing.T) {
		candidates := []OperatorCandidate{
			{ID: opA, Name: "Super", Status: "online", IsActive: true, MaxConcurrentChats: 5, ActiveChatCount: 0, SkillGroups: []string{"*"}},
		}
		got, ok := SelectBestOperator(candidates, "vip")
		if !ok || got.ID != opA {
			t.Fatalf("expected wildcard operator match, got (%+v, %v)", got, ok)
		}
	})

	t.Run("tie breaks by lower load ratio when active count matches", func(t *testing.T) {
		candidates := []OperatorCandidate{
			{ID: opA, Name: "SmallCap", Status: "online", IsActive: true, MaxConcurrentChats: 2, ActiveChatCount: 1, SkillGroups: []string{"general"}},
			{ID: opB, Name: "LargeCap", Status: "online", IsActive: true, MaxConcurrentChats: 10, ActiveChatCount: 1, SkillGroups: []string{"general"}},
		}
		got, ok := SelectBestOperator(candidates, "general")
		if !ok || got.ID != opB {
			t.Fatalf("expected LargeCap (1/10 < 1/2), got (%+v, %v)", got, ok)
		}
	})
}
