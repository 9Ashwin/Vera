package redact

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

type slogHandler struct {
	next slog.Handler
	reg  *Registry
}

// NewSlogHandler wraps next so log messages and attributes (strings, errors, maps,
// slices, groups, and LogValuers) are scrubbed through reg before reaching next.
// If reg is nil, Default() is used. If next is nil, slog.DiscardHandler is used.
func NewSlogHandler(next slog.Handler, reg *Registry) slog.Handler {
	if next == nil {
		next = slog.DiscardHandler
	}
	if reg == nil {
		reg = Default()
	}
	return &slogHandler{
		next: next,
		reg:  reg,
	}
}

func (h *slogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *slogHandler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, h.reg.Redact(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(h.scrubAttr(a))
		return true
	})
	return h.next.Handle(ctx, clean)
}

func (h *slogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	scrubbed := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		scrubbed[i] = h.scrubAttr(a)
	}
	return &slogHandler{
		next: h.next.WithAttrs(scrubbed),
		reg:  h.reg,
	}
}

func (h *slogHandler) WithGroup(name string) slog.Handler {
	return &slogHandler{
		next: h.next.WithGroup(name),
		reg:  h.reg,
	}
}

func (h *slogHandler) scrubAttr(a slog.Attr) slog.Attr {
	a.Value = a.Value.Resolve()

	if a.Value.Kind() == slog.KindGroup {
		groupAttrs := a.Value.Group()
		scrubbed := make([]slog.Attr, len(groupAttrs))
		for i, ga := range groupAttrs {
			scrubbed[i] = h.scrubAttr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(scrubbed...)}
	}

	if isSensitiveKey(a.Key) {
		switch a.Value.Kind() {
		case slog.KindString:
			if strings.TrimSpace(a.Value.String()) == "" {
				return a
			}
			return slog.String(a.Key, Mask)
		default:
			if a.Value.Any() == nil {
				return a
			}
			return slog.String(a.Key, Mask)
		}
	}

	switch a.Value.Kind() {
	case slog.KindString:
		return slog.String(a.Key, h.reg.Redact(a.Value.String()))
	case slog.KindAny:
		return h.scrubAnyAttr(a.Key, a.Value.Any())
	default:
		return a
	}
}

func (h *slogHandler) scrubAnyAttr(key string, val any) slog.Attr {
	switch tv := val.(type) {
	case nil:
		return slog.Any(key, nil)
	case error:
		return slog.String(key, h.reg.Redact(tv.Error()))
	case []byte:
		return slog.Any(key, h.reg.RedactBytes(tv))
	case map[string]any:
		return slog.Any(key, h.reg.RedactMap(tv))
	case map[string]string, []any, []string:
		return slog.Any(key, h.reg.redactAny(tv))
	case fmt.Stringer:
		return slog.String(key, h.reg.Redact(tv.String()))
	default:
		return slog.Any(key, val)
	}
}
