package opspro

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeApprovalMemberStore struct {
	rows map[string]sqlc.FindWorkspaceMemberByFeishuOpenIDRow
	err  error
}

func (f *fakeApprovalMemberStore) FindWorkspaceMemberByFeishuOpenID(_ context.Context, arg sqlc.FindWorkspaceMemberByFeishuOpenIDParams) (sqlc.FindWorkspaceMemberByFeishuOpenIDRow, error) {
	if f.err != nil {
		return sqlc.FindWorkspaceMemberByFeishuOpenIDRow{}, f.err
	}
	if row, ok := f.rows[arg.FeishuOpenID]; ok {
		return row, nil
	}
	return sqlc.FindWorkspaceMemberByFeishuOpenIDRow{}, pgx.ErrNoRows
}

func TestFeishuApprovalCardCallbackAuthorization(t *testing.T) {
	wsID := uuid.New()
	appID := uuid.New()
	opID := uuid.New()

	members := &fakeApprovalMemberStore{
		rows: map[string]sqlc.FindWorkspaceMemberByFeishuOpenIDRow{
			"ou_operator": {
				ID:           toPGUUID(opID),
				Email:        "op@example.com",
				Name:         "李主管",
				IsActive:     true,
				Role:         string(auth.RoleOperator),
				FeishuOpenID: "ou_operator",
			},
			"ou_viewer": {
				ID:           toPGUUID(uuid.New()),
				Email:        "viewer@example.com",
				Name:         "只读员工",
				IsActive:     true,
				Role:         string(auth.RoleViewer),
				FeishuOpenID: "ou_viewer",
			},
			"ou_inactive": {
				ID:           toPGUUID(uuid.New()),
				Email:        "disabled@example.com",
				Name:         "已停用坐席",
				IsActive:     false,
				Role:         string(auth.RoleOperator),
				FeishuOpenID: "ou_inactive",
			},
		},
	}

	var deciderCalled int
	var lastActor auth.Principal
	h := NewFeishuApprovalCardHandler(members, nil, func(_ context.Context, op auth.Principal, id uuid.UUID, approve bool, note string) (ApprovalCardDecisionResult, error) {
		deciderCalled++
		lastActor = op
		return ApprovalCardDecisionResult{
			Approval: sqlc.Approval{
				ID:                toPGUUID(id),
				WorkspaceID:       toPGUUID(op.WorkspaceID),
				ConversationID:    toPGUUID(uuid.New()),
				ToolName:          "create_refund",
				Summary:           "测试退款 ¥999",
				Arguments:         []byte(`{"order_id":"ORD-99","amount":999,"reason":"七天无理由"}`),
				ContinuationState: []byte(`{"buyer_external_id":"buyer-99"}`),
				Status:            "approved",
				ExecutionStatus:   "succeeded",
				DecidedByID:       op.SubjectID.String(),
				DecisionNote:      note,
			},
		}, nil
	}, "https://desk.example.com")

	baseCfg := channel.ChannelConfig{
		Extra: map[string]any{
			// Note: ou_viewer, ou_inactive, and "all" are intentionally placed here to verify
			// disabled/viewer accounts cannot bypass RBAC and strangers cannot piggyback on "all".
			"approval_notify_open_ids":  "ou_allowlisted, ou_viewer, ou_inactive",
			"approval_mention_open_ids": "ou_mentioned, all",
		},
	}
	baseAction := map[string]any{
		"vera_action":  "approval_decide",
		"approval_id":  appID.String(),
		"workspace_id": wsID.String(),
		"decision":     "approve",
	}

	// 1. Viewer role MUST be hard-denied even if present in approval_notify_open_ids.
	resp, err := h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_viewer", ActionValue: baseAction,
	})
	if err != nil || resp.ToastType != "error" || resp.UpdatedCard != nil || deciderCalled != 0 {
		t.Fatalf("expected viewer hard denial without calling decider, got resp=%+v called=%d err=%v", resp, deciderCalled, err)
	}

	// 1b. Inactive operator MUST also be hard-denied even if present in approval_notify_open_ids.
	resp, err = h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_inactive", ActionValue: baseAction,
	})
	if err != nil || resp.ToastType != "error" || resp.UpdatedCard != nil || deciderCalled != 0 {
		t.Fatalf("expected inactive operator hard denial without calling decider, got resp=%+v called=%d err=%v", resp, deciderCalled, err)
	}

	// 2. Random stranger MUST be denied even when mention list has "all".
	resp, err = h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_stranger", ActionValue: baseAction,
	})
	if err != nil || resp.ToastType != "error" || resp.UpdatedCard != nil || deciderCalled != 0 {
		t.Fatalf("expected stranger hard denial even with @all, got resp=%+v called=%d err=%v", resp, deciderCalled, err)
	}

	// 3. Cross-workspace mismatch MUST be denied.
	badWSAction := map[string]any{
		"vera_action":  "approval_decide",
		"approval_id":  appID.String(),
		"workspace_id": uuid.New().String(),
		"decision":     "approve",
	}
	resp, err = h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_operator", ActionValue: badWSAction,
	})
	if err != nil || resp.ToastType != "error" || deciderCalled != 0 {
		t.Fatalf("expected cross-workspace denial, got resp=%+v called=%d err=%v", resp, deciderCalled, err)
	}

	// 4. DB outage MUST fail closed (not fall back to allowlist).
	members.err = errors.New("connection refused")
	resp, err = h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_allowlisted", ActionValue: baseAction,
	})
	if err != nil || resp.ToastType != "error" || deciderCalled != 0 {
		t.Fatalf("expected DB error fail-closed denial, got resp=%+v called=%d err=%v", resp, deciderCalled, err)
	}
	members.err = nil

	// 5. Explicitly allowlisted OpenID (without DB row) succeeds with delegated principal.
	resp, err = h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_allowlisted", ActionValue: baseAction,
	})
	if err != nil || resp.ToastType != "success" || resp.UpdatedCard == nil || deciderCalled != 1 {
		t.Fatalf("expected allowlisted approval success, got resp=%+v called=%d err=%v", resp, deciderCalled, err)
	}
	if !strings.Contains(lastActor.Name, "ou_allowlisted") {
		t.Fatalf("unexpected delegated actor name: %q", lastActor.Name)
	}

	// 6. Bound DB operator succeeds -> green in-place card without interactive callback buttons.
	resp, err = h.Handle(t.Context(), channel.FeishuCardActionEvent{
		WorkspaceID: wsID, ChannelConfig: baseCfg, OperatorOpenID: "ou_operator", ActionValue: baseAction,
	})
	if err != nil || resp.ToastType != "success" || resp.UpdatedCard == nil || deciderCalled != 2 {
		t.Fatalf("expected DB operator success, got resp=%+v err=%v", resp, err)
	}
	if lastActor.SubjectID != opID || lastActor.Name != "李主管" {
		t.Fatalf("unexpected DB actor identity: %+v", lastActor)
	}
	cardJSON := encodeUnescapedJSON(resp.UpdatedCard)
	if !strings.Contains(cardJSON, `"template":"green"`) || !strings.Contains(cardJSON, "李主管") || strings.Contains(cardJSON, `"approval_decide"`) {
		t.Fatalf("unexpected updated green card JSON: %s", cardJSON)
	}
}

