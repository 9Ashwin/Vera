package channel

import (
	"cmp"
	"context"
	"strings"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
)

// FeishuCardActionEvent captures a normalized Feishu/Lark interactive card button callback
// bound authoritatively to the receiving channel's workspace and configuration.
type FeishuCardActionEvent struct {
	ChannelID      uuid.UUID
	WorkspaceID    uuid.UUID
	ChannelKind    string
	ChannelConfig  ChannelConfig
	EventID        string
	OperatorOpenID string
	OperatorUserID string
	OpenMessageID  string
	OpenChatID     string
	ActionValue    map[string]any
	FormValue      map[string]any
}

// FeishuCardActionResponse controls the immediate client Toast and optional in-place card replacement.
type FeishuCardActionResponse struct {
	ToastType    string
	ToastContent string
	UpdatedCard  map[string]any
}

// FeishuCardActionHandler handles interactive Feishu/Lark card button actions received over WebSocket.
type FeishuCardActionHandler func(ctx context.Context, ev FeishuCardActionEvent) (*FeishuCardActionResponse, error)

// SetCardActionHandler registers a workspace-level callback invoked when a Feishu/Lark card button is clicked.
func (m *IMManager) SetCardActionHandler(fn FeishuCardActionHandler) {
	if m == nil {
		return
	}
	m.supMu.Lock()
	m.cardActionHandler = fn
	m.supMu.Unlock()
}

func (m *IMManager) makeFeishuCardActionAdapter(ch sqlc.Channel, cfg ChannelConfig) func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
	return func(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		m.supMu.Lock()
		handler := m.cardActionHandler
		m.supMu.Unlock()
		if handler == nil || event == nil || event.Event == nil {
			return &callback.CardActionTriggerResponse{}, nil
		}

		ev := FeishuCardActionEvent{
			ChannelID:     uuid.UUID(ch.ID.Bytes),
			WorkspaceID:   uuid.UUID(ch.WorkspaceID.Bytes),
			ChannelKind:   ch.Kind,
			ChannelConfig: cfg,
		}
		if event.EventV2Base != nil && event.EventV2Base.Header != nil {
			ev.EventID = strings.TrimSpace(event.EventV2Base.Header.EventID)
		}
		if event.Event.Operator != nil {
			ev.OperatorOpenID = strings.TrimSpace(event.Event.Operator.OpenID)
			ev.OperatorUserID = strings.TrimSpace(derefStr(event.Event.Operator.UserID))
		}
		if event.Event.Context != nil {
			ev.OpenMessageID = strings.TrimSpace(event.Event.Context.OpenMessageID)
			ev.OpenChatID = strings.TrimSpace(event.Event.Context.OpenChatID)
		}
		if event.Event.Action != nil {
			ev.ActionValue = event.Event.Action.Value
			ev.FormValue = event.Event.Action.FormValue
		}

		res, err := handler(ctx, ev)
		if err != nil {
			if m.logger != nil {
				m.logger.Warn("feishu card action failed",
					"channel_id", ev.ChannelID.String(),
					"event_id", ev.EventID,
					"error", err,
				)
			}
			return &callback.CardActionTriggerResponse{
				Toast: &callback.Toast{
					Type:    "error",
					Content: "操作失败，请前往 Vera 工作台查看",
				},
			}, nil
		}
		if res == nil {
			return &callback.CardActionTriggerResponse{}, nil
		}

		out := &callback.CardActionTriggerResponse{}
		if strings.TrimSpace(res.ToastContent) != "" {
			out.Toast = &callback.Toast{
				Type:    cmp.Or(strings.TrimSpace(res.ToastType), "info"),
				Content: strings.TrimSpace(res.ToastContent),
			}
		}
		if len(res.UpdatedCard) > 0 {
			out.Card = &callback.Card{
				Type: "raw",
				Data: res.UpdatedCard,
			}
		}
		return out, nil
	}
}
