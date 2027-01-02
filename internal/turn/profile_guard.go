package turn

import (
	"context"
	"log/slog"

	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/google/uuid"
)

// failClosedReadOnlyTools is enforced whenever Agent Profile lookup fails so an outage
// or DB error never silently widens a conversation to mutating transactional tools.
var failClosedReadOnlyTools = []string{
	"search_knowledge",
	"read_document",
	"recall_conversation_detail",
	"query_order",
	"query_shipping",
	"query_invoice",
	"escalate_to_human",
}

func (o *Orchestrator) resolveProfileFailClosed(
	ctx context.Context,
	workspaceID uuid.UUID,
	explicitProfileID uuid.UUID,
	skillGroup string,
) (activeProfile *opspro.AgentProfile, fallbackTools []string) {
	if o.deps.OpsProSvc == nil {
		return nil, nil
	}
	if explicitProfileID != uuid.Nil {
		prof, err := o.deps.OpsProSvc.ResolveAgentProfileByID(ctx, workspaceID, explicitProfileID)
		if err != nil {
			slog.WarnContext(ctx, "resolve explicit agent profile failed; enforcing fail-closed read-only tools",
				"workspace_id", workspaceID.String(), "profile_id", explicitProfileID.String(), "error", err)
			return nil, failClosedReadOnlyTools
		}
		if prof != nil {
			return prof, nil
		}
	}
	prof, err := o.deps.OpsProSvc.ResolveAgentProfile(ctx, workspaceID, skillGroup)
	if err != nil {
		slog.WarnContext(ctx, "resolve agent profile failed; enforcing fail-closed read-only tools",
			"workspace_id", workspaceID.String(), "skill_group", skillGroup, "error", err)
		return nil, failClosedReadOnlyTools
	}
	return prof, nil
}
