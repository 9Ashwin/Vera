// Package datamask combines runtime secret redaction with idempotent customer PII masking
// for outbound prompts, audit logs, memory indexing, and dataset exports.
package datamask

import (
	"github.com/9Ashwin/vera/internal/redact"
)

// Mask runs secret redaction followed by idempotent customer PII masking.
func Mask(text string) string {
	if text == "" {
		return ""
	}
	return MaskPII(redact.Redact(text))
}

// MaskMap returns a cloned map with all nested string values masked for secrets and PII.
func MaskMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = maskAny(v)
	}
	return out
}

func maskAny(v any) any {
	switch tv := v.(type) {
	case string:
		return Mask(tv)
	case map[string]any:
		return MaskMap(tv)
	case []any:
		out := make([]any, len(tv))
		for i, elem := range tv {
			out[i] = maskAny(elem)
		}
		return out
	case []string:
		out := make([]string, len(tv))
		for i, s := range tv {
			out[i] = Mask(s)
		}
		return out
	default:
		return v
	}
}
