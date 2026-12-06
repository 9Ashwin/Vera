package boot

import (
	"context"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handlers"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/google/uuid"
)

func wireApprovalNotifications(
	approvalSvc *ledger.ApprovalService,
	imDispatcher *opspro.IMDispatcher,
	workspaceSuiteHandler *handlers.WorkspaceSuiteHandler,
	imManager *channel.IMManager,
	queries *sqlc.Queries,
	authSvc *auth.Service,
	deskAppURL string,
) {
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
	if workspaceSuiteHandler != nil && imDispatcher != nil {
		workspaceSuiteHandler.SetApprovalNotifyTester(imDispatcher.SendTestApprovalCard)
	}
	if imManager != nil && approvalSvc != nil && queries != nil {
		cardHandler := opspro.NewFeishuApprovalCardHandler(
			queries,
			authSvc,
			func(ctx context.Context, op auth.Principal, approvalID uuid.UUID, approve bool, note string) (opspro.ApprovalCardDecisionResult, error) {
				out, err := approvalSvc.DecideOperatorApproval(ctx, op, approvalID, approve, note)
				if err != nil {
					return opspro.ApprovalCardDecisionResult{}, err
				}
				return opspro.ApprovalCardDecisionResult{
					Approval:     out.Approval,
					Uncertain:    out.Uncertain,
					ErrorMessage: out.ErrorMessage,
				}, nil
			},
			deskAppURL,
		)
		imManager.SetCardActionHandler(cardHandler.Handle)
	}
}
