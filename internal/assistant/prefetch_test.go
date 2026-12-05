package assistant

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

type stubSkillSource struct {
	instructions map[string]string
}

func (s *stubSkillSource) ListFrontmatters(context.Context) ([]*skill.Frontmatter, error) {
	return nil, nil
}

func (s *stubSkillSource) LoadFrontmatter(_ context.Context, name string) (*skill.Frontmatter, error) {
	return &skill.Frontmatter{Name: name}, nil
}

func (s *stubSkillSource) LoadInstructions(_ context.Context, name string) (string, error) {
	if v, ok := s.instructions[name]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

func (s *stubSkillSource) ListResources(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (s *stubSkillSource) LoadResource(context.Context, string, string) (io.ReadCloser, error) {
	return nil, errors.New("not implemented")
}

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

func TestBuildInlineMatchedSOPBlock(t *testing.T) {
	t.Parallel()

	src := &stubSkillSource{
		instructions: map[string]string{
			"return-refund": "SOP Return Steps",
			"invoice":       "SOP Invoice Fields",
		},
	}

	got := buildInlineMatchedSOPBlock(context.Background(), src, "耳机收到坏了想退货退款，顺便问下怎么重开专票")
	if !strings.Contains(got, "Preloaded Active Service SOP: return-refund") || !strings.Contains(got, "SOP Return Steps") {
		t.Fatalf("expected preloaded return-refund SOP, got %q", got)
	}
	if !strings.Contains(got, "Preloaded Active Service SOP: invoice") || !strings.Contains(got, "SOP Invoice Fields") {
		t.Fatalf("expected preloaded invoice SOP, got %q", got)
	}

	empty := buildInlineMatchedSOPBlock(context.Background(), src, "你好呀")
	if empty != "" {
		t.Fatalf("expected empty SOP preload on generic greeting, got %q", empty)
	}
}
