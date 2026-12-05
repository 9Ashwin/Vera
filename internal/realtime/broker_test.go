package realtime_test

import (
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/realtime"
)

func TestBroker_CloseAndDone(t *testing.T) {
	t.Parallel()

	var nilBroker *realtime.Broker
	nilBroker.Close()
	if ch := nilBroker.Done(); ch != nil {
		t.Fatalf("expected nil Done channel on nil Broker, got %v", ch)
	}

	b := realtime.NewBroker(nil)
	select {
	case <-b.Done():
		t.Fatal("expected Done channel to remain open before Close()")
	default:
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			b.Close()
		})
	}
	wg.Wait()

	select {
	case <-b.Done():
	case <-time.After(time.Second):
		t.Fatal("expected Done channel to be closed after Close()")
	}
}
