package assistant

import (
	"context"
	"errors"
	"testing"
	"time"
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
