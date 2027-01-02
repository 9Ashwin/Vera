package adkruntime

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestTenantScopedServicesIsolateWorkspacesAndBlockCrossTenantID(t *testing.T) {
	wsA := uuid.New()
	wsB := uuid.New()
	ctxA := WithTenantWorkspace(t.Context(), wsA)
	ctxB := WithTenantWorkspace(t.Context(), wsB)

	sessSvc := NewTenantScopedSessionService(session.InMemoryService())
	memSvc := NewTenantScopedMemoryService(memory.InMemoryService())
	artSvc := NewTenantScopedArtifactService(artifact.InMemoryService())

	// Create identical user_id/session_id in both workspaces.
	resA, err := sessSvc.Create(ctxA, &session.CreateRequest{
		AppName:   DefaultAppName,
		UserID:    "alice",
		SessionID: "sess-1",
		State:     map[string]any{"secret": "tenant-a-only"},
	})
	if err != nil {
		t.Fatalf("Create A: %v", err)
	}
	if resA.Session.UserID() != "alice" || resA.Session.AppName() != DefaultAppName {
		t.Fatalf("expected unscoped view for caller A, got app=%q user=%q", resA.Session.AppName(), resA.Session.UserID())
	}

	// Workspace B must NOT see Workspace A's session.
	if _, err := sessSvc.Get(ctxB, &session.GetRequest{AppName: DefaultAppName, UserID: "alice", SessionID: "sess-1"}); err == nil {
		t.Fatal("expected Workspace B Get to miss Workspace A's session")
	}

	// Workspace B passing explicit "<wsA>:alice" must be denied.
	if _, err := sessSvc.Get(ctxB, &session.GetRequest{AppName: DefaultAppName, UserID: wsA.String() + ":alice", SessionID: "sess-1"}); !errors.Is(err, ErrCrossTenantAccess) {
		t.Fatalf("expected ErrCrossTenantAccess, got %v", err)
	}

	// Append event to A and add to memory; B must see 0 hits.
	ev := session.NewEvent(ctxA, "inv-1")
	ev.Author = "user"
	ev.Content = genai.NewContentFromText("tenant A private warranty note", genai.RoleUser)
	if err := sessSvc.AppendEvent(ctxA, resA.Session, ev); err != nil {
		t.Fatalf("AppendEvent A: %v", err)
	}
	if err := memSvc.AddSessionToMemory(ctxA, resA.Session); err != nil {
		t.Fatalf("AddSessionToMemory A: %v", err)
	}
	memB, err := memSvc.SearchMemory(ctxB, &memory.SearchRequest{AppName: DefaultAppName, UserID: "alice", Query: "warranty"})
	if err != nil {
		t.Fatalf("SearchMemory B: %v", err)
	}
	if len(memB.Memories) != 0 {
		t.Fatalf("expected 0 memory leaks to Workspace B, got %d", len(memB.Memories))
	}

	// Artifact isolation.
	if _, err := artSvc.Save(ctxA, &artifact.SaveRequest{
		AppName:   DefaultAppName,
		UserID:    "alice",
		SessionID: "sess-1",
		FileName:  "receipt.txt",
		Part:      genai.NewPartFromText("wsA-secret"),
	}); err != nil {
		t.Fatalf("Save artifact A: %v", err)
	}
	listB, err := artSvc.List(ctxB, &artifact.ListRequest{AppName: DefaultAppName, UserID: "alice", SessionID: "sess-1"})
	if err != nil {
		t.Fatalf("List artifacts B: %v", err)
	}
	if len(listB.FileNames) != 0 {
		t.Fatalf("expected 0 artifact leaks to Workspace B, got %v", listB.FileNames)
	}
}
