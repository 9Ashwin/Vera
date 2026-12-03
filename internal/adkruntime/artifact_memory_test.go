package adkruntime_test

import (
	"bytes"
	"errors"
	"io/fs"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/adkruntime"
)

func TestPGArtifactService_CRUDVersioningAndUserScope(t *testing.T) {
	pool := openTestPGPool(t)
	appName := "vera_artifact_" + uuid.NewString()[:8]
	cleanupADKAppData(t, pool, appName)

	svc := adkruntime.NewPGArtifactService(pool)
	ctx := t.Context()

	// Save v0 (text) and v1 (binary PNG) for session-scoped artifact.
	save0, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName:        appName,
		UserID:         "buyer-1",
		SessionID:      "sess-1",
		FileName:       "claim.txt",
		Part:           genai.NewPartFromText("first version"),
		CustomMetadata: map[string]any{"source": "chat", "attempt": 1},
	})
	if err != nil {
		t.Fatalf("Save v0: %v", err)
	}
	if save0.Version != 0 {
		t.Fatalf("v0 = %d, want 0", save0.Version)
	}

	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x01, 0x02}
	save1, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
		Part:      genai.NewPartFromBytes(pngBytes, "image/png"),
	})
	if err != nil {
		t.Fatalf("Save v1: %v", err)
	}
	if save1.Version != 1 {
		t.Fatalf("v1 = %d, want 1", save1.Version)
	}

	// Save user-scoped artifact visible across sessions.
	userSave, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "user:vip_profile.txt",
		Part:      genai.NewPartFromText("VIP Tier Gold"),
	})
	if err != nil {
		t.Fatalf("Save user-scoped: %v", err)
	}
	if userSave.Version != 0 {
		t.Fatalf("user-scoped version = %d, want 0", userSave.Version)
	}

	// Load latest from sess-1 returns v1 PNG.
	latest, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
	})
	if err != nil {
		t.Fatalf("Load latest: %v", err)
	}
	if latest.Part.InlineData == nil || latest.Part.InlineData.MIMEType != "image/png" || !bytes.Equal(latest.Part.InlineData.Data, pngBytes) {
		t.Fatalf("Load latest mismatch: %+v", latest.Part)
	}

	// Load v0 returns text part.
	loaded0, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
		Version:   new(int64(0)),
	})
	if err != nil {
		t.Fatalf("Load v0: %v", err)
	}
	if loaded0.Part.Text != "first version" {
		t.Fatalf("Load v0 text = %q, want %q", loaded0.Part.Text, "first version")
	}

	// GetArtifactVersion checks custom metadata string conversion & MIME type.
	meta0, err := svc.GetArtifactVersion(ctx, &artifact.GetArtifactVersionRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
		Version:   new(int64(0)),
	})
	if err != nil {
		t.Fatalf("GetArtifactVersion v0: %v", err)
	}
	if meta0.ArtifactVersion.MimeType != "text/plain" || meta0.ArtifactVersion.CustomMetadata["attempt"] != "1" {
		t.Fatalf("unexpected v0 metadata: %+v", meta0.ArtifactVersion)
	}

	// Versions lists [0, 1].
	vers, err := svc.Versions(ctx, &artifact.VersionsRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
	})
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if !slices.Equal(vers.Versions, []int64{0, 1}) {
		t.Fatalf("Versions = %v, want [0 1]", vers.Versions)
	}

	// User-scoped artifact is visible and loadable from a completely different session (sess-2).
	list2, err := svc.List(ctx, &artifact.ListRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-2",
	})
	if err != nil {
		t.Fatalf("List sess-2: %v", err)
	}
	if !slices.Equal(list2.FileNames, []string{"user:vip_profile.txt"}) {
		t.Fatalf("List sess-2 = %v, want [user:vip_profile.txt]", list2.FileNames)
	}
	loadedUser, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-2",
		FileName:  "user:vip_profile.txt",
	})
	if err != nil || loadedUser.Part.Text != "VIP Tier Gold" {
		t.Fatalf("Load user-scoped from sess-2: part=%+v err=%v", loadedUser, err)
	}

	// Path traversal must be rejected.
	if _, err := svc.Save(ctx, &artifact.SaveRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "../escape.txt",
		Part:      genai.NewPartFromText("bad"),
	}); err == nil {
		t.Fatal("expected path traversal rejection on Save")
	}

	// Delete v0 then delete all versions, verifying fs.ErrNotExist.
	if err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
		Version:   new(int64(0)),
	}); err != nil {
		t.Fatalf("Delete v0: %v", err)
	}
	if _, err := svc.Load(ctx, &artifact.LoadRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
		Version:   new(int64(0)),
	}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Load deleted v0 err = %v, want fs.ErrNotExist", err)
	}

	if err := svc.Delete(ctx, &artifact.DeleteRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
	}); err != nil {
		t.Fatalf("Delete all: %v", err)
	}
	if _, err := svc.Versions(ctx, &artifact.VersionsRequest{
		AppName:   appName,
		UserID:    "buyer-1",
		SessionID: "sess-1",
		FileName:  "claim.txt",
	}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Versions after delete err = %v, want fs.ErrNotExist", err)
	}
}

