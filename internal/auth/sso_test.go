package auth

import (
	"context"
	"testing"
	"time"
)

func TestSSOTicketStore_AtomicConsumeAndExpiry(t *testing.T) {
	store := NewSSOTicketStore(nil)
	ctx := context.Background()

	payload := ssoTicketPayload{
		OperatorID:  "op-123",
		WorkspaceID: "ws-456",
		Role:        string(RoleOperator),
	}
	if err := store.Save(ctx, "hash-abc", payload); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, ok, err := store.Consume(ctx, "hash-abc")
	if err != nil {
		t.Fatalf("first Consume error: %v", err)
	}
	if !ok || got.OperatorID != "op-123" || got.WorkspaceID != "ws-456" {
		t.Fatalf("unexpected payload on first consume: ok=%v got=%+v", ok, got)
	}

	// Replay must fail because consume is single-use.
	if _, ok2, err := store.Consume(ctx, "hash-abc"); err != nil || ok2 {
		t.Fatalf("expected replay consume to return ok=false, got ok=%v err=%v", ok2, err)
	}

	// Expired entries must not be returned.
	expStore := NewSSOTicketStore(nil)
	expStore.ttl = -time.Second
	if err := expStore.Save(ctx, "hash-expired", payload); err != nil {
		t.Fatalf("Save expired failed: %v", err)
	}
	if _, okExp, err := expStore.Consume(ctx, "hash-expired"); err != nil || okExp {
		t.Fatalf("expected expired ticket consume to return ok=false, got ok=%v err=%v", okExp, err)
	}
}

func TestSSORoleCapAndTargetPathSanitization(t *testing.T) {
	if got := sanitizeProvisionedRole(RoleOwner); got != RoleAdmin {
		t.Fatalf("expected owner to be capped at admin, got %q", got)
	}
	if got := sanitizeProvisionedRole(RoleAdmin); got != RoleAdmin {
		t.Fatalf("expected admin preserved, got %q", got)
	}
	if got := sanitizeProvisionedRole(Role("unknown")); got != RoleOperator {
		t.Fatalf("expected unknown role to default to operator, got %q", got)
	}

	cases := []struct {
		in   string
		want string
	}{
		{"", "/desk"},
		{"https://evil.example.com", "/desk"},
		{"//evil.example.com/desk", "/desk"},
		{"/chat", "/desk"},
		{"/desk/knowledge?tab=mining", "/desk/knowledge?tab=mining"},
		{"/desk\r\nSet-Cookie: bad=1", "/desk"},
	}
	for _, tc := range cases {
		if got := normalizeDeskEmbedTarget(tc.in); got != tc.want {
			t.Errorf("normalizeDeskEmbedTarget(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