func TestFeishuApprovalCardCallbackOutcomesAndSlowTimeout(t *testing.T) {
	wsID := uuid.New()
	appID := uuid.New()
	cfg := channel.ChannelConfig{Extra: map[string]any{"approval_notify_open_ids": "ou_me"}}

	t.Run("test drill never calls real decider", func(t *testing.T) {
		called := false
		h := NewFeishuApprovalCardHandler(&fakeApprovalMemberStore{}, nil, func(context.Context, auth.Principal, uuid.UUID, bool, string) (ApprovalCardDecisionResult, error) {
			called = true
			return ApprovalCardDecisionResult{}, nil
		}, "https://desk.example.com")

		resp, err := h.Handle(t.Context(), channel.FeishuCardActionEvent{
			WorkspaceID:    wsID,
			ChannelConfig:  cfg,
			OperatorOpenID: "ou_me",
			ActionValue: map[string]any{
				"vera_action":  "approval_test_decide",
				"workspace_id": wsID.String(),
				"decision":     "reject",
			},
		})
		if err != nil || called || resp.ToastType != "info" || resp.UpdatedCard == nil {
			t.Fatalf("unexpected test drill response: resp=%+v called=%v err=%v", resp, called, err)
		}
		cardJSON := encodeUnescapedJSON(resp.UpdatedCard)
		if !strings.Contains(cardJSON, `"template":"grey"`) || !strings.Contains(cardJSON, "测试模式，未产生真实退款") || strings.Contains(cardJSON, "approval_test_decide") {
			t.Fatalf("unexpected test drill card JSON: %s", cardJSON)
		}
	})

	t.Run("expired uncertain failed and rejected", func(t *testing.T) {
		var mode string
		h := NewFeishuApprovalCardHandler(&fakeApprovalMemberStore{}, nil, func(_ context.Context, op auth.Principal, id uuid.UUID, approve bool, note string) (ApprovalCardDecisionResult, error) {
			switch mode {
			case "in_flight":
				return ApprovalCardDecisionResult{
					Approval: sqlc.Approval{
						ID: pgtype.UUID{Bytes: id, Valid: true}, WorkspaceID: toPGUUID(op.WorkspaceID),
						Status: "approved", ExecutionStatus: "", DecidedByID: op.SubjectID.String(),
					},
				}, nil
			case "already_decided":
				return ApprovalCardDecisionResult{}, apperror.Conflict("already_decided", "already decided")
			case "expired":
				return ApprovalCardDecisionResult{}, apperror.Conflict("approval_expired", "expired")
			case "uncertain":
				return ApprovalCardDecisionResult{
					Uncertain:    true,
					ErrorMessage: "upstream 504",
					Approval: sqlc.Approval{
						ID: pgtype.UUID{Bytes: id, Valid: true}, WorkspaceID: toPGUUID(op.WorkspaceID),
						Status: "approved", ExecutionStatus: "uncertain", DecidedByID: op.SubjectID.String(),
					},
				}, nil
			case "failed":
				return ApprovalCardDecisionResult{
					ErrorMessage: "gateway 502",
					Approval: sqlc.Approval{
						ID: pgtype.UUID{Bytes: id, Valid: true}, WorkspaceID: toPGUUID(op.WorkspaceID),
						Status: "approved", ExecutionStatus: "failed", DecidedByID: op.SubjectID.String(),
					},
				}, nil
			default:
				return ApprovalCardDecisionResult{
					Approval: sqlc.Approval{
						ID: pgtype.UUID{Bytes: id, Valid: true}, WorkspaceID: toPGUUID(op.WorkspaceID),
						Status: "rejected", DecidedByID: op.SubjectID.String(), DecisionNote: note,
					},
				}, nil
			}
		}, "")

		ev := channel.FeishuCardActionEvent{
			WorkspaceID: wsID, ChannelConfig: cfg, OperatorOpenID: "ou_me",
			ActionValue: map[string]any{"vera_action": "approval_decide", "approval_id": appID.String(), "workspace_id": wsID.String(), "decision": "approve"},
		}

		mode = "in_flight"
		rInFlight, _ := h.Handle(t.Context(), ev)
		if rInFlight.ToastType != "info" || rInFlight.UpdatedCard != nil {
			t.Fatalf("expected interim info toast with nil UpdatedCard when in-flight, got %+v", rInFlight)
		}

		mode = "already_decided"
		rAlready, _ := h.Handle(t.Context(), ev)
		if rAlready.ToastType != "info" || !strings.Contains(rAlready.ToastContent, "已被处理") {
			t.Fatalf("expected clean info toast on already_decided race, got %+v", rAlready)
		}

		mode = "expired"
		rExp, _ := h.Handle(t.Context(), ev)
		if rExp.ToastType != "warning" || !strings.Contains(encodeUnescapedJSON(rExp.UpdatedCard), "已超时过期") {
			t.Fatalf("unexpected expired response: %+v", rExp)
		}

		mode = "uncertain"
		rUnc, _ := h.Handle(t.Context(), ev)
		if rUnc.ToastType != "warning" || !strings.Contains(encodeUnescapedJSON(rUnc.UpdatedCard), `"template":"red"`) {
			t.Fatalf("unexpected uncertain response: %+v", rUnc)
		}

		mode = "failed"
		rFail, _ := h.Handle(t.Context(), ev)
		if rFail.ToastType != "error" || !strings.Contains(encodeUnescapedJSON(rFail.UpdatedCard), `"template":"red"`) {
			t.Fatalf("unexpected failed response: %+v", rFail)
		}

		mode = "rejected"
		ev.ActionValue["decision"] = "reject"
		rRej, _ := h.Handle(t.Context(), ev)
		if rRej.ToastType != "info" || !strings.Contains(encodeUnescapedJSON(rRej.UpdatedCard), `"template":"grey"`) {
			t.Fatalf("unexpected rejected response: %+v", rRej)
		}

		// Opposite direction re-click MUST indicate already decided instead of echoing clicked direction.
		mode = "rejected"
		ev.ActionValue["decision"] = "approve"
		rMismatch, _ := h.Handle(t.Context(), ev)
		if rMismatch.ToastType != "info" || !strings.Contains(rMismatch.ToastContent, "此前已处理") {
			t.Fatalf("expected already-decided info toast on opposite-direction re-click, got %+v", rMismatch)
		}
	})

	t.Run("slow decider returns interim toast without canceling execution", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		finished := make(chan error, 1)

		h := NewFeishuApprovalCardHandler(&fakeApprovalMemberStore{}, nil, func(execCtx context.Context, _ auth.Principal, _ uuid.UUID, _ bool, _ string) (ApprovalCardDecisionResult, error) {
			<-release
			finished <- execCtx.Err()
			return ApprovalCardDecisionResult{}, nil
		}, "")
		h.waitTimeout = 20 * time.Millisecond

		resp, err := h.Handle(t.Context(), channel.FeishuCardActionEvent{
			WorkspaceID: wsID, ChannelConfig: cfg, OperatorOpenID: "ou_me",
			ActionValue: map[string]any{"vera_action": "approval_decide", "approval_id": appID.String(), "workspace_id": wsID.String(), "decision": "approve"},
		})
		if err != nil || resp.ToastType != "info" || resp.UpdatedCard != nil {
			t.Fatalf("expected immediate interim info toast on timeout, got resp=%+v err=%v", resp, err)
		}

		release <- struct{}{}
		if execErr := <-finished; execErr != nil {
			t.Fatalf("expected detached execCtx to stay alive after callback wait timeout, got %v", execErr)
		}
	})
}

func TestFeishuApprovalCardRawPayloadJSON(t *testing.T) {
	ev := ApprovalNotifyEvent{
		EventType: "created", WorkspaceID: uuid.New(), ApprovalID: uuid.New(), ToolName: "create_refund",
	}
	card := buildFeishuApprovalCard(ev, "", nil, "", true)
	raw, err := json.Marshal(card)
	if err != nil || !strings.Contains(string(raw), `"vera_action":"approval_decide"`) {
		t.Fatalf("expected interactive approval buttons even without deskAppURL, err=%v raw=%s", err, raw)
	}
}
