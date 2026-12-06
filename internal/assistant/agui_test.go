package assistant

import (
	"bytes"
	"strings"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
)

func TestAGUISSERoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("offset_zero_frame", func(t *testing.T) {
		rawSSE, err := MarshalAGUISSE(NewTextMessageContentEvent("msg-1", "hello"))
		if err != nil {
			t.Fatalf("MarshalAGUISSE: %v", err)
		}
		s := string(rawSSE)
		if !strings.HasPrefix(s, "id: ") || !strings.Contains(s, "\ndata: ") || !strings.HasSuffix(s, "\n\n") {
			t.Fatalf("malformed SSE frame: %q", s)
		}
		_, dataPart, ok := strings.Cut(s, "data: ")
		if !ok {
			t.Fatalf("missing data prefix in %q", s)
		}
		decoded, err := DecodeAGUIEvent([]byte(strings.TrimSuffix(dataPart, "\n\n")))
		if err != nil {
			t.Fatalf("DecodeAGUIEvent: %v", err)
		}
		tc, ok := decoded.(*aguievents.TextMessageContentEvent)
		if !ok || tc.Delta != "hello" || tc.MessageID != "msg-1" {
			t.Fatalf("unexpected decoded event: %#v", decoded)
		}
	})

	t.Run("offset_resumption_and_non_nil_custom_value", func(t *testing.T) {
		var buf bytes.Buffer
		if err := WriteAGUISSE(t.Context(), &buf, NewCustomEvent("PING", nil), 42); err != nil {
			t.Fatalf("WriteAGUISSE(offset=42): %v", err)
		}
		s := buf.String()
		if !strings.HasPrefix(s, "id: 42\ndata: ") || !strings.HasSuffix(s, "\n\n") {
			t.Fatalf("unexpected offset SSE frame: %q", s)
		}
		_, dataPart, ok := strings.Cut(s, "data: ")
		if !ok {
			t.Fatalf("missing data prefix in %q", s)
		}
		decoded, err := DecodeAGUIEvent([]byte(strings.TrimSuffix(dataPart, "\n\n")))
		if err != nil {
			t.Fatalf("DecodeAGUIEvent(custom): %v", err)
		}
		ce, ok := decoded.(*aguievents.CustomEvent)
		if !ok || ce.Name != "PING" || ce.Value == nil {
			t.Fatalf("expected non-nil CustomEvent value, got %#v", decoded)
		}
	})
}
