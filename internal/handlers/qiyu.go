package handlers

import (
	"context"
	"net/http"

	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
)

func writeQiyuFrame(w http.ResponseWriter, frame channel.QiyuSSEEvent) error {
	data, err := channel.FormatQiyuSSEFrame(frame)
	if err != nil {
		return err
	}
	if w.Header().Get("Content-Type") != "text/event-stream" {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
	}
	if _, err = w.Write(data); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}

func (h *WorkspaceSuiteHandler) streamQiyu(w http.ResponseWriter, r *http.Request, ch sqlc.Channel, cfg channel.ChannelConfig, msg channel.InboundMessage) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sent := false
	result, err := h.imManager.HandleWebhookMessage(ctx, ch, cfg, msg, func(delta string) {
		if ctx.Err() != nil || delta == "" {
			return
		}
		if writeQiyuFrame(w, channel.QiyuSSEEvent{Event: "message", MessageID: msg.MessageID, Answer: delta}) != nil {
			cancel()
			return
		}
		sent = true
	})
	if ctx.Err() != nil {
		return
	}
	end := channel.QiyuSSEEvent{Event: "done", MessageID: msg.MessageID, ConversationID: result.ConversationID}
	switch {
	case err != nil:
		end.Event = "error"
	case result.Superseded:
		end.Event = "superseded"
	case result.RoutedToOperator || result.TransferToHuman:
		end.Transfer = true
	case !sent:
		end.Answer = result.Reply
	}
	_ = writeQiyuFrame(w, end)
}
