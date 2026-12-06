package assistant

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	aguisse "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/encoding/sse"
)

// AGUIEvent aliases the official AG-UI Go SDK Event interface streamed across Vera channels.
type AGUIEvent = aguievents.Event

var (
	aguiSSEWriter = aguisse.NewSSEWriter()
	aguiDecoder   = aguievents.NewEventDecoder(nil)
)

// NewRunStartedEvent creates an official AG-UI RUN_STARTED event.
func NewRunStartedEvent(threadID, runID string) AGUIEvent {
	return aguievents.NewRunStartedEvent(threadID, runID)
}

// NewRunFinishedEvent creates an official AG-UI RUN_FINISHED event with optional result payload.
func NewRunFinishedEvent(threadID, runID string, result any) AGUIEvent {
	if result == nil {
		return aguievents.NewRunFinishedEvent(threadID, runID)
	}
	return aguievents.NewRunFinishedEventWithOptions(threadID, runID, aguievents.WithResult(result))
}

// NewRunErrorEvent creates an official AG-UI RUN_ERROR event.
func NewRunErrorEvent(runID, message string) AGUIEvent {
	msg := cmp.Or(strings.TrimSpace(message), "run failed")
	if strings.TrimSpace(runID) == "" {
		return aguievents.NewRunErrorEvent(msg)
	}
	return aguievents.NewRunErrorEvent(msg, aguievents.WithRunID(runID))
}

// NewTextMessageStartEvent creates an official AG-UI TEXT_MESSAGE_START event for assistant text.
func NewTextMessageStartEvent(messageID string) AGUIEvent {
	return aguievents.NewTextMessageStartEvent(messageID, aguievents.WithRole("assistant"))
}

// NewTextMessageContentEvent creates an official AG-UI TEXT_MESSAGE_CONTENT event.
func NewTextMessageContentEvent(messageID, delta string) AGUIEvent {
	return aguievents.NewTextMessageContentEvent(messageID, delta)
}

// NewTextMessageEndEvent creates an official AG-UI TEXT_MESSAGE_END event.
func NewTextMessageEndEvent(messageID string) AGUIEvent {
	return aguievents.NewTextMessageEndEvent(messageID)
}

// NewReasoningStartEvent creates an official AG-UI REASONING_START event.
func NewReasoningStartEvent(messageID string) AGUIEvent {
	return aguievents.NewReasoningStartEvent(messageID)
}

// NewReasoningMessageStartEvent creates an official AG-UI REASONING_MESSAGE_START event.
func NewReasoningMessageStartEvent(messageID string) AGUIEvent {
	return aguievents.NewReasoningMessageStartEvent(messageID, "reasoning")
}

// NewReasoningMessageContentEvent creates an official AG-UI REASONING_MESSAGE_CONTENT event.
func NewReasoningMessageContentEvent(messageID, delta string) AGUIEvent {
	return aguievents.NewReasoningMessageContentEvent(messageID, delta)
}

// NewReasoningMessageEndEvent creates an official AG-UI REASONING_MESSAGE_END event.
func NewReasoningMessageEndEvent(messageID string) AGUIEvent {
	return aguievents.NewReasoningMessageEndEvent(messageID)
}

// NewReasoningEndEvent creates an official AG-UI REASONING_END event.
func NewReasoningEndEvent(messageID string) AGUIEvent {
	return aguievents.NewReasoningEndEvent(messageID)
}

// NewToolCallStartEvent creates an official AG-UI TOOL_CALL_START event.
func NewToolCallStartEvent(callID, toolName, parentMessageID string) AGUIEvent {
	if strings.TrimSpace(parentMessageID) == "" {
		return aguievents.NewToolCallStartEvent(callID, toolName)
	}
	return aguievents.NewToolCallStartEvent(callID, toolName, aguievents.WithParentMessageID(parentMessageID))
}

// NewToolCallArgsEvent creates an official AG-UI TOOL_CALL_ARGS event.
func NewToolCallArgsEvent(callID, argsJSON string) AGUIEvent {
	return aguievents.NewToolCallArgsEvent(callID, argsJSON)
}

// NewToolCallEndEvent creates an official AG-UI TOOL_CALL_END event.
func NewToolCallEndEvent(callID string) AGUIEvent {
	return aguievents.NewToolCallEndEvent(callID)
}

// NewToolCallResultEvent creates an official AG-UI TOOL_CALL_RESULT event.
func NewToolCallResultEvent(messageID, callID, content string) AGUIEvent {
	return aguievents.NewToolCallResultEvent(messageID, callID, content)
}

// NewCustomEvent creates an official AG-UI CUSTOM event with a non-nil value payload
// matching @ag-ui/core EventSchema requirements.
func NewCustomEvent(name string, value any) AGUIEvent {
	if value == nil {
		value = map[string]any{}
	}
	return aguievents.NewCustomEvent(name, aguievents.WithValue(value))
}

// WriteAGUISSE writes an AG-UI event as an SSE frame via the official SDK SSEWriter.
// When offset > 0 (Redis reconnect stream buffer), it emits a numeric SSE id line before
// writing and flushing the data frame via WriteBytes so Last-Event-ID resumption stays exact.
func WriteAGUISSE(ctx context.Context, w io.Writer, evt AGUIEvent, offset int64) error {
	if evt == nil {
		return errors.New("agui: nil event")
	}
	if w == nil {
		return errors.New("agui: nil writer")
	}
	if offset > 0 {
		raw, err := evt.ToJSON()
		if err != nil {
			return fmt.Errorf("agui: marshal event: %w", err)
		}
		if _, err := fmt.Fprintf(w, "id: %d\n", offset); err != nil {
			return err
		}
		return aguiSSEWriter.WriteBytes(ctx, w, raw)
	}
	return aguiSSEWriter.WriteEvent(ctx, w, evt)
}

// MarshalAGUISSE encodes evt as an SSE frame slice for buffered tests or stream replays.
func MarshalAGUISSE(evt AGUIEvent) ([]byte, error) {
	var buf bytes.Buffer
	if err := WriteAGUISSE(context.Background(), &buf, evt, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DecodeAGUIEvent decodes a raw JSON AG-UI event payload into a typed SDK Event.
func DecodeAGUIEvent(data []byte) (AGUIEvent, error) {
	var hdr struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return nil, err
	}
	if strings.TrimSpace(hdr.Type) == "" {
		return nil, errors.New("agui: event missing type")
	}
	return aguiDecoder.DecodeEvent(hdr.Type, data)
}
