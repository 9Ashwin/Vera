package boot

import (
	"context"

	"github.com/9Ashwin/vera/internal/handlers"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/opspro"
)

func wireApprovalNotifications(approvalSvc *ledger.ApprovalService, imDispatcher *opspro.IMDispatcher, phase4Handler *handlers.Phase4Handler) {
	if approvalSvc != nil && imDispatcher != nil {
		approvalSvc.SetNotifier(func(ctx context.Context, ev ledger.ApprovalEvent) {
			imDispatcher.NotifyApproval(ctx, opspro.ApprovalNotifyEvent{
				EventType:       ev.EventType,
				WorkspaceID:     ev.WorkspaceID,
				ConversationID:  ev.ConversationID,
				ApprovalID:      ev.ApprovalID,
				ToolName:        ev.ToolName,
				Summary:         ev.Summary,
				OrderID:         ev.OrderID,
				Reason:          ev.Reason,
				AmountCNY:       ev.AmountCNY,
				BuyerExternalID: ev.BuyerExternalID,
				Status:          ev.Status,
				ExecutionStatus: ev.ExecutionStatus,
				ErrorMessage:    ev.ErrorMessage,
				ActorName:       ev.ActorName,
				ActorID:         ev.ActorID,
				DecisionNote:    ev.DecisionNote,
				ExpiresAt:       ev.ExpiresAt,
			})
		})
	}
	if phase4Handler != nil && imDispatcher != nil {
		phase4Handler.SetApprovalNotifyTester(imDispatcher.SendTestApprovalCard)
	}
}
