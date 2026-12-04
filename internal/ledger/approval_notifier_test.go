package ledger

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/google/uuid"
)

func waitApprovalEvent(t *testing.T, ch <-chan ApprovalEvent) ApprovalEvent {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for approval notification event")
		return ApprovalEvent{}
	}
}

func TestApprovalNotifierLifecycleAndKindFilter(t *testing.T) {
	lStore := newMemLedgerStore()
	lSvc := newServiceWithStore(lStore)
	aStore := newMemApprovalStore(lStore)

	var failNext atomic.Bool
	appSvc := newApprovalServiceWithStore(aStore, lSvc, nil, nil, func(_ context.Context, _, _ string, args map[string]any, _ string) (any, error) {
		if failNext.Load() {
			return nil, errors.New("gateway timeout")
		}
		return map[string]any{"refunded": true, "order_id": args["order_id"]}, nil
	})

	events := make(chan ApprovalEvent, 10)
	appSvc.SetNotifier(func(_ context.Context, ev ApprovalEvent) {
		events <- ev
	})

	wsID := uuid.New()
	convID := uuid.New()
	visitor := auth.Principal{WorkspaceID: wsID, SubjectID: uuid.New(), Kind: auth.PrincipalVisitor}
	opApprove := auth.Principal{WorkspaceID: wsID, SubjectID: uuid.New(), Name: "王主管", Role: auth.RoleOperator, Kind: auth.PrincipalOperator}
	opReject := auth.Principal{WorkspaceID: wsID, SubjectID: uuid.New(), Name: "李经理", Role: auth.RoleOperator, Kind: auth.PrincipalOperator}

	// 1. Visitor Confirmation MUST NOT trigger operator approval notifications.
	confRec, err := appSvc.RequestApproval(t.Context(), wsID, convID, KindConfirmation, "tc-conf", "create_refund", "Self confirm", map[string]any{
		"order_id": "ORD-LOW-1",
		"amount":   99.0,
	}, "buyer-conf")
	if err != nil {
		t.Fatalf("RequestApproval confirmation: %v", err)
	}
	if _, err := appSvc.DecideVisitorConfirmation(t.Context(), visitor, uuid.UUID(confRec.ID.Bytes), true, "ok"); err != nil {
		t.Fatalf("DecideVisitorConfirmation: %v", err)
	}

	// 2. KindApproval created -> approve (failed) -> retry (succeeded).
	failNext.Store(true)
	appRec, err := appSvc.RequestApproval(t.Context(), wsID, convID, KindApproval, "tc-app-1", "create_refund", "超限额退款", map[string]any{
		"order_id": "ORD-HIGH-1",
		"amount":   899.5,
		"reason":   "7天无理由",
	}, "buyer-vip")
	if err != nil {
		t.Fatalf("RequestApproval approval: %v", err)
	}
	created := waitApprovalEvent(t, events)
	if created.EventType != "created" || created.Status != "pending" || created.OrderID != "ORD-HIGH-1" || created.AmountCNY != 899.5 || created.Reason != "7天无理由" || created.BuyerExternalID != "buyer-vip" {
		t.Fatalf("unexpected created event: %+v", created)
	}

	if _, err := appSvc.DecideOperatorApproval(t.Context(), opApprove, uuid.UUID(appRec.ID.Bytes), true, "同意退款"); err != nil {
		t.Fatalf("DecideOperatorApproval approve: %v", err)
	}
	decidedFail := waitApprovalEvent(t, events)
	if decidedFail.EventType != "decided" || decidedFail.Status != "approved" || decidedFail.ExecutionStatus != "failed" || decidedFail.ActorName != "王主管" || decidedFail.DecisionNote != "同意退款" || decidedFail.ErrorMessage == "" {
		t.Fatalf("unexpected failed decided event: %+v", decidedFail)
	}

	failNext.Store(false)
	if _, err := appSvc.RetryExecution(t.Context(), opApprove, uuid.UUID(appRec.ID.Bytes)); err != nil {
		t.Fatalf("RetryExecution: %v", err)
	}
	retried := waitApprovalEvent(t, events)
	if retried.EventType != "decided" || retried.Status != "approved" || retried.ExecutionStatus != "succeeded" || retried.ActorName != "王主管" {
		t.Fatalf("unexpected retry succeeded event: %+v", retried)
	}

	// 3. KindApproval rejected -> decided("rejected").
	appRec2, err := appSvc.RequestApproval(t.Context(), wsID, convID, KindApproval, "tc-app-2", "create_refund", "超限额退款2", map[string]any{
		"order_id": "ORD-HIGH-2",
	}, "buyer-2")
	if err != nil {
		t.Fatalf("RequestApproval approval 2: %v", err)
	}
	_ = waitApprovalEvent(t, events)

	if _, err := appSvc.DecideOperatorApproval(t.Context(), opReject, uuid.UUID(appRec2.ID.Bytes), false, "超期不退"); err != nil {
		t.Fatalf("DecideOperatorApproval reject: %v", err)
	}
	rejected := waitApprovalEvent(t, events)
	if rejected.EventType != "decided" || rejected.Status != "rejected" || rejected.ActorName != "李经理" || rejected.DecisionNote != "超期不退" {
		t.Fatalf("unexpected rejected event: %+v", rejected)
	}

	// Confirm zero stray events (e.g., from KindConfirmation).
	select {
	case extra := <-events:
		t.Fatalf("unexpected extra notification event (possibly leaked from confirmation): %+v", extra)
	case <-time.After(50 * time.Millisecond):
	}
}
