package evalstudio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/9Ashwin/vera/internal/assistant"
)

// replaySnapshot freezes read-only tool evidence for a conversation so replaying the
// same history does not drift when live catalog, order, or policy data changes.
type replaySnapshot struct {
	mu      sync.RWMutex
	entries map[string]json.RawMessage
	dirty   bool
}

func newReplaySnapshot(entries map[string]json.RawMessage) *replaySnapshot {
	if entries == nil {
		entries = make(map[string]json.RawMessage)
	}
	return &replaySnapshot{entries: entries}
}

func decodeReplaySnapshot(raw []byte) *replaySnapshot {
	if len(raw) == 0 {
		return newReplaySnapshot(nil)
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil || entries == nil {
		return newReplaySnapshot(nil)
	}
	return newReplaySnapshot(entries)
}

func (s *replaySnapshot) marshal() json.RawMessage {
	if s == nil {
		return json.RawMessage("{}")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, err := json.Marshal(s.entries)
	if err != nil || len(b) == 0 {
		return json.RawMessage("{}")
	}
	return b
}

func (s *replaySnapshot) count() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

func (s *replaySnapshot) digest() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.entries) == 0 {
		return ""
	}
	keys := make([]string, 0, len(s.entries))
	for k := range s.entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte("="))
		h.Write(s.entries[k])
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func canonicalReplayToolArgs(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "{}"
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return trimmed
	}
	b, err := json.Marshal(v)
	if err != nil {
		return trimmed
	}
	return string(b)
}

func replaySnapshotKey(toolName string, args json.RawMessage) string {
	return toolName + "\x00" + canonicalReplayToolArgs(args)
}

func (s *replaySnapshot) lookup(key string) (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	raw, ok := s.entries[key]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false
	}
	return out, true
}

func (s *replaySnapshot) capture(key string, result any) {
	if s == nil || result == nil {
		return
	}
	b, err := json.Marshal(result)
	if err != nil {
		return
	}
	s.mu.Lock()
	if _, exists := s.entries[key]; !exists {
		s.entries[key] = json.RawMessage(b)
		s.dirty = true
	}
	s.mu.Unlock()
}

func (s *replaySnapshot) isDirty() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dirty
}

func (s *replaySnapshot) reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.entries = make(map[string]json.RawMessage)
	s.dirty = true
	s.mu.Unlock()
}

// wrapSnapshotReadTool returns frozen snapshot evidence when available; otherwise it
// calls the live read-only tool once and captures the result for later calls/replays.
func wrapSnapshotReadTool(bt assistant.Tool, snap *replaySnapshot) assistant.Tool {
	origExec := bt.Execute
	name := bt.Name()
	return bt.WithExecutor(func(ctx context.Context, raw json.RawMessage) (any, error) {
		key := replaySnapshotKey(name, raw)
		if cached, ok := snap.lookup(key); ok {
			return cached, nil
		}
		res, err := origExec(ctx, raw)
		if err != nil {
			return nil, err
		}
		snap.capture(key, res)
		return res, nil
	})
}