func TestPGMemoryService_AddDedupAndRankedSearch(t *testing.T) {
	pool := openTestPGPool(t)
	appName := "vera_memory_" + uuid.NewString()[:8]
	cleanupADKAppData(t, pool, appName)

	sessSvc := adkruntime.NewPGSessionService(pool)
	memSvc := adkruntime.NewPGMemoryService(pool)
	ctx := t.Context()

	created, err := sessSvc.Create(ctx, &session.CreateRequest{
		AppName:   appName,
		UserID:    "buyer-alice",
		SessionID: "sess-mem-1",
	})
	if err != nil {
		t.Fatalf("Create session: %v", err)
	}

	baseTS := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	ev1 := &session.Event{
		ID:           "ev-1",
		Author:       "user",
		InvocationID: "inv-1",
		Timestamp:    baseTS,
		LLMResponse: model.LLMResponse{
			Content: &genai.Content{
				Role: genai.RoleUser,
				Parts: []*genai.Part{
					{Text: "hidden internal thought", Thought: true},
					{Text: "我购买了机械键盘订单 ORD-9001，需要开具电子增值税发票"},
				},
			},
			CustomMetadata: map[string]any{"channel": "web"},
		},
	}
	ev2 := &session.Event{
		ID:           "ev-2",
		Author:       "assistant",
		InvocationID: "inv-1",
		Timestamp:    baseTS.Add(time.Minute),
		LLMResponse: model.LLMResponse{
			Content: genai.NewContentFromText("ORD-9001 发票已登记，默认接收邮箱 alice@example.com", genai.RoleModel),
		},
	}

	if err := sessSvc.AppendEvent(ctx, created.Session, ev1); err != nil {
		t.Fatalf("AppendEvent ev1: %v", err)
	}
	if err := sessSvc.AppendEvent(ctx, created.Session, ev2); err != nil {
		t.Fatalf("AppendEvent ev2: %v", err)
	}

	// Re-fetch session and ingest twice to verify event-ID deduplication.
	loaded, err := sessSvc.Get(ctx, &session.GetRequest{AppName: appName, UserID: "buyer-alice", SessionID: "sess-mem-1"})
	if err != nil {
		t.Fatalf("Get session: %v", err)
	}
	if err := memSvc.AddSessionToMemory(ctx, loaded.Session); err != nil {
		t.Fatalf("AddSessionToMemory 1: %v", err)
	}
	if err := memSvc.AddSessionToMemory(ctx, loaded.Session); err != nil {
		t.Fatalf("AddSessionToMemory 2: %v", err)
	}

	// Also test incremental EventAdder with duplicate ev-1 + new ev-3.
	if err := memory.AddEventsToMemory(ctx, memSvc, &memory.AddEventsRequest{
		AppName:   appName,
		UserID:    "buyer-alice",
		SessionID: "sess-mem-1",
		Events: []*session.Event{
			ev1,
			{
				ID:           "ev-3",
				Author:       "user",
				InvocationID: "inv-2",
				Timestamp:    baseTS.Add(2 * time.Minute),
				LLMResponse: model.LLMResponse{
					Content: genai.NewContentFromText("Prefer SF Express courier for fragile shipments", genai.RoleUser),
				},
			},
		},
	}); err != nil {
		t.Fatalf("AddEventsToMemory: %v", err)
	}

	// Thought text must never be searchable.
	thoughtRes, err := memSvc.SearchMemory(ctx, &memory.SearchRequest{
		AppName: appName,
		UserID:  "buyer-alice",
		Query:   "hidden internal thought",
	})
	if err != nil {
		t.Fatalf("SearchMemory thought: %v", err)
	}
	if len(thoughtRes.Memories) != 0 {
		t.Fatalf("expected thought part excluded from memory search, got %+v", thoughtRes.Memories)
	}

	// Multi-token mixed CJK + ASCII query must rank both matching events without duplicates.
	res, err := memSvc.SearchMemory(ctx, &memory.SearchRequest{
		AppName: appName,
		UserID:  "buyer-alice",
		Query:   "ORD-9001 发票",
	})
	if err != nil {
		t.Fatalf("SearchMemory: %v", err)
	}
	if len(res.Memories) != 2 {
		t.Fatalf("SearchMemory len = %d, want 2 (deduplicated)", len(res.Memories))
	}

	// Different user must not see buyer-alice's memories.
	otherRes, err := memSvc.SearchMemory(ctx, &memory.SearchRequest{
		AppName: appName,
		UserID:  "buyer-bob",
		Query:   "ORD-9001",
	})
	if err != nil {
		t.Fatalf("SearchMemory other user: %v", err)
	}
	if len(otherRes.Memories) != 0 {
		t.Fatalf("expected user isolation, got %d results for buyer-bob", len(otherRes.Memories))
	}
}
