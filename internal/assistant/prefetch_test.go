package assistant

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	rootskills "github.com/9Ashwin/vera/skills"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

func TestCollectContextBlocksParallelPreservesOrderAndCancelsOnError(t *testing.T) {
	t.Parallel()

	p1 := func(context.Context, string) (string, error) {
		time.Sleep(15 * time.Millisecond)
		return "first", nil
	}
	p2 := func(context.Context, string) (string, error) {
		return "   ", nil
	}
	p3 := func(context.Context, string) (string, error) {
		return "third", nil
	}

	blocks, err := collectContextBlocksParallel(context.Background(), []ContextProvider{p1, nil, p2, p3}, "hello")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(blocks) != 2 || blocks[0] != "first" || blocks[1] != "third" {
		t.Fatalf("blocks = %#v, want [first third]", blocks)
	}

	wantErr := errors.New("boom")
	canceled := make(chan bool, 1)
	slowPeer := func(ctx context.Context, _ string) (string, error) {
		<-ctx.Done()
		canceled <- true
		return "", ctx.Err()
	}
	failing := func(context.Context, string) (string, error) {
		return "", wantErr
	}

	_, err = collectContextBlocksParallel(context.Background(), []ContextProvider{slowPeer, failing}, "hello")
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("expected sibling context provider to be canceled on error")
	}
}

func TestPrepareExecutionInputs_SkillFilteringAndMCPCleanup(t *testing.T) {
	t.Parallel()

	wsID := uuid.New()
	cleaned := false
	eng := NewEngine(nil, nil)
	eng.Configure(EngineOptions{
		SkillSourceFactory: func(_ uuid.UUID) skill.Source {
			return adkruntime.NewMergedSkillSource(adkruntime.MergedSkillSourceConfig{
				EmbeddedFS: rootskills.FS,
			})
		},
		MCPToolsetsProvider: func(_ context.Context, gotWS uuid.UUID) ([]tool.Toolset, func(), error) {
			if gotWS != wsID {
				t.Fatalf("unexpected workspaceID %s", gotWS)
			}
			ts := adkruntime.NewStaticToolset("mock_mcp", nil)
			return []tool.Toolset{ts}, func() { cleaned = true }, nil
		},
	})

	prep, err := eng.prepareExecutionInputs(context.Background(), RunInput{
		WorkspaceID:    wsID,
		SkillSlugs:     []string{"return-refund"},
		SkillOverrides: map[string]string{"product-recommendation": "Do not bypass the profile."},
		UserMessage:    "想退货",
	})
	if err != nil {
		t.Fatalf("prepareExecutionInputs error: %v", err)
	}
	if len(prep.mcpToolsets) != 1 || prep.cleanup == nil {
		t.Fatalf("expected 1 MCP toolset + cleanup fn, got %d / %v", len(prep.mcpToolsets), prep.cleanup != nil)
	}
	prep.cleanup()
	if !cleaned {
		t.Fatalf("expected MCP cleanup closure to run")
	}

	fms, err := prep.skillSrc.ListFrontmatters(context.Background())
	if err != nil {
		t.Fatalf("ListFrontmatters error: %v", err)
	}
	if len(fms) != 1 || fms[0].Name != "return-refund" {
		t.Fatalf("expected skill source filtered to [return-refund], got %+v", fms)
	}
}
