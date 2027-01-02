package assistant

import (
	"context"

	"github.com/google/uuid"
)

// TurnContext carries workspace, conversation, visitor, and custom event emitter into assistant tools and middlewares.
type TurnContext struct {
	WorkspaceID        uuid.UUID
	ConversationID     uuid.UUID
	VisitorID          uuid.UUID
	BuyerExternalID    string
	CurrentUserQuery   string
	RecentUserQuery    string
	RecentUserQueries  []string
	IsEval             bool
	KBCategories       []string
	AgentProfileSlug   string
	RefundAutoLimitCNY float64
	ConvStore          ConversationStore
	EmitCustom         func(name string, value map[string]any)
	SetOutcome         func(status string)
	RecordCitations    func(citations []map[string]any)
	RecordCard         func(card map[string]any)
}

type turnContextKey struct{}

// WithTurnContext binds tc to ctx.
func WithTurnContext(ctx context.Context, tc TurnContext) context.Context {
	return context.WithValue(ctx, turnContextKey{}, tc)
}

// TurnContextFrom retrieves TurnContext from ctx.
func TurnContextFrom(ctx context.Context) (TurnContext, bool) {
	tc, ok := ctx.Value(turnContextKey{}).(TurnContext)
	return tc, ok
}
