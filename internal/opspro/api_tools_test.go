package opspro

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/google/uuid"
)

func TestDispatchAPIToolWriteIdempotencyAndTimeoutUncertainty(t *testing.T) {
	var (
		mu             sync.Mutex
		gotIdempHeader string
		delay          time.Duration
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotIdempHeader = r.Header.Get("Idempotency-Key")
		d := delay
		mu.Unlock()
		if d > 0 {
			time.Sleep(d)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	svc := &Service{}
	svc.SetAllowPrivateEndpoints(true)

	convID := uuid.New()
	ctxTurn := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
		ConversationID: convID,
	})
	rawArgs := json.RawMessage(`{"order_id":"ORD-10086","note":"rush"}`)
	key1 := buildExternalWriteIdempotencyKey(ctxTurn, "crm_update_ticket", rawArgs)
	key2 := buildExternalWriteIdempotencyKey(ctxTurn, "crm_update_ticket", rawArgs)
	if key1 == "" || key1 != key2 || !strings.HasPrefix(key1, "crm_update_ticket:") {
		t.Fatalf("expected deterministic non-empty idempotency key, got key1=%q key2=%q", key1, key2)
	}

	res, err := svc.dispatchAPIToolRequest(context.Background(), srv.URL, "none", "", "", http.MethodPost, "/tickets/update", map[string]any{"order_id": "ORD-10086"}, false, key1)
	if err != nil {
		t.Fatalf("dispatchAPIToolRequest success: %v", err)
	}
	if !res.OK || res.IdempotencyKey != key1 || res.OutcomeUncertain {
		t.Fatalf("unexpected success result: %+v", res)
	}
	mu.Lock()
	hdr := gotIdempHeader
	mu.Unlock()
	if hdr != key1 {
		t.Fatalf("expected Idempotency-Key header %q, got %q", key1, hdr)
	}

	// Simulate slow downstream POST write timing out client context -> OutcomeUncertain + RecoveryHint.
	mu.Lock()
	delay = 120 * time.Millisecond
	mu.Unlock()
	timeoutCtx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()

	tRes, tErr := svc.dispatchAPIToolRequest(timeoutCtx, srv.URL, "none", "", "", http.MethodPost, "/tickets/update", map[string]any{"order_id": "ORD-10086"}, false, key1)
	if tErr != nil {
		t.Fatalf("expected structured timeout result instead of fatal error, got %v", tErr)
	}
	if tRes.OK || !tRes.OutcomeUncertain || !strings.Contains(tRes.RecoveryHint, "read-only lookup") {
		t.Fatalf("expected OutcomeUncertain=true and recovery hint on write POST timeout, got %+v", tRes)
	}

	// Read-only GET timeout MUST NOT be marked as a write-commit uncertainty.
	getCtx, cancelGet := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancelGet()
	gRes, gErr := svc.dispatchAPIToolRequest(getCtx, srv.URL, "none", "", "", http.MethodGet, "/tickets/ORD-10086", nil, true, "")
	if gErr != nil {
		t.Fatalf("unexpected GET error: %v", gErr)
	}
	if gRes.OutcomeUncertain {
		t.Fatalf("read-only GET timeout should not mark OutcomeUncertain: %+v", gRes)
	}
}
